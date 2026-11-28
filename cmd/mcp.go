package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/serve"
	"github.com/spf13/cobra"

	"github.com/nlink-jp/gem-scribe/internal/config"
	"github.com/nlink-jp/gem-scribe/internal/mcp/tools"
)

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Serve transcription over MCP (stdio)",
	Long: `mcp speaks the Model Context Protocol over stdin/stdout, giving an agent whose
model cannot process audio a way to read recordings.

Three tools: get_usage, transcribe, check_job. Transcription is asynchronous —
transcribe returns a job_id that check_job polls.`,
	Args: cobra.NoArgs,
	RunE: runMCP,
}

func init() {
	rootCmd.AddCommand(mcpCmd)
}

func runMCP(cmd *cobra.Command, args []string) error {
	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	// stdout is the JSON-RPC transport from here on. Take a private duplicate
	// of it and point fd 1 at stderr, so that anything which writes to "stdout"
	// — this program, a dependency, something added in five years — lands in
	// the log rather than corrupting the protocol (mcptool's serve.GuardStdout).
	protocolOut, err := mcpClaim()
	if err != nil {
		return fmt.Errorf("guard stdout for the MCP transport: %w", err)
	}
	// The transport is done with by then; a failure to close it has nobody
	// left to tell.
	defer func() { _ = protocolOut.Close() }()

	deps := newToolDeps(cfg)
	srv, err := mcptool.New(mcptool.Info{Name: "gem-scribe", Version: Version, Instructions: tools.Instructions}, mcptool.Options{})
	if err != nil {
		return err
	}
	if err := tools.Register(srv, deps); err != nil {
		return err
	}

	// serve.Run cancels the server's ctx on SIGINT and SIGTERM, then stops the
	// jobs and waits up to jobDrain for the one running to unwind, so it
	// finishes its cleanup (a staged object deleted) before the process exits.
	// A client that closed stdin can no longer collect a job's result, so EOF
	// stops them as a signal does (ADR-0006).
	return serve.Run(parent, srv, serve.Options{
		Stdin:        mcpStdin,
		Stdout:       protocolOut,
		Background:   []serve.Background{deps.Jobs},
		DrainTimeout: jobDrain,
	})
}

// jobDrain bounds how long the server waits, on its way out, for a cancelled
// job to finish its own cleanup.
const jobDrain = 30 * time.Second

// mcpStdin is the process's stdin and mcpClaim the stdout claim; tests stand
// in for them, and for the signal through serve.NotifyContext.
var (
	mcpStdin io.Reader = os.Stdin
	mcpClaim           = serve.GuardStdout
)

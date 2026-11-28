// Package tools implements the MCP tools exposed by `gem-scribe mcp`.
//
// The server is stateful and async: transcribe enqueues a job and returns a
// job_id, which check_job polls. Recordings live in a workspace the agent
// prepares, and transcripts are written under its output/ subdirectory.
//
// Results are not strictly file-mediated. A transcript is text, and making an
// agent read a file to see three lines of it wastes a round trip. The result
// carries the text up to max_bytes and counts what the cap left out; the file
// is written either way, because it is the product. See resultFor.
package tools

import (
	"context"
	"log/slog"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/job"
	"github.com/nlink-jp/mcptool/workdir"

	"github.com/nlink-jp/gem-scribe/internal/mcp/toolerr"
	"github.com/nlink-jp/gem-scribe/internal/mcp/workspace"
	"github.com/nlink-jp/gem-scribe/internal/transcript"
)

// Transcriber turns one recording into a transcript. It is an interface so the
// protocol tests can run against a fake without a GCP project, credentials, or
// a network.
type Transcriber interface {
	Transcribe(ctx context.Context, req Request) (transcript.Result, error)
}

// Request is the transcription request, with the audio path already verified to
// be a regular file inside the workspace.
type Request struct {
	// Audio is the absolute path of the recording.
	Audio string
	// Model overrides the configured transcription model.
	Model string
	// Languages are BCP-47 hints; empty means automatic detection.
	Languages []string
	// Diarize labels who is speaking.
	Diarize bool
	// WordTimestamps attaches word-level timings, which is what gives segments
	// their start and end.
	WordTimestamps bool
	// Smart asks for disfluency removal and light formatting. It cannot be
	// combined with the two flags above.
	Smart bool
	// TranslateTo adds a translation beside the original, in a second pass
	// over the transcript text. Empty means no translation.
	TranslateTo string
	// SpeakerHints are candidate names assigned to spk:N in that same second
	// pass. Empty means the labels stay as the model produced them.
	SpeakerHints []string
}

// Deps carries the shared dependencies of all tools.
type Deps struct {
	// WS manages workspaces (default root + agent-prepared roots).
	WS *workspace.Manager
	// WorkDir resolves and validates the per-call work directory: the
	// argument, then the request's _meta, then an error (organization
	// ADR-021). Build it with mcptool/workdir.New; the zero value refuses
	// every call.
	WorkDir workdir.Resolver
	// Transcribe performs the actual work (real client or a test fake).
	Transcribe Transcriber
	// Jobs tracks background transcriptions with one runner, in order
	// (mcptool/job; NewJobs builds it).
	Jobs *job.Manager[Progress]
	// MaxBytes caps how much of the transcript a result carries. It bounds
	// the response and nothing else — the transcript file is written either
	// way. Zero uses DefaultMaxBytes; a negative value means no cap.
	MaxBytes int
	// Logger is optional.
	Logger *slog.Logger
}

// Progress is a coarse view of how far a transcription has advanced.
type Progress struct {
	Fraction float64 `json:"fraction"`          // 0..1 (best-effort)
	Message  string  `json:"message,omitempty"` // e.g. "sending audio to Vertex AI"
}

// NewJobs is the job manager the server runs transcriptions on: one at a
// time, in the order submitted. Serialising is not about local resources —
// the work is one network call — it bounds how hard a batch of queued jobs
// can hit the project's quota and keeps the order results come back in
// predictable. Jobs are not persisted: after a restart check_job answers
// job_not_found, and re-running transcribe is safe.
func NewJobs() *job.Manager[Progress] {
	return job.New[Progress](job.Options{Runners: 1})
}

// Register adds the tools to the MCP server, in the order tools/list shows
// them. mcptool checks each schema against its argument struct and decodes
// the arguments before a tool runs (ADR-0006).
func Register(ms *mcptool.Server, d *Deps) error {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Jobs == nil {
		d.Jobs = NewJobs()
	}
	for _, reg := range []func(*mcptool.Server, *Deps) error{registerGetUsage, registerTranscribe, registerCheckJob} {
		if err := reg(ms, d); err != nil {
			return err
		}
	}
	return nil
}

// retiredWorkDirNames are the spellings the work directory argument carried
// across the fleet before org ADR-021 settled on work_dir. They get no
// special treatment any more (ADR-0006): an argument by any of these names is
// unknown, like any other. The contract tests keep them out of the schemas.
var retiredWorkDirNames = []string{"workspace_root", "workspaceRoot", "workspace_dir"}

// argErr refuses the argument name inside a handler: the same code as a
// refusal at decoding, so a caller handles argument errors by one code.
func argErr(name, msg string) error {
	return mcptool.NewError(toolerr.CodeInvalidArguments, msg).With("argument", name)
}

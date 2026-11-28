package tools

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/tooltest"

	"github.com/nlink-jp/gem-scribe/internal/mcp/toolerr"
)

// ADR-030 §7: the server against the three probe clients.
func TestAgainstTheProbeClients(t *testing.T) {
	tooltest.ProbeMatrix(t, func(t testing.TB) *mcptool.Server {
		ms, _, _ := buildServer(t, testResolver(t))
		return ms
	})
}

// ADR-021 §10: transcribe returns paths and requires work_dir, and no schema
// or description holds a retired spelling. (Closed schemas, naming exactly
// their argument structs, are checked when the tools are registered.)
func TestTheSchemaContract(t *testing.T) {
	tooltest.SchemaContract(t, newHarness(t).ms, tooltest.Contract{PathTools: []string{"transcribe"}})
}

// Arguments are refused by name before any work: an unknown name, one in
// another case (the old decoder let Audio through as audio), a wrong type, a
// required one left out, and an empty value. Codes are compared whole
// (ADR-0006).
func TestArgumentsAreRefusedByName(t *testing.T) {
	h := newHarness(t)
	w := `"work_dir":"` + h.root + `"`
	for _, c := range []struct{ tool, args, code, arg string }{
		{"transcribe", `{` + w + `,"audio":"meeting.m4a","speed":2}`, toolerr.CodeInvalidArguments, "speed"},
		{"transcribe", `{` + w + `,"Audio":"meeting.m4a"}`, toolerr.CodeInvalidArguments, "Audio"},
		{"transcribe", `{` + w + `,"audio":7}`, toolerr.CodeInvalidArguments, "audio"},
		{"transcribe", `{` + w + `}`, toolerr.CodeMissingArgument, "audio"},
		{"transcribe", `{` + w + `,"audio":""}`, toolerr.CodeInvalidArguments, "audio"},
		{"transcribe", `{` + w + `,"audio":"meeting.m4a","format":"docx"}`, toolerr.CodeInvalidArguments, "format"},
		{"transcribe", `{` + w + `,"audio":"meeting.m4a","diarize":false,"speaker_hints":["Ann"]}`, toolerr.CodeInvalidArguments, "speaker_hints"},
		{"transcribe", `{` + w + `,"audio":"meeting.m4a","word_timestamps":false,"format":"srt"}`, toolerr.CodeInvalidArguments, "format"},
		{"check_job", `{}`, toolerr.CodeMissingArgument, "job_id"},
		{"check_job", `{"job_id":""}`, toolerr.CodeInvalidArguments, "job_id"},
		{"check_job", `{"job_id":"x","verbose":true}`, toolerr.CodeInvalidArguments, "verbose"},
		{"get_usage", `{"verbose":true}`, toolerr.CodeInvalidArguments, "verbose"},
	} {
		_, err := h.raw(t, c.tool, json.RawMessage(c.args))
		var te *mcptool.Error
		if !errors.As(err, &te) || te.Code != c.code || te.Details["argument"] != c.arg {
			t.Errorf("%s %s: %v, want %s naming %q", c.tool, c.args, err, c.code, c.arg)
		}
	}
	if left := h.jobs.Wait(0); !left {
		t.Error("a refused call started a job")
	}
}

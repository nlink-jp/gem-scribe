package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nlink-jp/mcptool"

	"github.com/nlink-jp/mcp/client"
	"github.com/nlink-jp/mcptool/job"
	"github.com/nlink-jp/mcptool/tooltest"
	"github.com/nlink-jp/mcptool/workdir"
	"github.com/nlink-jp/pathguard"
	pgwd "github.com/nlink-jp/pathguard/workdir"

	"github.com/nlink-jp/gem-scribe/internal/asr"
	"github.com/nlink-jp/gem-scribe/internal/mcp/toolerr"
	"github.com/nlink-jp/gem-scribe/internal/mcp/workspace"
	"github.com/nlink-jp/gem-scribe/internal/transcript"
)

// fakeTranscriber stands in for Vertex AI so the protocol and the plumbing are
// testable without a project, credentials, or a network.
type fakeTranscriber struct {
	result transcript.Result
	err    error
	seen   Request
	// afterTranscribe, when set, runs before the result is returned: a test
	// cancels the jobs there, as a server shutting down mid-job does.
	afterTranscribe func()
}

func (f *fakeTranscriber) Transcribe(_ context.Context, req Request) (transcript.Result, error) {
	f.seen = req
	if f.afterTranscribe != nil {
		f.afterTranscribe()
	}
	if f.err != nil {
		return transcript.Result{}, f.err
	}
	return f.result, nil
}

func sampleTranscript() transcript.Result {
	r := transcript.Result{
		Metadata: transcript.Metadata{
			Source: "meeting.m4a", Model: "test-model", Languages: []string{"ja"}, Diarized: true,
		},
		Segments: []transcript.Segment{
			{Start: 0.1, End: 4.4, Speaker: "spk:0", Text: map[string]string{"ja": "こんにちは"}},
			{Start: 5.3, End: 9.8, Speaker: "spk:1", Text: map[string]string{"ja": "よろしく"}},
		},
	}
	r.Normalize()
	return r
}

type harness struct {
	ms    *mcptool.Server
	cl    *client.Client
	fake  *fakeTranscriber
	root  string
	audio string
	// jobs is the job manager, as the server holds it; Stop is what the
	// server does on its way out.
	jobs *job.Manager[Progress]
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	// The agent puts the recording in the workspace; the server never fetches.
	wsDir := filepath.Join(root, "default")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	audio := filepath.Join(wsDir, "meeting.m4a")
	if err := os.WriteFile(audio, []byte("not really audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	return newHarnessWith(t, root, audio, testResolver(t))
}

// newHarnessWith serves the tools over a pipe with the resolver given.
func newHarnessWith(t *testing.T, root, audio string, resolver workdir.Resolver) *harness {
	t.Helper()
	ms, fake, jobs := buildServer(t, resolver)
	cl := tooltest.Open(t, func(testing.TB) *mcptool.Server { return ms })
	return &harness{ms: ms, cl: cl, fake: fake, root: root, audio: audio, jobs: jobs}
}

// buildServer is the server with every tool registered over a fake
// transcriber. A server is served once, so each open builds its own.
func buildServer(t testing.TB, resolver workdir.Resolver) (*mcptool.Server, *fakeTranscriber, *job.Manager[Progress]) {
	t.Helper()
	fake := &fakeTranscriber{result: sampleTranscript()}
	ms, err := mcptool.New(mcptool.Info{Name: "gem-scribe", Version: "test", Instructions: Instructions}, mcptool.Options{})
	if err != nil {
		t.Fatal(err)
	}
	jobs := NewJobs()
	t.Cleanup(func() { jobs.Stop(); jobs.Wait(5 * time.Second) })
	if err := Register(ms, &Deps{
		WS:         workspace.NewManager(resolver.CheckBeneath),
		WorkDir:    resolver,
		Transcribe: fake,
		Jobs:       jobs,
	}); err != nil {
		t.Fatal(err)
	}
	// The floor under every per-tool loop: with no tools registered, each
	// contract would pass without having examined anything.
	if len(ms.Tools()) == 0 {
		t.Fatal("no tools are registered, so every per-tool contract would pass without examining one")
	}
	return ms, fake, jobs
}

// testResolver protects a server directory of its own, as the server does.
func testResolver(t testing.TB) workdir.Resolver {
	return workdir.New(pgwd.Options{Protected: []pathguard.Place{pathguard.ServerDir(t.TempDir(), "")}})
}

func (h *harness) call(t *testing.T, name string, args string) (any, error) {
	t.Helper()
	// transcribe takes the caller's work directory on every call
	// (organization ADR-021). Tests that are not about it say nothing, and
	// the harness supplies the one it prepared; tests that are about it use
	// h.raw.
	if name == "transcribe" && !strings.Contains(args, "work_dir") {
		rest := strings.TrimPrefix(args, "{")
		sep := ","
		if strings.TrimSpace(rest) == "}" {
			sep = ""
		}
		args = `{"work_dir":` + strconv.Quote(h.root) + sep + rest
	}
	return h.raw(t, name, json.RawMessage(args))
}

// raw calls the tool through the protocol with args as given.
func (h *harness) raw(t *testing.T, name string, args json.RawMessage) (any, error) {
	t.Helper()
	return h.callMeta(t, name, args, nil)
}

// callMeta calls the tool with a request _meta. It returns the answer's JSON
// value (or its text, when the answer is not JSON) or the structured tool
// error.
func (h *harness) callMeta(t *testing.T, name string, args json.RawMessage, meta map[string]any) (any, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := h.cl.CallTool(ctx, name, args, meta)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if e, ok := tooltest.ToolError(res); ok {
		return nil, e
	}
	if len(res.Content) != 1 {
		t.Fatalf("%s: %d content blocks", name, len(res.Content))
	}
	var block struct{ Text string }
	if err := json.Unmarshal(res.Content[0], &block); err != nil {
		t.Fatal(err)
	}
	var v any
	if json.Unmarshal([]byte(block.Text), &v) != nil {
		return block.Text, nil
	}
	return v, nil
}

// await polls check_job the way a client does, until the job leaves the queue.
func (h *harness) await(t *testing.T, jobID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		out, err := h.call(t, "check_job", `{"job_id":"`+jobID+`"}`)
		if err != nil {
			t.Fatalf("check_job: %v", err)
		}
		status := toMap(t, out)
		switch status["state"] {
		case "done", "failed", "cancelled":
			return status
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("job did not finish")
	return nil
}

func toMap(t *testing.T, v any) map[string]any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func submit(t *testing.T, h *harness, args string) string {
	t.Helper()
	out, err := h.call(t, "transcribe", args)
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	m := toMap(t, out)
	id, _ := m["job_id"].(string)
	if id == "" {
		t.Fatalf("no job_id in %v", m)
	}
	return id
}

// A job the server cancelled on its way out writes no transcript: no client
// is waiting for it (server-migration §5).
func TestTranscribe_ACancelledJobWritesNothing(t *testing.T) {
	h := newHarness(t)
	h.fake.afterTranscribe = h.jobs.Stop
	id := submit(t, h, `{"audio":"meeting.m4a"}`)
	if !h.jobs.Wait(5 * time.Second) {
		t.Fatal("the cancelled job did not end")
	}
	left, _ := filepath.Glob(filepath.Join(h.root, "default", "output", "*"))
	if len(left) != 0 {
		t.Errorf("a cancelled job wrote %v", left)
	}
	// It reads cancelled, not failed (ADR-0006), with the reason.
	status := h.await(t, id)
	failure := toMap(t, status["error"])
	if status["state"] != "cancelled" || !strings.Contains(failure["message"].(string), "shut down while it ran") {
		t.Errorf("status = %v", status)
	}
}

// A transcriber that panics fails its job; the server and the next job go on
// (mcptool/job recovers it; ADR-0006).
func TestTranscribe_APanicFailsTheJobOnly(t *testing.T) {
	h := newHarness(t)
	h.fake.afterTranscribe = func() { panic("boom") }
	status := h.await(t, submit(t, h, `{"audio":"meeting.m4a"}`))
	failure := toMap(t, status["error"])
	if status["state"] != "failed" || failure["code"] != toolerr.CodeTranscribeFailed {
		t.Fatalf("status = %v", status)
	}
	h.fake.afterTranscribe = nil
	if status := h.await(t, submit(t, h, `{"audio":"meeting.m4a"}`)); status["state"] != "done" {
		t.Errorf("the next job: %v", status)
	}
}

// Beyond 128 live jobs a transcription is refused at once rather than left
// waiting, and after the server stops none is taken (ADR-0006).
func TestTranscribe_TooManyJobsAndShuttingDown(t *testing.T) {
	h := newHarness(t)
	release := make(chan struct{})
	h.fake.afterTranscribe = func() { <-release }
	for i := 0; i < 128; i++ {
		submit(t, h, `{"audio":"meeting.m4a"}`)
	}
	_, err := h.call(t, "transcribe", `{"audio":"meeting.m4a"}`)
	var te *mcptool.Error
	if !errors.As(err, &te) || te.Code != toolerr.CodeTooManyJobs {
		t.Errorf("the 129th: %v, want %s", err, toolerr.CodeTooManyJobs)
	}
	close(release)
	h.jobs.Stop()
	if !h.jobs.Wait(10 * time.Second) {
		t.Fatal("the jobs did not end")
	}
	if _, err := h.call(t, "transcribe", `{"audio":"meeting.m4a"}`); !errors.As(err, &te) || te.Code != toolerr.CodeShuttingDown {
		t.Errorf("after stopping: %v, want %s", err, toolerr.CodeShuttingDown)
	}
}

func TestTranscribe_WritesTheTranscriptAndReturnsItInline(t *testing.T) {
	h := newHarness(t)
	status := h.await(t, submit(t, h, `{"audio":"meeting.m4a"}`))

	if status["state"] != "done" {
		t.Fatalf("job did not succeed: %v", status)
	}
	result := toMap(t, status["result"])
	// truncated and omitted_bytes are omitempty: their absence is the signal
	// that the cap dropped nothing (ADR-0003).
	if result["text"] == nil || result["truncated"] != nil || result["omitted_bytes"] != nil {
		t.Errorf("a transcript under the cap comes back whole and unannotated: %v", result)
	}
	// The file is written either way, so an agent that keeps the transcript
	// never has to ask for it again.
	path, _ := result["absolute_path"].(string)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("transcript file was not written: %v", err)
	}
	if rel, _ := result["path"].(string); rel != "output/meeting.json" {
		t.Errorf("path = %q, want output/meeting.json", rel)
	}
}

// Defaults must reach the transcriber, not just the schema.
func TestTranscribe_DefaultsDiarizeAndTimestamps(t *testing.T) {
	h := newHarness(t)
	h.await(t, submit(t, h, `{"audio":"meeting.m4a"}`))

	if !h.fake.seen.Diarize || !h.fake.seen.WordTimestamps {
		t.Errorf("defaults did not reach the transcriber: %+v", h.fake.seen)
	}
}

// smart alone is a complete request: it must silently exclude the two defaults
// it conflicts with rather than reporting a conflict the caller never chose.
func TestTranscribe_SmartAloneTurnsOffTheConflictingDefaults(t *testing.T) {
	h := newHarness(t)
	h.await(t, submit(t, h, `{"audio":"meeting.m4a","smart":true}`))

	if !h.fake.seen.Smart || h.fake.seen.Diarize || h.fake.seen.WordTimestamps {
		t.Errorf("smart did not exclude the conflicting defaults: %+v", h.fake.seen)
	}
}

func TestTranscribe_Rejections(t *testing.T) {
	tests := []struct {
		name string
		args string
		code string
	}{
		{"missing audio", `{}`, toolerr.CodeMissingArgument},
		{"unknown field", `{"audio":"meeting.m4a","nope":1}`, toolerr.CodeInvalidArguments},
		{"bad format", `{"audio":"meeting.m4a","format":"docx"}`, toolerr.CodeInvalidArguments},
		{"smart with an explicit diarize", `{"audio":"meeting.m4a","smart":true,"diarize":true}`, toolerr.CodeModeConflict},
		{"srt without timings", `{"audio":"meeting.m4a","format":"srt","word_timestamps":false}`, toolerr.CodeInvalidArguments},
		{"escaping the workspace", `{"audio":"../../etc/passwd"}`, toolerr.CodePathNotAllowed},
		{"missing recording", `{"audio":"absent.m4a"}`, toolerr.CodeInputNotFound},
		{"bad workspace id", `{"audio":"meeting.m4a","workspace_id":"../evil"}`, toolerr.CodeInvalidWorkspaceID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			_, err := h.call(t, "transcribe", tt.args)
			if err == nil {
				t.Fatal("expected a rejection")
			}
			var te *mcptool.Error
			if !errors.As(err, &te) {
				t.Fatalf("error is not structured: %v", err)
			}
			if te.Code != tt.code {
				t.Errorf("code = %q, want %q (%v)", te.Code, tt.code, err)
			}
		})
	}
}

// A container the model cannot read is refused up front, with the accepted list
// in hand, rather than minutes later as an opaque API failure.
func TestTranscribe_RejectsUnsupportedContainer(t *testing.T) {
	h := newHarness(t)
	if err := os.WriteFile(filepath.Join(h.root, "default", "clip.mkv"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := h.call(t, "transcribe", `{"audio":"clip.mkv"}`)
	var te *mcptool.Error
	if !errors.As(err, &te) || te.Code != toolerr.CodeUnsupportedFormat {
		t.Fatalf("err = %v, want unsupported_format", err)
	}
	if !strings.Contains(err.Error(), ".wav") {
		t.Errorf("the rejection should list what is accepted: %v", err)
	}
}

func TestTranscribe_FailureIsReportedWithACode(t *testing.T) {
	h := newHarness(t)
	h.fake.err = asr.ErrSafetyBlock

	status := h.await(t, submit(t, h, `{"audio":"meeting.m4a"}`))
	if status["state"] != "failed" {
		t.Fatalf("job should have failed: %v", status)
	}
	failure := toMap(t, status["error"])
	if failure["code"] != toolerr.CodeSafetyBlocked {
		t.Errorf("code = %v, want %q", failure["code"], toolerr.CodeSafetyBlocked)
	}
}

func TestCheckJob_UnknownID(t *testing.T) {
	h := newHarness(t)
	_, err := h.call(t, "check_job", `{"job_id":"nope"}`)
	var te *mcptool.Error
	if !errors.As(err, &te) || te.Code != toolerr.CodeJobNotFound {
		t.Fatalf("err = %v, want job_not_found", err)
	}
}

func TestGetUsage_ReturnsTheManual(t *testing.T) {
	h := newHarness(t)
	out, err := h.call(t, "get_usage", `{}`)
	if err != nil {
		t.Fatalf("get_usage: %v", err)
	}
	if text, ok := out.(string); !ok || !strings.Contains(text, "workspace") {
		t.Errorf("unexpected usage result: %#v", out)
	}
}

func TestClassify(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code string
	}{
		{"safety", asr.ErrSafetyBlock, toolerr.CodeSafetyBlocked},
		{"mode conflict", asr.ErrModeConflict, toolerr.CodeModeConflict},
		{"empty", transcript.ErrEmpty, toolerr.CodeEmptyTranscript},
		{"missing project", errors.New("GCP project is required: set ..."), toolerr.CodeProjectRequired},
		{"missing credentials", errors.New("could not find default credentials"), toolerr.CodeCredentials},
		{"anything else", errors.New("boom"), toolerr.CodeTranscribeFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var te *mcptool.Error
			if !errors.As(classify(tt.err), &te) {
				t.Fatalf("classify did not produce a structured error for %v", tt.err)
			}
			if te.Code != tt.code {
				t.Errorf("code = %q, want %q", te.Code, tt.code)
			}
		})
	}

	// An error that already carries a code keeps it rather than being
	// re-classified into something vaguer.
	original := mcptool.NewError(toolerr.CodeInputNotFound, "gone")
	var te *mcptool.Error
	if !errors.As(classify(original), &te) || te.Code != toolerr.CodeInputNotFound {
		t.Error("classify overwrote an existing structured code")
	}
}

// The diagnosis is the only signal an agent has that a structurally perfect
// transcript is substantively wrong, so it must reach the result.
func TestResult_CarriesTheDiagnosisAsAWarning(t *testing.T) {
	h := newHarness(t)
	r := sampleTranscript()
	// Diarization that returned one speaker for a two-turn conversation.
	r.Segments[1].Speaker = r.Segments[0].Speaker
	h.fake.result = r

	status := h.await(t, submit(t, h, `{"audio":"meeting.m4a"}`))
	result := toMap(t, status["result"])
	warning, _ := result["warning"].(string)
	if !strings.Contains(warning, "single speaker") {
		t.Errorf("warning = %q, want the single-speaker diagnosis", warning)
	}
}

// An absolute recording is read where it lies rather than staged: the caller
// could have read it itself, and copying an hour of audio in to transcribe it
// would be pure waste (organization ADR-021 §7).
func TestTranscribe_ReadsAnAbsoluteRecordingInPlace(t *testing.T) {
	h := newHarness(t)
	outside := filepath.Join(t.TempDir(), "interview.m4a")
	if err := os.WriteFile(outside, []byte("not really audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := h.call(t, "transcribe", `{"audio":`+strconv.Quote(outside)+`}`)
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	status := h.await(t, toMap(t, out)["job_id"].(string))
	if status["state"] != "done" {
		t.Fatalf("state = %v: %v", status["state"], status["error"])
	}
	want, err := filepath.EvalSymlinks(outside)
	if err != nil {
		t.Fatal(err)
	}
	if h.fake.seen.Audio != want {
		t.Errorf("the API client was handed %q, want the recording where it lies (%q)", h.fake.seen.Audio, want)
	}
}

// The floor under that: a recording named in a credential location is refused.
func TestTranscribe_RefusesARecordingInACredentialLocation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ssh := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(ssh, 0o700); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(ssh, "notes.m4a")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t)
	_, err := h.call(t, "transcribe", `{"audio":`+strconv.Quote(secret)+`}`)
	var te *mcptool.Error
	if !errors.As(err, &te) || te.Code != toolerr.CodePathNotAllowed {
		t.Errorf("err = %v, want path_not_allowed", err)
	}
}

// TestMissingAudioErrorNamesThePathAndTheEscape is the regression for what a
// real agent did with the old message (voice-scribe, 2026-09-14). Told only
// "place it in the workspace", it invented ~/sessions/current_session/work, was
// denied, read get_usage, re-made the recording and finally passed an absolute
// path — four rounds to recover from one sentence that named nothing.
func TestMissingAudioErrorNamesThePathAndTheEscape(t *testing.T) {
	h := newHarness(t)

	// The check happens on the call that supplied the argument, not in the
	// job: a recording that is not there cannot become there later.
	_, err := h.call(t, "transcribe", `{"audio":"not-there.m4a"}`)
	if err == nil {
		t.Fatal("transcribing a file that is not in the workspace must fail")
	}
	msg := err.Error()
	if !strings.Contains(msg, filepath.Join(h.root, "default", "not-there.m4a")) {
		t.Errorf("error does not name the path it looked for: %q", msg)
	}
	if !strings.Contains(msg, "absolute path") {
		t.Errorf("error does not offer the absolute-path escape: %q", msg)
	}
}

// TestRelativeAudioFallsBackToTheWorkDir: an agent that has just written a file
// puts it where it is working, not in a subdirectory it did not choose. Two
// real sessions (2026-09-14, voice-scribe) lost rounds to the workspace being
// one level below the work directory, so a relative name is looked for in both.
func TestRelativeAudioFallsBackToTheWorkDir(t *testing.T) {
	h := newHarness(t)
	if err := os.WriteFile(filepath.Join(h.root, "loose.m4a"), []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := h.call(t, "transcribe", `{"audio":"loose.m4a"}`)
	if err != nil {
		t.Fatalf("a recording in the work directory must be found: %v", err)
	}
	jobID, ok := out.(map[string]any)["job_id"].(string)
	if !ok {
		t.Fatalf("transcribe did not enqueue: %v", out)
	}
	// Drain it: a job still writing when the test returns races TempDir cleanup.
	if st := h.await(t, jobID); st["state"] != "done" {
		t.Fatalf("job did not finish: %v", st)
	}
}

// TestAbsoluteAudioAtTheWrongLevelIsPointedAtTheRightOne is the regression for
// a session that passed <work_dir>/x.aiff for a file at <work_dir>/<id>/x.aiff.
func TestAbsoluteAudioAtTheWrongLevelIsPointedAtTheRightOne(t *testing.T) {
	h := newHarness(t)
	_, err := h.call(t, "transcribe", `{"audio":`+strconv.Quote(filepath.Join(h.root, "meeting.m4a"))+`}`)
	if err == nil {
		t.Fatal("a path one level too high must fail")
	}
	if !strings.Contains(err.Error(), filepath.Join(h.root, "default", "meeting.m4a")) {
		t.Errorf("error does not point at the file that is actually there: %q", err)
	}
}

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/job"

	"github.com/nlink-jp/gem-scribe/internal/mcp/toolerr"
)

// check_job's answer keeps the shape it had before mcptool/job, word for
// word, with only the state spellings changed (ADR-0006).
func TestStatusOfKeepsTheOldShape(t *testing.T) {
	q := time.Date(2026, 11, 29, 1, 2, 3, 0, time.UTC)
	s, f := q.Add(time.Second), q.Add(2*time.Second)
	for _, c := range []struct {
		name string
		snap job.Snapshot[Progress]
		want string
	}{
		{"queued", job.Snapshot[Progress]{ID: "j", State: job.Queued, QueuedAt: q},
			`{"job_id":"j","state":"queued","progress":{"fraction":0},"queued_at":"2026-11-29T01:02:03Z"}`},
		{"running", job.Snapshot[Progress]{ID: "j", State: job.Running, Progress: Progress{Fraction: 0.1, Message: "sending audio to Vertex AI"}, QueuedAt: q, StartedAt: s},
			`{"job_id":"j","state":"running","progress":{"fraction":0.1,"message":"sending audio to Vertex AI"},"queued_at":"2026-11-29T01:02:03Z","started_at":"2026-11-29T01:02:04Z"}`},
		{"done: fraction 1", job.Snapshot[Progress]{ID: "j", State: job.Done, Progress: Progress{Fraction: 0.9, Message: "writing transcript"}, Result: map[string]any{"path": "output/a.json"}, QueuedAt: q, StartedAt: s, FinishedAt: f},
			`{"job_id":"j","state":"done","progress":{"fraction":1,"message":"writing transcript"},"result":{"path":"output/a.json"},"queued_at":"2026-11-29T01:02:03Z","started_at":"2026-11-29T01:02:04Z","finished_at":"2026-11-29T01:02:05Z"}`},
		{"failed with a code", job.Snapshot[Progress]{ID: "j", State: job.Failed, Err: mcptool.NewError(toolerr.CodeSafetyBlocked, "refused"), QueuedAt: q, StartedAt: s, FinishedAt: f},
			`{"job_id":"j","state":"failed","progress":{"fraction":0},"error":{"code":"safety_blocked","message":"refused"},"queued_at":"2026-11-29T01:02:03Z","started_at":"2026-11-29T01:02:04Z","finished_at":"2026-11-29T01:02:05Z"}`},
		{"failed without one", job.Snapshot[Progress]{ID: "j", State: job.Failed, Err: errors.New("panic: boom"), QueuedAt: q, StartedAt: s, FinishedAt: f},
			`{"job_id":"j","state":"failed","progress":{"fraction":0},"error":{"code":"transcribe_failed","message":"panic: boom"},"queued_at":"2026-11-29T01:02:03Z","started_at":"2026-11-29T01:02:04Z","finished_at":"2026-11-29T01:02:05Z"}`},
		{"cancelled while it ran", job.Snapshot[Progress]{ID: "j", State: job.Cancelled, Err: context.Canceled, QueuedAt: q, StartedAt: s, FinishedAt: f},
			`{"job_id":"j","state":"cancelled","progress":{"fraction":0},"error":{"code":"transcribe_failed","message":"the job was cancelled: the server shut down while it ran"},"queued_at":"2026-11-29T01:02:03Z","started_at":"2026-11-29T01:02:04Z","finished_at":"2026-11-29T01:02:05Z"}`},
		{"cancelled before it started", job.Snapshot[Progress]{ID: "j", State: job.Cancelled, CancelledBeforeStart: true, Err: context.Canceled, QueuedAt: q, FinishedAt: f},
			`{"job_id":"j","state":"cancelled","progress":{"fraction":0},"error":{"code":"transcribe_failed","message":"the job was cancelled: the server shut down before it started"},"queued_at":"2026-11-29T01:02:03Z","finished_at":"2026-11-29T01:02:05Z"}`},
	} {
		b, err := json.Marshal(statusOf(c.snap))
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, b, c.want)
		}
	}
}

// An unknown job_id says how to recover, naming transcribe (the copy said
// "re-submit generate").
func TestCheckJob_NotFoundSaysResubmitTranscribe(t *testing.T) {
	_, err := newHarness(t).call(t, "check_job", `{"job_id":"nope"}`)
	var te *mcptool.Error
	want := `job "nope" not found — jobs do not survive a server restart; re-submit transcribe (it works from the same workspace)`
	if !errors.As(err, &te) || te.Code != toolerr.CodeJobNotFound || te.Message != want {
		t.Errorf("err = %v\nwant %s", err, want)
	}
}

// Transcriptions run one at a time, in the order submitted: that bounds how
// hard a queue of jobs can hit the project's quota (ADR-0006).
func TestNewJobsRunsOneAtATimeInOrder(t *testing.T) {
	jobs := NewJobs()
	t.Cleanup(func() { jobs.Stop(); jobs.Wait(5 * time.Second) })
	var mu sync.Mutex
	running, most := 0, 0
	var order []int
	for i := 0; i < 6; i++ {
		i := i
		if _, err := jobs.Submit("t", Progress{}, func(context.Context, func(Progress)) (any, error) {
			mu.Lock()
			running++
			most = max(most, running)
			order = append(order, i)
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			mu.Lock()
			running--
			mu.Unlock()
			return nil, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if !jobs.Wait(5 * time.Second) {
		t.Fatal("the jobs did not finish")
	}
	if most != 1 || fmt.Sprint(order) != "[0 1 2 3 4 5]" {
		t.Errorf("at most %d at once, order %v; want 1 and [0 1 2 3 4 5]", most, order)
	}
}

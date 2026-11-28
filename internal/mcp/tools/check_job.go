package tools

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/job"

	"github.com/nlink-jp/gem-scribe/internal/mcp/toolerr"
)

// checkJobArgs are check_job's arguments; their names are its schema's.
type checkJobArgs struct {
	JobID string `json:"job_id"`
}

func registerCheckJob(ms *mcptool.Server, d *Deps) error {
	return mcptool.Add(ms, mcptool.Tool{
		Name: "check_job",
		Description: "Poll a transcribe job: state (queued/running/done/failed/cancelled), progress, and — when done — " +
			"the transcript, carried in the result up to max_bytes with anything past the cap counted. " +
			"Jobs do not survive a server restart; if the job_id is unknown, re-submit transcribe " +
			"(it works from the same workspace).",
		InputSchema: json.RawMessage(`{
  "type": "object",
  "required": ["job_id"],
  "properties": {
    "job_id": {"type": "string"}
  },
  "additionalProperties": false
}`),
	}, func(_ context.Context, in checkJobArgs) (any, error) {
		if in.JobID == "" {
			return nil, argErr("job_id", "job_id must not be empty")
		}
		snap, ok := d.Jobs.Get(in.JobID)
		if !ok {
			return nil, mcptool.Errorf(toolerr.CodeJobNotFound,
				"job %q not found — jobs do not survive a server restart; re-submit transcribe (it works from the same workspace)", in.JobID)
		}
		return statusOf(snap), nil
	})
}

// Status is check_job's answer: the shape it had before mcptool/job, with the
// state spelled as mcptool spells it (ADR-0006).
type Status struct {
	JobID      string         `json:"job_id"`
	State      string         `json:"state"` // queued | running | done | failed | cancelled
	Progress   Progress       `json:"progress"`
	Result     any            `json:"result,omitempty"` // set when done
	Error      *mcptool.Error `json:"error,omitempty"`  // set when failed or cancelled
	QueuedAt   string         `json:"queued_at"`
	StartedAt  string         `json:"started_at,omitempty"`
	FinishedAt string         `json:"finished_at,omitempty"`
}

// statusOf turns a job's snapshot into check_job's answer.
func statusOf(s job.Snapshot[Progress]) Status {
	st := Status{
		JobID:    s.ID,
		State:    string(s.State),
		Progress: s.Progress,
		Result:   s.Result,
		QueuedAt: s.QueuedAt.Format(time.RFC3339),
	}
	if !s.StartedAt.IsZero() {
		st.StartedAt = s.StartedAt.Format(time.RFC3339)
	}
	if !s.FinishedAt.IsZero() {
		st.FinishedAt = s.FinishedAt.Format(time.RFC3339)
	}
	switch s.State {
	case job.Done:
		st.Progress.Fraction = 1
	case job.Failed:
		var te *mcptool.Error
		if errors.As(s.Err, &te) {
			st.Error = te
		} else {
			st.Error = mcptool.NewError(toolerr.CodeTranscribeFailed, s.Err.Error())
		}
	case job.Cancelled:
		// Said as what it is: the server stopped the job on its way out, which
		// is not a job that failed on its own.
		msg := "the job was cancelled: the server shut down while it ran"
		if s.CancelledBeforeStart {
			msg = "the job was cancelled: the server shut down before it started"
		}
		st.Error = mcptool.NewError(toolerr.CodeTranscribeFailed, msg)
	}
	return st
}

// submitError says why the job manager refused a transcription.
func submitError(err error) error {
	switch {
	case errors.Is(err, job.ErrTooMany):
		return mcptool.NewError(toolerr.CodeTooManyJobs,
			"too many transcriptions are queued or running (128); wait for some to finish (check_job) and submit again")
	case errors.Is(err, job.ErrStopped):
		return mcptool.NewError(toolerr.CodeShuttingDown, "the server is shutting down and takes no new transcription")
	}
	return err
}

// Package toolerr holds the stable codes of this server's tool errors. The
// error type itself is nlink-jp/mcptool's (mcptool.NewError, Errorf, With;
// organization ADR-031, ADR-0006): this package is the list of codes only,
// which stays with each server. The values are string literals, which
// usage_test.go reads.
package toolerr

// Stable error codes used across the tool implementations. Adding a new code
// is a no-op for older clients (they fall back to inspecting Message), but
// renaming an existing code is a breaking change.
const (
	CodeInvalidArguments   = "invalid_arguments"
	CodeMissingArgument    = "missing_argument"
	CodeInvalidWorkspaceID = "invalid_workspace_id"
	CodePathNotAllowed     = "path_not_allowed"
	CodeWorkspaceFailed    = "workspace_failed"
	CodeJobNotFound        = "job_not_found"
	// The job manager's refusals (mcptool/job, ADR-0006): too many jobs
	// queued or running, and a transcribe while the server is stopping.
	CodeTooManyJobs  = "too_many_jobs"
	CodeShuttingDown = "shutting_down"

	// Work directory, per organization ADR-021. Split out of path_not_allowed
	// so a caller can tell "you did not pass one" from "it is not there" from
	// "this server refuses to write there".
	CodeWorkDirRequired    = "work_dir_required"
	CodeWorkDirInvalid     = "work_dir_invalid"
	CodeWorkDirNotFound    = "work_dir_not_found"
	CodeWorkDirNotWritable = "work_dir_not_writable"
	CodeWorkDirDenied      = "work_dir_denied"

	// Transcription-specific.
	CodeInputNotFound     = "input_not_found"      // the named recording is missing from the workspace
	CodeUnsupportedFormat = "unsupported_format"   // the file extension is not an audio format the model accepts
	CodeTranscribeFailed  = "transcribe_failed"    // the API call failed
	CodeEmptyTranscript   = "empty_transcript"     // the call succeeded but produced no speech
	CodeSafetyBlocked     = "safety_blocked"       // the safety filter refused the audio
	CodeModeConflict      = "mode_conflict"        // smart was combined with diarization or word timestamps
	CodeProjectRequired   = "project_required"     // no GCP project is configured
	CodeCredentials       = "credentials"          // Application Default Credentials are missing or expired
	CodeTooLargeForInline = "too_large_for_inline" // the file needs a staging bucket that is not configured
)

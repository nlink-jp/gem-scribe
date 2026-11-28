# ADR-0006: The tool conventions come from nlink-jp/mcptool

| Field | Value |
|-------|-------|
| Status | **Accepted** (2026-11-29) |
| Date | 2026-11-29 |
| Binds | gem-scribe |
| Decision makers | nlink-jp maintainers |
| Triggered by | Organization ADR-031 (the MCP tool conventions live in one module; the servers stop copying them). Issue nlink-jp/gem-scribe#2 |

The Japanese version (`docs/ja/adr/0006-tool-conventions-through-mcptool.ja.md`) is the source.

## Context

ADR-0005 moved the protocol layer onto nlink-jp/mcp. The conventions on top of it stayed copied here:
- `internal/mcp/mcpserver` (the registration API, carrying `_meta` on the ctx, writing errors) and `internal/mcp/transport`;
- `internal/mcp/tools`' `unmarshalStrict` (argument decoding, with the retired `work_dir` spellings treated specially);
- `internal/mcp/toolerr`'s error type;
- `internal/mcp/workdir` (the layer carrying pathguard's judgement onto `_meta` and the error type);
- `internal/mcp/job` (the job manager, the trio's copy);
- `cmd`'s serving boilerplate (`notifyContext`, `drainJobs`) and `claimStdout`, which guards stdout.

gem-scribe is family C's second reference and the first of the trio with voice-scribe and image-forge (mcptool's migration policy §7).

## Decision

This follows mcptool's migration policy (`docs/en/migration.md`, up to v0.1.5). What applies here:

1. **What goes (policy §1)**: `mcpserver`, `transport`, `workdir`, `job`, `unmarshalStrict`, `claimStdout` and `drainJobs`. `toolerr` becomes a package of code constants only; errors are made with `mcptool.NewError`, `Errorf` and `With`.
2. **Registering tools (policy §2.1)**: `transcribe` and `check_job` are registered with their argument structs through `mcptool.Add`; `get_usage` through `AddNoArgs`, answering the manual through `mcptool.Text`. Each schema and struct name the same set (registration checks it).
3. **Handlers and errors (policy §2.2)**:
   - a required argument absent or `null` is refused by mcptool as `missing_argument` (`details.argument`); `work_dir` alone is read from `_meta`, and with neither is `work_dir_required` (mcptool v0.1.5; organization ADR-021 §2 and §4);
   - an empty `audio` or `job_id` and the handler's own argument checks (`format`, `speaker_hints`, a subtitle format with `word_timestamps` off) are `invalid_arguments` with the name in `details.argument`; an empty value is `missing_argument` today;
   - the other codes (`mode_conflict`, `input_not_found`, `unsupported_format`, `transcribe_failed` and the rest) stay.
4. **Jobs (policy §2.5)**: `mcptool/job`'s `Manager[Progress]` with `Runners: 1` (today's single FIFO worker):
   - `check_job` builds today's answer (`job_id`, `state`, `progress`, `result`, `error`, the times) from the `Snapshot`;
   - only the state spellings change: a failure becomes `failed` instead of `error`, and a job cancelled as the server stops becomes `cancelled` instead of `error` (`transcribe_failed`); its `error` field keeps today's sentence;
   - with more than 128 jobs live (queued and running), `transcribe` is refused as `too_many_jobs`; today, with one running and 128 queued, the next `Submit` waits (from the 130th). A `transcribe` while the server is stopping is `shutting_down`;
   - the "not found" sentence loses its copy slip ("re-submit generate") and names `transcribe`;
   - a panic in a job becomes `failed` instead of ending the process (mcptool recovers it).
5. **The work directory (policy §2.4)**: `mcptool/workdir.New(pgwd.Options{…})`, passing the protection of this server's config directory and the `work_dir_required` sentence as today. `transcribe` gets its work directory only from `Resolve`.
6. **Serving (policy §2.3)**: `runMCP` builds the server with `mcptool.New` and runs it with `serve.Run`; stdout is guarded by `serve.GuardStdout` (today's `claimStdout`); the jobs are stopped and waited for through `serve.Options.Background` (`DrainTimeout` today's 30 s). `instructions` go into `mcptool.Info` at creation.
7. **Tests (policy §5)**: tool tests are rewritten on `tooltest`; one `tooltest.ProbeMatrix` and one `tooltest.SchemaContract` naming `transcribe`, which returns paths and takes `work_dir` (`check_job` returns paths too, but takes no `work_dir`: it looks the job up by id). Codes are compared whole. Before and after are compared with `mcpsnap` (the before record is v0.7.0). This repository has no e2e (its tests use no GCP project, credentials or network).
8. **Dependency**: `github.com/nlink-jp/mcptool` v0.1.5 (the floor for a server taking `work_dir`, ADR-031 §3).
9. **Version**: a minor bump (v0.8.0).

## Changes clients will see (from mcptool's design §5.1)

- `<`, `>` and `&` arrive unescaped — an `&` in a transcript arrives as `&`, not `\u0026`. The values are the same.
- An unknown name or a wrong type is worded `unknown argument "…"` / `argument "…" must be …` instead of `invalid arguments: json: unknown field "…"`, with the name in `details.argument`. The code stays `invalid_arguments`.
- **A name in another case is refused.** Until now `Audio` passed as `audio`.
- **The retired `work_dir` spellings** (`workspace_root`, `workspaceRoot`, `workspace_dir`) are `invalid_arguments` like any unknown name, not `work_dir_required` with a pointer to the new name (organization ADR-021 §4's one-release grace is over).
- `missing_argument` for a required argument left out carries `details.argument`; an empty value is `invalid_arguments` (3 above).
- With several problems in one call, the first one reported may change (unknown → missing → type).
- A failed job's state is `failed`, one cancelled as the server stops `cancelled`, and `check_job`'s description names these states; beyond 128 live jobs `transcribe` is refused as `too_many_jobs` (4 above).

These changes share one commit: each follows from swapping the shell for mcptool, and none can be had without the others.

## Defects found (closed by the migration)

- A name in another case was accepted (policy §4; 8 in family C).
- Jobs (policy §4; the trio): a panic ended the process; queued jobs stayed "queued" after a cancellation; a `transcribe` after stopping returned a `job_id` whose job stayed queued (and waited for ever with the queue full); a job that never ran was recorded as "cancelled while it ran"; from the 130th, a `Submit` waited; the "not found" sentence carried a copy slip.

## Consequences

- `internal/mcp` keeps only the tools, their schemas, the list of codes and the workspaces.
- A defect in a convention is fixed once in mcptool and reaches this server by a floor raise. voice-scribe and image-forge move the same way.

## Alternatives considered

| Alternative | Why not |
|---|---|
| Keep the job manager and move the rest | The trio's copy and its defects stay (policy §2.5) |
| Keep the pointer for the retired spellings | Organization ADR-021 §4's grace was one release; by the owner's decision (2026-11-28) they get no special treatment |

## References

- Organization ADR-031, ADR-030, ADR-021 §2 and §4
- nlink-jp/mcptool v0.1.5: `docs/en/migration.md`, `docs/en/design.md` §2.3 and §5
- ADR-0004 (pathguard), ADR-0005
- Issue nlink-jp/gem-scribe#2

# AGENTS.md — gem-scribe

## Project summary

Speech-to-text CLI and MCP server on Vertex AI's dedicated transcription model
(`gemini-3.5-transcribe`). Cloud counterpart of voice-scribe; successor to the
archived gem-transcribe. Part of util-series.

The design premise: the model returns speaker turns and word timings as
structured response parts, so nothing asks a language model to emit JSON. That
is what removed gem-transcribe's failure mode on long audio.

## Build commands

```bash
make build          # → dist/gem-scribe
make test           # go test ./...
make test-linux     # same suite on Linux (container)
make check          # vet → test → build
make build-all      # cross-compile 4 platforms (darwin arm64 only)
make package        # archives + notarize darwin
make vuln           # govulncheck over the build; `make package` runs it first and stops on a finding
make verify-release # gate: notarized, fresh, runs at this version, clean linux archives (run before upload)
make brew           # generate the tap formula from the built darwin zip
```

## Module path

`github.com/nlink-jp/gem-scribe`

## Key structure

```
gem-scribe/
├── main.go
├── cmd/
│   ├── root.go            ← cobra root; the root command IS the transcribe command
│   ├── transcribe.go      ← flags, the CLI pipeline, output writing
│   ├── mcp.go             ← `mcp` subcommand, stdout claim
│   └── mcp_wiring.go      ← adapts the CLI pipeline to the MCP tool interface
├── internal/
│   ├── config/            ← TOML + GEMSCRIBE_* / GOOGLE_CLOUD_* env
│   ├── asr/               ← Vertex AI client (asr.go) + response mapping (parse.go)
│   ├── enrich/            ← second pass: translation and speaker naming, over text
│   ├── staging/           ← inline-vs-GCS decision, upload and cleanup
│   ├── transcript/        ← output envelope, formatters, diagnosis
│   └── mcp/               ← tools (on nlink-jp/mcptool, ADR-0006; nlink-jp/mcp, ADR-0005), toolerr (codes only), workspace
└── docs/{en,ja}/          ← RFP, ADRs
```

## Environment variables

- `GEMSCRIBE_PROJECT` (required) — GCP project ID
- `GEMSCRIBE_LOCATION` (default: `global`) — Vertex AI location
- `GEMSCRIBE_MODEL` (default: `gemini-3.5-transcribe-preview`)
- `GEMSCRIBE_SECOND_PASS_MODEL` (default: `gemini-3.7-flash`) — translation and speaker naming
- `GEMSCRIBE_STAGING_BUCKET` — only for audio above 20 MB
- Falls back to `GOOGLE_CLOUD_PROJECT` / `GOOGLE_CLOUD_LOCATION`

## Gotchas

Everything here was measured, not assumed.

- **The MCP protocol is nlink-jp/mcp's, the tool conventions nlink-jp/mcptool's**
  (ADR-0005, ADR-0006; organization ADR-030 §6, ADR-031). Nothing outside the
  module handles `initialize` or `server/discover`. Tools register through
  `mcptool.Add` with their argument structs; `cmd/mcp.go` serves with
  `serve.Run`, guards stdout with `serve.GuardStdout`, and hands the job
  manager (`tools.NewJobs`, mcptool/job, one runner) to it as background work
  drained for `jobDrain`. Tests drive the server through `tooltest` (the
  harness in `tools_test.go`, `contract_test.go`: probe matrix, schema
  contract, refusals compared whole — `invalid_arguments` contains
  `invalid_argument`). `check_job`'s states are mcptool's: `failed`, not
  `error`; `cancelled` for a job the server stopped. An unknown tool is -32602 and a panic in a call -32603 — the
  module's rules. SIGINT and SIGTERM cancel the server's ctx even while it
  waits for input, and once `Serve` returns `serve.Run` stops the job
  manager and waits up to `jobDrain` (the subcommand handled no signal
  before ADR-0005, so a signal killed it mid-job).
- **Containment: the workspace base is verified by real path, because the path
  is handed to code outside any root.** `os.Root` contains operations *within*
  the root but resolves the root path itself normally — measured: `os.OpenRoot`
  on a symlink anchors on the link's target and writes through it without
  error. A link planted at `<work_dir>/<id>` therefore put every read and write
  outside `work_dir` while the call reported success. `workspace.makeBaseDir`
  creates the directory through an `os.Root` on `work_dir` **and** compares
  `filepath.EvalSymlinks` of the result against `<real work_dir>/<id>`; the
  comparison is the part that must stay, because `w.BaseDir` is afterwards
  passed to `os.OpenRoot` and to the staging/upload path.
  `TestEnsureUnderRefusesLinkedWorkspaceDir` pins it.
- **The Gemini 3 family is served from `global` only.** Regional endpoints
  return 404 with a message about the model name. `asr.hintGlobalEndpoint`
  annotates it; do not remove that without a replacement.
- **`customVocabulary` truncates the transcript to its first turn**, silently,
  with `finishReason: STOP`. `generateConfig` must never set it. There is a test.
- **The response never carries `languageCode`**, though the SDK type declares
  it. The envelope's language key comes from the caller's hint and falls back to
  `"und"`.
- **The API does not translate.** `languageCodes` is a detection hint, not an
  output language. Translation is a second pass over the transcript text.
- **Speakers are `spk:N` only.** Real names are a second pass, not ASR.
- **Acoustically similar voices come back as one speaker** with no error.
  `transcript.Diagnose` reports it; the MCP result surfaces it as `warning`.
- **Word timestamps are what give segments their start and end.** Without them
  every segment is zero-length, which is why `srt`/`vtt` are refused.
- **`--smart` excludes diarization and word timestamps.** Passing it alone turns
  both off rather than reporting a conflict the user never chose. The MCP
  `transcribe` tool does the same.
- **Inline requests accept far more than documented** — 87 MB of audio was
  measured to work — but `staging.InlineLimitBytes` stays at 20 MB because that
  headroom is not a contract.
- **The second pass never lets a model author structure either** (ADR-0001
  applies to it). Translation uses a numbered-line protocol: we number the
  slots, the model fills them, and a line that does not come back keeps its
  original. Never replace this with "ask for a JSON array of segments" — that
  is the exact failure the tool was built to remove, reintroduced one layer
  later.
- **A partial second pass must stay visible.** `transcript.Diagnose` derives
  the untranslated count and unresolved labels from the result itself rather
  than trusting a recorded number, so it stays true whichever path produced it.
- **The transcription model is preview.** No GA equivalent exists. The
  second-pass model is deliberately GA so a supporting stage does not inherit a
  preview retirement schedule.
- **The path judgement is nlink-jp/pathguard's, not this repository's.**
  mcptool/workdir only takes `_meta` from the call and carries pathguard's
  errors onto `mcptool.Error` (ADR-0004, ADR-0006). Do not add a location list or a
  name comparison here; a fix to the judgement is a pathguard release and a
  dependency bump.
- **`workdir.Resolver` is built in exactly one place** — `workDirResolver()`
  in `cmd/mcp_wiring.go`, reached only through `newToolDeps`, with
  `workdir.New` (mcptool's) protecting each of `serverOwnedDirs()` with
  `requiredHint`. Those are this server's own
  directories (organization ADR-021 §4), which today is
  `configDir()` = `filepath.Dir(config.DefaultPath())` = `~/.config/gem-scribe`,
  the file holding the Vertex project, region and staging bucket. Deriving it
  from `config.DefaultPath` is the point: a second spelling is how a denial
  drifts away from the location it protects. There is no state directory —
  transcripts go under the caller's `work_dir` and staged audio goes to Cloud
  Storage. A zero `workdir.Resolver{}` refuses every call, and so does an empty
  server directory — tests build one with `testResolver(t)` (a temporary
  server directory). `transcribe` reads its work directory only through
  `Resolve`: a runtime may name it in `_meta` alone, and then the argument is
  empty (mcptool v0.1.5).
- **The workspace directory is judged too.** `workspace.NewManager(check)`
  takes `workdir.Resolver.CheckBeneath`, and `EnsureUnder` judges
  `<work_dir>/<workspace_id>` before making it — `work_dir=~/.config` with
  `workspace_id=gh` is `~/.config/gh`. `newToolDeps` wires both; a Manager
  without a check refuses every workspace.
- **Whether a recording exists never changes the answer.** `resolveAudio`
  places every path it may read — an absolute `audio`, both candidates of a
  relative one (workspace, then `work_dir`), the did-you-mean hint's
  candidates — with `workdir.Where` (`pathguard.Where`, the end of the walk) and judges
  it there with `refusal` before anything asks whether a file exists, each
  relative candidate before it is looked at; for an absolute path existence is
  then asked of the place (`EvalSymlinks(where)`), not re-walked from the
  spelling. Do not give a path that does not resolve a branch of its own, and
  do not stat before `refusal` (ADR-0004, amendment v0.5.2). The code is
  voice-scribe's; keep the two the same. `TestExistenceIsNotRevealed` compares
  the whole answer for a path with and without its file;
  `TestPlacementCorners` pins a link climbing past a file. Seven mutations of
  the order were all caught by assertion.

## Testing notes

- `internal/asr/testdata/*.json` are **real recorded API responses**, not
  hand-written fixtures. Regenerate them from a live call if the shape changes.
- `internal/mcp/tools/usage_test.go` machine-checks `usage.md` against the code:
  every registered tool, every `transcribe` argument, and every error code the
  package emits must appear in the manual.
- The MCP tests use a fake transcriber, so the suite needs no GCP project,
  credentials, or network.

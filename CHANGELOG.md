# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.8.1] - 2026-12-31

### Fixed

- Release archives no longer contain the absolute paths of the machine that built
  them (`go build -trimpath`), and `make verify-release` refuses an
  archive that does.
- Linux archives record `root:root` as the owner of every file. They named the
  account that built them.
- `golang.org/x/net` is v0.64.0, which fixes GO-2026-7051 (excessive CPU use while
  processing internationalized host names). `govulncheck` reports the call as
  reachable from this tool.
- `github.com/go-jose/go-jose/v4` is v4.1.6, which fixes GO-2026-6810,
  GO-2026-6811, GO-2026-6812 and GO-2026-6813. `govulncheck` finds the code in
  the binary, not a call to it.
- Built with Go 1.27.5, which `go.mod` now requires. The published binaries
  were built with Go 1.27.4, whose standard library has GO-2026-7037,
  GO-2026-7038, GO-2026-7039, GO-2026-7049, GO-2026-7051 and GO-2026-7052.

## [0.8.0] - 2026-11-29

### Changed

- **The MCP tools run on the organization's tool-conventions module,
  nlink-jp/mcptool** (ADR-0006, organization ADR-031): `mcpserver`,
  `transport`, `workdir`, `job`, the argument decoder and the stdout claim are
  gone, and `toolerr` keeps only its codes. What a client sees:
  - **`check_job`'s states are `queued`, `running`, `done`, `failed` and
    `cancelled`**: a failed job was `error`, and one the server cancelled as
    it stopped was `error` with `transcribe_failed`; its `error` field keeps
    the same sentence. The tool's description says so.
  - **With 128 transcriptions queued or running, `transcribe` is refused as
    `too_many_jobs`**; with one running and 128 queued, the next used to
    wait. While the server stops it is `shutting_down`. Both are in the
    manual.
  - An argument in another case is refused (`Audio` used to pass as
    `audio`), and so are the retired work-directory spellings
    (`workspace_root` and the like), as unknown arguments rather than
    `work_dir_required` with a pointer to `work_dir`.
  - An unknown or wrong-typed argument is worded `unknown argument "…"` /
    `argument "…" must be …` (was `invalid arguments: json: unknown field
    "…"`), with the argument in `details.argument`; the code is still
    `invalid_arguments`. A required argument left out is `missing_argument`
    with `details.argument`; an empty `audio` or `job_id` is
    `invalid_arguments` naming it.
  - `<`, `>` and `&` arrive unescaped (a transcript's `&` no longer arrives as
    `\u0026`). The values are the same.
  - With several problems in one call, the first one reported may change
    (unknown → missing → type).

### Fixed

- A panic in a transcription job ended the server; it now fails that job.
- After a shutdown's cancellation, queued jobs stayed `queued`; a
  `transcribe` after stopping returned a `job_id` whose job stayed queued
  (and waited for ever with the queue full); a job that never ran was
  recorded as cancelled while it ran; `check_job`'s "not found" sentence said
  "re-submit generate". All closed by mcptool/job.

## [0.7.0] - 2026-11-28

### Added

- **The MCP server speaks both eras of the protocol** (ADR-0005): the
  2026-07-28 revision, whose clients probe with `server/discover`, as well as
  the earlier `initialize` handshake (2025-11-25, 2025-06-18, 2024-11-05; it was
  fixed at 2024-11-05). The protocol layer is now the organization's shared
  module nlink-jp/mcp (organization ADR-030); the tools, their results and the
  instructions are unchanged.

### Changed

- Protocol details of `gem-scribe mcp` now follow the module:
  - an unknown tool is -32602 (it was -32601); `ping` is answered `{}` (it was
    -32601);
  - `tools/list`, `tools/call` and unknown methods before `initialize` are
    refused with -32602;
  - `arguments` that is not an object is refused with -32602;
  - a request with `"id":null` gets -32600 (it was silent, as a notification);
  - a line may be up to 16 MiB (it was 1 MiB); a longer one gets -32600 and
    reading goes on (it stopped the server); a blank line is skipped (it got
    -32700); a batch gets -32600; a line that is not JSON is answered
    "parse error";
  - a failed write to stdout stops the server (it was logged and reading went
    on);
  - a panic in a tool is answered -32603 and the server goes on (it ended the
    process);
  - up to 256 calls wait behind a running one; more are refused with -32603
    "server busy";
  - `notifications/cancelled` cancels a call, which is not answered; a job is
    not cancelled with the call that submitted it;
  - SIGINT and SIGTERM end the server even while it waits for input, within
    the module's shutdown grace (5 s), cancelling the jobs in flight; the
    subcommand handled no signal before, so a signal killed it at once;
  - warnings from the protocol layer go to stderr (they were discarded).

  Requests piped in are still all answered before the server exits at end of
  input.

### Fixed

- A signal, or the end of input while a transcription ran, ended the process
  before the job's cleanup, leaving the recording staged in Cloud Storage. The
  server now cancels its jobs on its way out and waits for them, so the staged
  object is deleted.
- A job taken from the queue after the server's cancellation could still
  start, and a job cancelled while it transcribed still wrote its transcript;
  neither happens now.

## [0.6.2] - 2026-11-24

### Changed

- `make vuln` — and so `make package` — scans every platform in `PLATFORMS`,
  with the environment `build-all` builds each with. It scanned the host's
  build alone, so an advisory in a Linux- or Windows-only package could not
  stop a release.

### Security

- **OpenTelemetry is updated from v1.45.0 to v1.47.0** (`go.opentelemetry.io/otel`,
  `otel/trace`, `otel/metric`, `otel/sdk`, `otel/sdk/metric`; they come in
  through the Vertex AI SDK and the Cloud Storage client).
  `govulncheck` found GO-2026-6974 (CVE-2026-128085, published 2026-11-23:
  attribute value length limits could be bypassed with U+FFFD runes) on the tracing path of those clients, which gem-scribe reaches when
  it stages audio in Cloud Storage and when it calls the transcription model.
  The same update fixes GO-2026-6975 (memory allocation amplification in W3C
  baggage parsing in `go.opentelemetry.io/otel`), whose package gem-scribe imports
  but whose affected code it does not call.
  Two advisories remain that gem-scribe does not call: GO-2026-6278 in
  `github.com/gorilla/websocket` (imported by the SDK; fixed only in an
  untagged commit) and GO-2026-5932 against `x/crypto/openpgp`
  (unmaintained, no fixed release).

## [0.6.1] - 2026-11-14

### Security

- **`golang.org/x/net` is updated from v0.56.0 to v0.62.0, and the Go floor is
  raised to 1.27.4** (it was 1.27.0). `govulncheck` reported five HTTP/2
  advisories (GO-2026-6603, -6610, -6611, -6612, -6617) as reachable through
  that module. Measured: built with Go 1.27, x/net v0.56.0 already hands the
  connection to Vertex AI to the standard library — a request through the
  same client against a local server was handled by `net/http/internal/http2`.
  The same advisories apply there and are fixed in Go 1.27.2. The binaries of
  v0.6.0 were built with Go 1.27.3, so no released build was exposed; what did
  not guarantee that was `go.mod`, whose `go 1.27.0` accepted a toolchain that
  has them.
- `grpc` moves to v1.83.2, OpenTelemetry to v1.45.0, `x/text` to v0.43.0 and
  `x/crypto` to v0.58.0, for advisories `govulncheck` traced through code
  this build does not run. One advisory remains, against a package this
  build does not import (`x/crypto/openpgp`, unmaintained, no fixed
  release). The Vertex AI SDK is unchanged (v1.70.0).

### Changed

- **`make package` runs the vulnerability check first** (`make vuln`), so a
  release cannot be built past a finding.

## [0.6.0] - 2026-11-04

### Changed

- **An unknown key in `config.toml` is now an error** that names the key,
  where it used to be skipped without a word. A typo such as `bukcet`
  no longer leaves a setting that seems to do nothing. Remove or correct
  the key the message names.
- **The config file is read by nlink-jp/toml** (v0.1.1) instead of the
  third-party `BurntSushi/toml`, so the tool carries no TOML code from
  outside the organization.

## [0.5.4] - 2026-11-04

### Security

- **Checking that `work_dir` is writable no longer writes anything.** The
  check comes from nlink-jp/pathguard, now v0.3.1 (nlink-jp/pathguard#1). It
  used to create and remove a probe file by name after judging the directory
  by name, so a path component swapped for a link in between could put the
  probe inside a protected place. On macOS and Linux it is now `access(2)`
  (`W_OK|X_OK`), which writes nothing. On Windows writability is no longer
  checked, so `work_dir_not_writable` is never returned there; a directory the
  server cannot write to fails later, at the first write. `get_usage` says so.

### Fixed

- **The Linux archives no longer carry macOS file metadata.** macOS `tar` wrote
  each bundled file's extended attributes (`com.apple.provenance`, and a Dropbox
  attribute where the tree is synced) into the `.tar.gz` twice: as AppleDouble
  `._` members, which GNU tar extracts as stray `._<name>` files beside the real
  ones, and as `LIBARCHIVE.xattr.*` / `SCHILY.xattr.*` pax headers, which it
  reports as unknown keywords. `make package` now archives with
  `COPYFILE_DISABLE=1 tar --no-xattrs`; each setting stops one of the two.
  Archives already published still carry them; the files themselves are
  unaffected.

### Internal

- `make verify-release` also judges each Linux archive: no AppleDouble or other
  macOS metadata members — listed with `--options 'tar:!mac-ext'`, because a
  plain macOS listing folds `._` members away — no extended attributes as pax
  headers, and exactly the canonical binary, `README.md` and `LICENSE`, compared
  in the C locale.
- The Linux-archive check in `make verify-release` reads each archive's pax
  headers with Python's `tarfile` instead of grepping the decompressed stream,
  which also matched file text that names the keywords (a bundled CHANGELOG,
  for one).

## [0.5.3] - 2026-09-22

### Fixed

- A path's place is nlink-jp/pathguard v0.3.0's `Where`, the end of its walk.
  It was the last of pathguard's forms, which is a middle hop when a chain of
  links comes back to a spelling it already passed.

### Documentation

- ADR-0004 records why `audio` stays on pathguard's Local policy although it is
  sent to Google: the recipient is the operator's own Google Cloud project, and
  a file that is not audio fails to transcribe and returns nothing.

## [0.5.2] - 2026-09-22

### Security

- **Whether a file exists no longer changes the answer.** An `audio` path in a
  credential or agent-control location was refused when the file was there and
  reported `input_not_found` when it was not, so the answer told the caller
  which secrets exist. Every place a recording may be read from — an absolute
  path, both places a relative name may mean, the "there is a file of that
  name at …" hint — is now judged before it is looked at, and a refused place
  gets the same answer either way (ADR-0004, amendment).
- The hint no longer names a place the floor refuses, and a `.env` file in the
  workspace is refused like one anywhere else (it was answered
  `unsupported_format` when present).

### Changed

- An absolute `audio` with `..` after a file or a missing name is opened where
  pathguard places it (the `..` applied to what exists) rather than answered
  `input_not_found` as the kernel would.

## [0.5.1] - 2026-09-22

### Security

- **The workspace directory is judged, not only `work_dir`.** `work_dir=~/.config`
  with `workspace_id=gh` made the workspace `~/.config/gh`, a credential
  directory, and transcripts were written into it. `<work_dir>/<workspace_id>`
  is now refused with `work_dir_denied` wherever `work_dir` itself would be.
  The hole was present since the work-directory contract (ADR-0002).
- A path holding a NUL byte is refused (pathguard v0.2.0).

## [0.5.0] - 2026-09-22

### Changed

- **Path judgement moved to [nlink-jp/pathguard](https://github.com/nlink-jp/pathguard)**
  (ADR-0004). `internal/mcp/workdir` is now an adapter onto it; the resolver is
  built with `workdir.NewResolver(serverOwnedDirs()...)`. Places are compared by
  file identity and by names folded the way the disk folds them, instead of by
  name.
- `transcribe` now **refuses** the real places under your home from the list
  gem-agent and lagent use — newly `~/.kube`, `~/.config/gh`, `~/.azure`,
  `~/.terraform.d`, `~/.gemini`, `~/.config/mcp-bridge`, `~/.netrc`, `~/.npmrc`,
  `~/.pypirc`, `~/.git-credentials`, `~/.vault-token`, `~/.docker/config.json`,
  `~/.claude.json`, `~/.bash_history`, `~/.zsh_history` — and every spelling of
  any refused place (another case, a link, a firmlink), and wherever a link
  directly inside one of those directories points (a `~/.ssh/config` that links
  into a sync folder protects the file it points at). When `$HOME` names another
  directory than the account's home, both are protected. Linux `/etc` is refused
  as a `work_dir`.
- `transcribe` now **accepts** `.env.example`, `.env.sample`, `.env.template` and
  `.env.dist` as audio paths (templates, not secrets).
- When the home directory cannot be determined, audio paths and every
  `work_dir` are **refused**; they used to pass unchecked.
- `work_dir_denied` carries `reason` in its `details`.

### Fixed

- **`make verify-release` now fails closed.** Its last block chained unzip, the
  packaged binary's `--version` and `spctl` with `&&` and ended the whole chain
  in `|| true`, so a zip that did not unpack or a binary that did not run exited
  0 and the upload proceeded. Each step is now judged on its own, the packaged
  binary's `--version` must contain the tag being released, and only the
  informational `spctl` line may be ignored. Matches the org template
  (CONVENTIONS.md §Code Signing → Verifying a release).

### Tests

- The per-tool contract tests fail when no tool is registered. They loop over
  the registered tools, and with an empty list every one of them passed without
  examining anything.

## [0.4.5] - 2026-09-21

### Security

- **`work_dir` may no longer be this server's own config directory.**
  Organization ADR-021 §4 closes the work-directory checks with "not a system
  location … and not the server's own config or state directory" →
  `work_dir_denied`, and the resolver has carried a `Denied` list for exactly
  that — but nothing populated it here, so it ran as its zero value. A caller
  could pass `work_dir = ~/.config/gem-scribe` and have the server write
  transcripts in among the file that names the Vertex project, region and
  staging bucket — and read that file back out as workspace contents — on a
  model's say-so. `~/.config/gem-scribe` and everything under it is now
  refused. The path is derived from `config.DefaultPath`, the one place that
  names the config file, so the denial cannot drift away from the location it
  protects, and the resolver is built in one place (`workDirResolver()`) that
  every tool reaches through `tools.Deps`.

## [0.4.4] - 2026-09-21

### Security

- **A symlink planted at `<work_dir>/<workspace_id>` no longer redirects the
  whole workspace.** `os.Root` confines operations inside a root but resolves
  the root path itself normally, so if anything else with write access to your
  work directory (another tool, sandboxed code) left a link at the workspace's
  name, every read and write anchored on the link's target: transcripts were
  written outside the directory you named and the call reported success. The
  workspace directory is now created through an `os.Root` on `work_dir` and
  then verified by real path; a workspace whose name resolves elsewhere is
  refused with `path_not_allowed`, naming the id and what it resolved to.

## [0.4.3] - 2026-09-14

### Added

- `TestEveryRequiredNameIsDeclared` — a schema that lists a name in `required`
  without declaring it in `properties` makes a strict client refuse the whole
  tool list (Vertex AI: "schema at top-level requires unspecified property").
  data-toolbox-mcp shipped exactly that and broke a session outright; the
  existing contract test checked declared ⇒ required only, so the fleet is
  pinned in both directions now.

## [0.4.2] - 2026-09-14

### Changed

- **A relative `audio` is now looked for in `work_dir` itself as well as in the
  workspace** (the workspace wins if both hold the name). The workspace is a
  level below the work directory the caller named, which is not where an agent
  that has just written a file puts it: two real sessions lost rounds to exactly
  that. An absolute path anywhere readable was already accepted, so resolving a
  relative name one level up costs no containment.
- **An absolute `audio` that is not there now says where the file actually is**,
  when a file of that name sits in the workspace or the work directory. A
  session passed `<work_dir>/x.aiff` for a file at `<work_dir>/<id>/x.aiff` and
  spent a round discovering the level. The search is those two directories
  only — never a tree walk.

## [0.4.1] - 2026-09-14

### Fixed

- **`input_not_found` named nothing.** "input %q is not in the workspace —
  place it there first" does not say where the workspace is. The error now names
  the absolute path it looked at and offers the escape — a recording may be an
  absolute path to wherever it already is, read in place. (Found on voice-scribe
  with a real agent, which spent four rounds recovering from that one sentence;
  the two servers share this code.)
- The `audio` argument's description says the workspace is
  `<work_dir>/<workspace_id>/`, **a level below `work_dir` itself** — the
  confusion the agent actually had.

## [0.4.0] - 2026-09-14

### Changed

- **Breaking: `inline_threshold` is now `max_bytes`, and the result always
  carries the transcript.** The old threshold switched the *delivery mode*: at
  or below 8 KB you got the whole text, above it you got an `excerpt` and a path
  and no text at all. That is a judgement about your context window, which this
  server cannot make — the same reason splunk-mcp and pcap-analyzer-mcp dropped
  their spills. `max_bytes` (default 65536, `0` means no cap) bounds the
  response and nothing else: the result carries as much text as the cap allows,
  `truncated` and `omitted_bytes` say exactly what it left out, `bytes` stays
  the full size, and `path` / `absolute_path` reach all of it. See
  [ADR-0003](docs/en/adr/0003-response-cap-not-delivery-mode.md); voice-scribe
  carries the same change so the two result types stay identical.
- **The transcript file is written either way, as before.** It is this server's
  product, so `work_dir` stays required (ADR-0002). The cap never decides
  whether the artifact exists.

### Added

- `TestModelFacingTextNamesNoWithdrawnDeliveryMode` — walks the initialize
  instructions, the usage manual and every tool's description and schema for the
  words that described the withdrawn switch. It found two tool descriptions the
  rename had missed.

### Removed

- The `excerpt` field. A preview standing in for text that was withheld has
  nothing to stand in for any more.

## [0.3.2] - 2026-09-14

### Fixed

- **The initialize `instructions` field never mentioned `work_dir`.** It is the
  first thing the model reads about this server — before any tool list — and it
  still described "a workspace directory you prepare" while every tool required
  an argument it did not name. It now states the contract: `work_dir` is the
  absolute path of a directory you can read back, required, with no default.

### Added

- `TestInstructionsNameTheWorkDirContract` — the schema and description tests
  walked `tools/list`; nothing walked what `initialize` returns (ADR-0002).

## [0.3.1] - 2026-09-13

### Fixed

- `get_usage`'s own description still offered to explain "the workspace model
  and workspace_root" — a name 0.3.0 retired and the server now refuses.

### Added

- `TestNoToolDescriptionNamesARetiredWorkDirName` — the schema test caught the
  renamed argument but not the sentence beside it.

## [0.3.0] - 2026-09-13

### Changed

- **Breaking: `workspace_root` is now `work_dir`, and `transcribe` requires it.**
  It means the absolute path of a directory the caller can read back, and there
  is no server-owned default any more — omitting it used to write under
  `~/.local/share/gem-scribe/mcp-workspaces`, which no calling agent can open, so
  the job succeeded and the path it returned did not. A call still sending
  `workspace_root` (or `workspaceRoot` / `workspace_dir`) is refused with
  `work_dir_required` naming the replacement. See
  [ADR-0002](docs/en/adr/0002-work-dir-contract.md); organization ADR-021.
- `audio` may now be an absolute path to a recording anywhere readable, read in
  place and never copied. Credential and agent-control locations (`~/.ssh`,
  `~/.aws`, `~/.gnupg`, `~/.config/gcloud`, `~/Library/Keychains`, `~/.claude`,
  `~/.codex`, any `.env`) are refused, checked on the path as given and on its
  symlink-resolved form.
- A runtime may supply the directory instead of the model: the server reads
  `_meta["jp.nlink/work_dir"]` when the argument is absent. The argument wins.
- Results echo the resolved `work_dir` and `workspace_id`.

### Added

- `work_dir_required`, `work_dir_invalid`, `work_dir_not_found`,
  `work_dir_not_writable`, `work_dir_denied` — five codes that say which part of
  the contract failed. The work directory must already exist (the server does not
  create it), be writable, and not be a system or credential location.

## [0.2.1] - 2026-08-31

### Changed

- The `workspace_root` argument now says plainly that the caller should pass a
  root it can read back: every result is returned as a path under that root, so
  a workspace the caller cannot open leaves it holding a path to nothing. Text
  only — the behaviour is unchanged.

## [0.2.0] - 2026-08-30

### Added

- **Translation and speaker naming** — `--translate en` adds a translation
  beside the original, and `--speaker-hint 田中,佐藤` assigns real names to the
  model's `spk:N` labels. Both are exposed on the MCP `transcribe` tool as
  `translate_to` and `speaker_hints`. This is the capability gem-transcribe had
  and this tool did not.
- Both run as a second pass **over the transcript text**, after the transcript
  exists, and neither lets a model author structure: translation numbers the
  slots and reads back the numbers, so a line that does not return keeps its
  original text rather than costing the transcript. A speaker label the
  transcript does not identify keeps its label — omitting is correct where
  guessing is not.
- Two diagnoses for the failure that looks most like success: a partially
  translated transcript and speaker labels a naming pass left unresolved. Both
  are derived from the result rather than from a recorded count, and surface as
  `warning` in MCP results and on stderr in the CLI.
- `speaker_hints` without diarization is refused rather than silently ignored —
  there are no labels to assign names to.

## [0.1.0] - 2026-08-30

### Added

- Initial implementation: transcription CLI and stdio MCP server on Vertex AI's
  dedicated transcription model.
- CLI: JSON / text / Markdown / SRT / VTT output, speaker diarization, word-level
  timestamps, SMART mode, BCP-47 language hints, local files and `gs://` URIs.
- MCP server (`gem-scribe mcp`): `get_usage`, `transcribe`, `check_job` — the
  same tool names and shapes as voice-scribe, so an agent drives either the same
  way. Asynchronous jobs, workspace containment enforced with `os.Root`.
- Output envelope compatible with voice-scribe and the archived gem-transcribe,
  so one downstream parser reads all three.
- Inline audio by default, with Cloud Storage staging above 20 MB: a short
  recording works before any bucket exists.
- Actionable hint on the 404 a regional endpoint returns for a Gemini 3 model,
  which otherwise says nothing about the location being the cause.
- Diagnosis of transcripts that are well-formed but probably wrong — diarization
  that found one speaker in a conversation, an experimental speaker count, or a
  transcript with no timings — surfaced as `warning` in MCP results.

# ADR-0006: ツールの作法を nlink-jp/mcptool にする

| 項目 | 値 |
|-------|-----|
| Status | **Accepted**（2026-11-29） |
| Date | 2026-11-29 |
| Binds | gem-scribe |
| Decision makers | nlink-jp maintainers |
| Triggered by | 組織 ADR-031（MCP のツールの作法を 1 つのモジュールに置き、サーバは写すのをやめる）。issue nlink-jp/gem-scribe#2 |

## Context

ADR-0005 で、プロトコル層を nlink-jp/mcp に移した。その上の作法は、このリポに写したままだった。
- `internal/mcp/mcpserver`（登録の API、`_meta` を ctx に載せる口、エラーの書き出し）と `internal/mcp/transport`
- `internal/mcp/tools` の `unmarshalStrict`（引数の読み取り。やめた `work_dir` の綴りを特別に扱う）
- `internal/mcp/toolerr` のエラーの型
- `internal/mcp/workdir`（pathguard の判定を `_meta` とエラーの型に取り次ぐ層）
- `internal/mcp/job`（ジョブの管理。三つ子の写し）
- `cmd` の起動の定型（`notifyContext`・`drainJobs`）と、標準出力を守る `claimStdout`

gem-scribe は家系 C の 2 本目の参照実装で、voice-scribe・image-forge と組む三つ子の 1 本目である（mcptool の移行の方針 §7）。

## Decision

mcptool の移行の方針（`docs/ja/migration.ja.md`、v0.1.5 まで）に従う。このリポに当てはまる項目は次のとおり。

1. **消すもの（方針 §1）**: `mcpserver`・`transport`・`workdir`・`job`・`unmarshalStrict`・`claimStdout`・`drainJobs`。`toolerr` はコードの定数だけの包みにする。エラーは `mcptool.NewError`・`Errorf`・`With` で作る。
2. **ツールの登録（方針 §2.1）**: `transcribe` と `check_job` は、引数の構造体を `mcptool.Add` で登録する。`get_usage` は `AddNoArgs` で登録し、説明書を `mcptool.Text` で返す。スキーマと構造体の名前の集合は一致していた（登録が確かめる）。
3. **ハンドラとエラー（方針 §2.2）**:
   - 必須の引数が無い・`null` のときは、mcptool が `missing_argument` で断る（`details.argument`）。`work_dir` だけは別で、`_meta` から読み、どちらも無ければ `work_dir_required` である（mcptool v0.1.5。組織 ADR-021 §2・§4）。
   - 空の `audio`・`job_id` と、ハンドラの中の引数の検査（`format`、`speaker_hints`、字幕の形式と `word_timestamps`）は `invalid_arguments` にして、`details.argument` に名前を入れる。空の値は、いまは `missing_argument` で返していた。
   - ほかのコード（`mode_conflict`・`input_not_found`・`unsupported_format`・`transcribe_failed` など）は、いまのまま。
4. **ジョブ（方針 §2.5）**: `mcptool/job` の `Manager[Progress]` を `Runners: 1` で使う（いまの FIFO の 1 本と同じ）。
   - `check_job` の答えは、いまの形（`job_id`・`state`・`progress`・`result`・`error`・時刻）を `Snapshot` から組み立てる。
   - 状態の綴りだけが変わる。失敗は `error` から `failed` になる。サーバが止まるときに取り消したジョブは、`error`（`transcribe_failed`）から `cancelled` になる。`error` の欄は、いまと同じ文を持つ。
   - 生きているジョブ（待ちと実行中）が 128 あると、次の `transcribe` は `too_many_jobs` で断る。いまは、1 本が走り 128 本が待っているとき、次の `Submit` が待ったままになっていた（130 個目から）。止まる途中の `transcribe` は `shutting_down` で断る。
   - 「見つからない」の文は、写し間違い（「re-submit generate」）を直し、`transcribe` を言う。
   - ジョブの中の panic は、プロセスを落とさず `failed` になる（mcptool が拾う）。
5. **work_dir（方針 §2.4）**: `mcptool/workdir.New(pgwd.Options{…})` にする。このサーバの設定の場所を守ることと、`work_dir_required` の一文はそのまま渡す。`transcribe` は作業ディレクトリを `Resolve` だけから得る。
6. **起動（方針 §2.3）**: `runMCP` は `mcptool.New` でサーバを作り、`serve.Run` で動かす。標準出力は `serve.GuardStdout` で守る（いまの `claimStdout`）。ジョブは `serve.Options.Background` で止めて待つ（`DrainTimeout` はいまの 30 秒）。`instructions` は作るときに `mcptool.Info` に入れる。
7. **試験（方針 §5）**: ツールの試験は `tooltest` の上に書き直す。`tooltest.ProbeMatrix` を 1 本と、`tooltest.SchemaContract`（パスを返し `work_dir` を取る `transcribe` を名指し。`check_job` もパスを返すが、`work_dir` を取らない。ジョブの id から引くからである）を 1 本置く。コードは丸ごと比べる。移行の前後は `mcpsnap` で突き合わせる（前の記録は v0.7.0）。このリポには e2e が無い（試験は GCP の project も資格情報もネットワークも使わない）。
8. **依存**: `github.com/nlink-jp/mcptool` v0.1.5 を足す（`work_dir` を取るサーバの下限。ADR-031 §3）。
9. **版**: minor を上げる（v0.8.0）。

## 外から見える変化（mcptool の詳細設計 §5.1 から）

- `<`・`>`・`&` が逃がされずに届く。たとえば文字起こしの `&` が `\u0026` ではなく `&` で届く。値は同じ。
- 未知の名前・型の誤りの文言が、`invalid arguments: json: unknown field "…"` から `unknown argument "…"`・`argument "…" must be …` になり、`details.argument` に名前が入る。コードは、いまと同じ `invalid_arguments`。
- **大文字小文字の違う名前を断る。** いままでは、`Audio` が `audio` として通っていた。
- **やめた `work_dir` の綴り**（`workspace_root`・`workspaceRoot`・`workspace_dir`）は、`work_dir_required` の案内ではなく、ほかの未知の名前と同じ `invalid_arguments` になる（組織 ADR-021 §4 の 1 リリースの猶予は過ぎた）。
- 必須の欠けの `missing_argument` に `details.argument` が入る。空の値は `invalid_arguments` になる（上の 3）。
- 誤りが重なった呼び出しで、最初に返す誤りが変わりうる（未知 → 必須 → 型の順）。
- ジョブの失敗の状態が `failed`、サーバが止まるときの取り消しが `cancelled` になる。`check_job` の説明も、この状態を挙げる。生きているジョブが 128 を超えると `too_many_jobs` で断る（上の 4）。

これらの変化は 1 つのコミットにまとめる。どれも殻を mcptool に替えたことから生じ、ほかと切り離しては得られない。

## 見つけた不具合（移行で閉じる）

- 大文字小文字の違う名前を受け入れていた（方針 §4、家系 C の 8 本）。
- ジョブ（方針 §4、三つ子）: panic でプロセスが終わる。取り消しの後、待ち行列に残ったジョブが「待ち」のまま残る。止まった後の `transcribe` が `job_id` を返し、そのジョブが「待ち」のまま残る（待ち行列が満ちていればいつまでも待つ）。走っていないジョブを「走っている間に取り消された」と記録する。130 個目からの `Submit` が待つ。「見つからない」の文の写し間違い。

## Consequences

- `internal/mcp` には、ツール・スキーマ・コードの一覧・ワークスペースだけが残る。
- 作法の不具合は mcptool の 1 回の修正で直り、下限を上げれば届く。voice-scribe・image-forge は、同じ形で移る。

## Alternatives considered

| 案 | 採らない理由 |
|---|---|
| ジョブの管理を残し、ほかだけ mcptool にする | 三つ子の写しとその不具合が残る。方針 §2.5 |
| やめた綴りの案内を残す | 組織 ADR-021 §4 の猶予は 1 リリース。利用者の判断（2026-11-28）で特別扱いはしない |

## References

- 組織 ADR-031、ADR-030、ADR-021 §2・§4
- nlink-jp/mcptool v0.1.5: `docs/ja/migration.ja.md`、`docs/ja/design.ja.md` §2.3・§5
- ADR-0004（pathguard）、ADR-0005
- issue nlink-jp/gem-scribe#2

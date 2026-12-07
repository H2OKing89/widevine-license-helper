# Widevine License Helper

A small standalone program that obtains Widevine content keys from an external licensing provider on behalf of [audible-rs](https://github.com/mkb79/audible-rs). audible-rs starts the helper and exchanges JSON Lines messages with it over stdin/stdout. The helper talks to the provider; audible-rs keeps everything to do with Audible.

The first and only provider so far is Decrypt Labs. The protocol and project name are provider-neutral.

> **Status: early.** The helper implements the audible-rs maintainer's *review-draft* protocol, which may still change. One live test, in which audible-rs downloaded audio using this helper, has succeeded, with limits described below. Everything else is covered only by synthetic tests. See [Test evidence](#test-evidence) for exactly what each shows. There is no release yet.

## How it fits together

| audible-rs (the bridge) | This helper |
| --- | --- |
| Audible login and authentication | Provider credentials and configuration |
| The authenticated Audible license request | Provider session state, kept in memory |
| Choosing the track and checking its key ID (KID) | Turning a PSSH box into cached keys or a challenge |
| Downloading media and decrypting it | Turning Audible's license response into keys |

The helper never sees Audible credentials, and audible-rs never sees provider credentials. audible-rs's existing local `.wvd` device workflow is unaffected; this helper is an optional alternative.

## Requirements

- **Linux.** On other platforms the helper builds, but it answers a valid `check` with `helper_configuration_error` because safe configuration loading is only implemented for Linux.
- **Go 1.26 or later** to build (use the latest patch release).
- A Decrypt Labs API key and the provider settings described below.

## Build

```sh
scripts/build.sh
```

This builds with the verified Go toolchain (`go1.26.11`, overridable through `GOTOOLCHAIN`) and writes to `dist/`:

- `widevine-license-helper`, the executable;
- `widevine-license-helper.sha256`, its SHA-256;
- `BUILDINFO.txt`, the source commit, the toolchain, the binary's SHA-256 and the `go version -m` build details.

Rebuilding the same source with the same toolchain, build settings and environment gave an identical binary on one Linux machine. Different settings give different binaries: for example, `CGO_ENABLED=0` and `CGO_ENABLED=1` builds differ. With cgo the C compiler and libraries matter too, and builds on other machines haven't been compared. `BUILDINFO.txt` records the settings Go embeds (such as `CGO_ENABLED`, `GOOS` and `GOARCH`), but not the whole environment. The script takes an optional output directory: `scripts/build.sh [--force] [DIR]`. It refuses any destination inside `build/`, including through symlinks, before creating anything. It needs bash 4, GNU coreutils and util-linux `flock`. Check which Go built any binary with `go version -m <binary>`.

**Checking a set.** `scripts/build.sh --verify [DIR]` exits 0 only if all of the following hold, 1 if any fails to, and 2 for a usage error or if the required `flock` tool is missing:

- the three files are regular files;
- the `.sha256` file is exactly the line the script writes for the binary's actual SHA-256, and `BUILDINFO.txt` has exactly one `binary_sha256` line naming the same hash;
- no staging directory (`.build-*`) records a publication that didn't finish, because it was killed or its rollback failed. Such a destination is reported as unresolved even if the hashes agree.

It holds a shared lock on the destination while checking, so it waits for a publication by this script to finish. Run it before trusting outputs after a crash or kill. Matching hashes show only that the files describe a binary with these bytes, not that they came from the same run or which source was compiled: byte-identical binaries built from different commits can't be told apart. Removing an unresolved staging directory without restoring its `.prev` or rebuilding discards that evidence.

**Source commit.** The commit is marked `-dirty` if `git status` shows changes, including untracked files. It is also marked `-dirty` if any build input is outside the repository, isn't in HEAD (ignored files included), or has raw bytes on disk that differ from its HEAD blob. Build inputs are the files the build compiles or embeds, as `go list` reports them for the toolchain and platform, from the main module and from any module replaced by a local directory (`replace … => ./dir`). They also include `go.mod`, `go.sum` and each such replacement's `go.mod`. The raw-bytes comparison applies no git attributes and runs no clean filters, so stale stat data, end-of-line normalization and filters can't hide an edit. A checkout that eol settings or a smudge filter (such as Git LFS) changed therefore counts as `-dirty`; `git status` itself may still run configured clean filters. The standard library and modules from the module cache (required, or replaced by a module version) are not checked. If any index entry is marked assume-unchanged or skip-worktree, which makes `git status` skip its contents, the commit is recorded as `unknown`. It is also `unknown` if the repository or module root contains a newline, because build-input paths cannot be compared reliably in that case. Only this script's untracked outputs in the destination, and files inside the staging directory this run created, are ignored; other `.build-*` entries and tracked files in the output directory count like any other source. `GOWORK` is set to `off`. The status is read before and after the build. If HEAD or the status changed, or either can't be read, the commit is recorded as `unknown`. This is not proof of the exact compiled source: an edit undone before the build finishes, a further change to an already modified file that isn't a build input, and inputs outside the repository's files (the toolchain itself, environment such as `CGO_CFLAGS`, C headers and libraries) aren't checked.

**Publication.** Assuming the destination is writable only by you and processes you trust:

- Before building, outputs that are symlinks (dangling or not) or not regular files are refused, even with `--force`; without `--force` any existing output is refused.
- Outputs are built in a private staging directory inside the destination, then published while holding an advisory lock on it. The lock serializes runs of this script only.
- Without `--force` each file is hard-linked into place, which never replaces an existing name, so an output that appears during the build makes the build fail. With `--force` each file is renamed into place, replacing whatever is there (a symlink included) without following it, after the previous set is kept as hard links in the staging directory.
- If publication fails, or is interrupted by INT, TERM or HUP, it is rolled back: the previous set is restored and this run's files removed. A file is removed only after it has been moved into the private staging directory and found to be the exact file (device and inode) this run created; anything else is put back without replacing a name. Until publication or rollback ends, a private link to each new file is kept in the staging directory, so its inode can't be reused by another file in the meantime. If rollback can't complete, the staging directory, holding the backups, is kept and its location reported.

Not guaranteed: SIGKILL, a crash or power loss during publication can leave a mixed set and a staging directory; `--verify` reports the destination as unresolved while that staging directory remains. With `--force`, the staging directory's `.prev` holds the complete previous set only once all its backups have been made: an interruption while they are being made leaves `.prev` partial, but the destination still unchanged. Without `--force` there is no `.prev`. Nothing is fsynced, so after power loss files may also be empty or missing. Another process that writes to the destination without this script isn't coordinated by the lock: with `--force` its entries may be replaced, rollback briefly moves an entry aside to check it, and `--verify` can't detect a mixed set whose hashes agree. If others can write to the destination, none of these guarantees hold.

The executable takes no command-line arguments; audible-rs runs it and talks to it over stdin/stdout.

## Configuration

Point `WIDEVINE_HELPER_CONFIG` at a JSON file. The values below are placeholders:

```json
{
  "api_key": "<provider API key>",
  "scheme": "ChromeCDM",
  "service": "<provider service identifier>",
  "service_certificate_b64": "<service certificate, standard padded base64>",
  "get_cached_keys": true
}
```

| Field | Required | Notes |
| --- | --- | --- |
| `api_key` | Yes | Visible ASCII only. |
| `scheme` | Yes | One of `ChromeCDM`, `L3`, `Widevine`, `L1`, `L2`. |
| `service_certificate_b64` | Yes | Canonical standard base64, non-empty. |
| `service` | For `L1` and `L2` | Optional for other schemes. |
| `get_cached_keys` | No | Asks the provider to return cached keys if it has them. The provider may return cached keys either way. |

Unknown fields are rejected. The file is read only when a title is actually requested, so audible-rs's setup check works without it.

**Keep the file private.** The helper refuses to read it unless all of these are true:

- it is a regular file, not a symlink;
- it has no group or other permissions (for example `chmod 600`);
- it is no larger than 64 KiB.

Keep its directory and any backups private too; file permission checks can't protect against an untrusted parent directory.

## Diagnostics (optional)

The helper can write a small diagnostic record of each session to a private directory. It is **off by default**; with it off, nothing is written and behavior is unchanged. It never writes to stdout (reserved for the protocol) or stderr (which audible-rs discards).

### Opting in

1. Create a directory that only you can access. The helper never creates it or changes its permissions:

   ```sh
   install -d -m 700 /path/to/private/helper-diagnostics
   ```

   Only the directory itself is checked, so its parent directories must not be writable by anyone else.

2. Set `WIDEVINE_HELPER_DIAGNOSTICS_DIR` to that directory's **absolute** path in the helper's environment. If audible-rs, a wrapper script or a sandbox clears or filters the environment, pass the variable explicitly (for example in the helper command, `env WIDEVINE_HELPER_DIAGNOSTICS_DIR=... /path/to/widevine-license-helper`), and allow the helper to write to the directory. The audible-rs `feat/widevine-helper` bridge at `85778fc` does not clear the environment; in the synthetic harness the variable reached the helper unchanged. A launcher or sandbox that clears the environment has not been tested.

An unset or empty variable disables diagnostics.

### What happens

- Each helper process creates one new file, `widevine-helper-<UTC time>-<random>.jsonl`, with mode `0600`. Files are created exclusively and without following symlinks; existing files are never opened, appended to or overwritten. Concurrent helpers write separate files.
- A setup-only `check` also creates a file.
- **If diagnostics are enabled but unusable, the helper refuses to work.** It answers `check` with `helper_configuration_error` and exits 1, before reading its configuration or contacting the provider. Unusable means:
  - the path is not absolute or doesn't exist;
  - the path is a symlink, or not a directory;
  - the directory is not owned by you, or has any group or other permissions;
  - the directory already holds 1024 or more entries;
  - the file can't be created.
- If a write fails, is short, or takes longer than 500 ms, the helper attempts no further records for that process and carries on with the protocol unchanged. A write that timed out is not cancelled and may still complete before the process exits. The helper doesn't fsync the file.
- Each record is at most 256 bytes, each file at most 32 records and 4 KiB.

**A file is complete only if its sequence numbers run 1, 2, 3, … without gaps and the last record is `session_end`.** Otherwise the helper was stopped or diagnostics failed partway through, and the file only shows how far recording got, not how far the session got. For example, the tested audible-rs branch kills the helper after Audible declines a license request.

### Records

Each line is a JSON object:

```json
{"v":1,"seq":4,"t_ms":212,"event":"provider_call","step":"get_request","branch":"cached_keys","outcome":"ok","duration_ms":211}
```

| Field | Values |
| --- | --- |
| `v` | Schema version, `1`. |
| `seq` | 1, 2, 3, … within the file. |
| `t_ms` | Milliseconds since the diagnostic file was opened, which happens after a valid `check` has been read. Capped at one hour. |
| `event` | `session_open`, `check_ok_sent`, `start_received`, `provider_call`, `license_request_sent`, `license_response_received`, `result_ready`, `result_sent`, `session_end`. |
| `step` | On `provider_call`: `get_request` or `decrypt_response`. |
| `branch` | `cached_keys` or `challenge`. |
| `outcome` | `ok` or `error`; on `session_end` also `setup_only` (input ended after `check`) or `cancelled` (input ended while waiting for `license_response`). |
| `error` | One of the [error codes](#errors) below, or `stdout_failed` (a protocol frame couldn't be written). |
| `stage` | On a failed `session_end`: `check`, `start`, `config`, `get_request`, `license_response`, `decrypt_response` or `output`. |
| `http_status` | On a failed `provider_call`: the provider's non-200 HTTP status, if any. Only values from 100 to 599 are recorded. |
| `duration_ms` | On `provider_call`: time for that provider call. On `session_end`: time since the helper started reading input, which also includes any wait for `check` before the file was opened. Capped at one hour. |

The sequence of `event` values shows which path a session took:

- **Cached keys:** `provider_call` (`get_request`, `ok`, `branch` `cached_keys`), then `result_ready` and `result_sent`.
- **Fresh license:**
  - `provider_call` (`get_request`, `ok`, `branch` `challenge`), then `license_request_sent`;
  - then `license_response_received`, `provider_call` (`decrypt_response`, `ok`), `result_ready` and `result_sent`.

`result_ready` is written after the key frame has been validated and just before it is sent. Only `result_sent` and a `session_end` with `outcome` `ok` confirm that the send succeeded; both are written only after it does. If the send fails, the file ends with a `session_end` whose `outcome` is `error` (`stdout_failed`), which doesn't confirm delivery. A bridge that stops the helper as soon as it has the keys can leave a file ending at `result_ready`.

If an incomplete file has a `challenge` branch but no `license_response_received`, it doesn't show whether the helper received a license response: the helper may have been stopped while waiting, or recording may have stopped while the exchange went on.

The branch is recorded only after the provider's response has been validated. It reflects what the provider actually returned, not the `get_cached_keys` setting: the provider may return cached keys even when you didn't ask for them.

**Never recorded:**

- credentials and API keys;
- the configuration;
- ASINs, PSSH boxes, challenges and license responses;
- provider session IDs, KIDs and content keys;
- certificates;
- URLs and headers;
- error text, provider messages and unknown provider fields;
- raw payloads of any kind.

All text values come from the fixed lists above. A value outside those lists stops diagnostics for that process rather than being written.

**What diagnostics do not show.** `http_status` is the provider's status, never Audible's; the helper never sees Audible's responses. A record shows what the helper observed; it doesn't verify:

- Audible's acceptance of a license request;
- device security level or hardware attestation (for example L1);
- whether the keys match the selected track;
- where media came from;
- decryption or playback, including Dolby Atmos.

**Retention is up to you.** Files are small but accumulate; delete them when you no longer need them. Once the directory reaches 1024 entries the helper refuses to start sessions until you clear it or turn diagnostics off. (Concurrent helpers can each add one file past the limit.) The files contain no secrets, but they do show when the helper ran. Keep the directory private and out of backups you share.

## Protocol overview

Each message is one UTF-8 JSON object per line, at most 1 MiB including the newline, in the form `{"version":1,"message":"...","data":{...}}`. Binary values are standard padded base64.

A session with a fresh license exchange looks like this (`→` is audible-rs to helper, `←` is helper to audible-rs):

```text
→ {"version":1,"message":"check","data":{"api":"widevine"}}
← {"version":1,"message":"check_ok","data":{"api":"widevine","capabilities":["cache"],"contract":1}}
→ {"version":1,"message":"widevine_start","data":{"asin":"<ASIN>","pssh_b64":"<complete PSSH box>"}}
← {"version":1,"message":"license_request","data":{"challenge_b64":"<challenge>"}}
→ {"version":1,"message":"license_response","data":{"license_b64":"<Audible license response>"}}
← {"version":1,"message":"keys","data":{"keys":[{"kid_b64":"<KID>","key_b64":"<key>"}]}}
```

- **Setup only:** if stdin closes after `check_ok`, the helper exits successfully.
- **Cache hit:** the helper answers `widevine_start` with `cached_keys` (same `keys` shape) and the session ends there.
- **One session per process.** Start a new process for each title.
- `pssh_b64` must be a complete Widevine PSSH box (version 0 or 1), not just its inner initialization data.
- The helper validates every returned KID and key (16 bytes each) but does not check them against the selected track. That is audible-rs's job. If cached keys don't include the track's KID, the helper can't force a fresh exchange.

### Errors

On failure the helper writes one error message and exits with status 1:

```text
← {"version":1,"message":"error","error_code":"provider_unavailable"}
```

| `error_code` | Meaning |
| --- | --- |
| `invalid_request` | A malformed, out-of-order or unexpected message from audible-rs. |
| `helper_configuration_error` | Missing or unsafe config file, bad settings, an unsupported platform, or the provider reported invalid credentials (HTTP 401). |
| `provider_unavailable` | Network failure, timeout, rate limiting (HTTP 408/429) or a provider server error. |
| `provider_rejected` | The provider declined the request, including HTTP 403 and other 4xx statuses not listed above. |
| `invalid_provider_response` | The provider's reply was malformed, ambiguous or too large. |

Error messages never include provider diagnostics or sensitive values. Other exit behavior:

- the helper exits 0 after sending `cached_keys` or `keys`, or when stdin closes after `check_ok`;
- it also exits 0, with no further output, if stdin closes while it is waiting for `license_response`. audible-rs can use this to cancel a session, for example when Audible declines the license request.

A clean exit on stdin closing requires the close to fall between messages. If stdin closes partway through a message (no trailing newline), the helper sends `invalid_request` and exits 1.

Each provider call has a 20-second timeout and is never retried. The helper doesn't time out while waiting for audible-rs's next message.

## Known limitations

- The Decrypt Labs adapter is based on an unofficial API reference. The PSSH encoding it sends, the cached-key formats, error behavior and actual entitlement are all unverified. See [the adapter notes](internal/decryptlabs/README.md).
- The audible-rs `feat/widevine-helper` branch preserves the complete PSSH box when the manifest supplies one, and refuses manifests with only raw initialization data.
- The one live test (see [Test evidence](#test-evidence)) did not record which provider path was used and did not use audible-rs's built-in decryption. Each provider path, the built-in decrypt path and audible-rs's `.wvkey` key cache still need their own live checks.
- There is no local CDM fallback and no automatic retry.

## Test evidence

Live and synthetic evidence are kept separate here. Neither alone establishes everything; the gaps are listed.

### Live test

One live test used audible-rs commit `85778fc5a2de761970fe024ea9d1ed7f07df5498` and this helper at commit `a787dfe8138bc99bf0e4031f332385c67a95a78f`, which predates the optional diagnostics:

- An AAC download and a separate spatial-audio download both succeeded using the helper.
- MediaInfo identified the spatial output as Dolby Digital Plus with Dolby Atmos (E-AC-3 JOC). The audio played, and a full software decode completed without error-level diagnostics.

Limits of this evidence:

- **Provider path unknown.** It was not recorded whether either download used provider-cached keys or a fresh license exchange, so neither path can be claimed as verified on its own. The diagnostics above exist to record this in future runs.
- **Media capture unverified.** A common strong validator across the contributing media responses was not established. Downloading media and validating byte ranges are audible-rs's job, not this helper's.
- **Not audible-rs's decryption.** The playable M4B was produced by a separate key-pipe remux tool, not by audible-rs's built-in decrypt path. That remux added no chapters or cover art.
- **Atmos rendering untested.** Immersive Dolby Atmos playback was not tested on an Atmos-capable receiver.
- The test doesn't verify the device security level or hardware attestation.

### Synthetic tests

- **This repository:** the Go test suite runs the real helper entry point in a subprocess, using an in-memory fake provider and generated values only. This includes the diagnostics tests described under Development.
- **Cross-process with audible-rs:** a private harness, not part of either repository, runs 23 cross-process tests: audible-rs `85778fc` against a Go test build of this helper, with a loopback stand-in for Audible and an in-memory provider. It passed 23 of 23 with the helper at `a787dfe`. With the optional diagnostics change applied, it passed 23 of 23 again, both with diagnostics off and with diagnostics enabled.
  - In the enabled run, `WIDEVINE_HELPER_DIAGNOSTICS_DIR` was set only in the test process environment. It reached the helper through audible-rs's bridge and its `sh -c` launch.
  - Each of the 17 helper processes wrote one schema-valid file, and 16 were complete.
  - The exception was the simulated Audible denial: the bridge stopped that helper after `license_request_sent`.
  - In the successful sessions the bridge waited for the helper to exit normally, so `result_sent` and `session_end` were recorded.

  See the [design notes](docs/design.md) for the earlier 19-test version.

## Development

The code is laid out as follows:

- `cmd/widevine-license-helper/` holds the executable and its tests.
- `internal/transport/` holds the size-bounded JSON Lines reader and writer.
- `internal/decryptlabs/` holds the provider adapter.

All checks run offline with synthetic data. No credentials, Audible account or network access are needed.

```sh
go test -buildvcs=false -race -count=1 ./...
go vet -buildvcs=false ./...
python3 -m unittest discover -s tests -v   # repository checks
python3 scripts/check_repo.py
```

Fuzz tests cover the parsers that read untrusted input: `FuzzReadObject` (bridge framing), `FuzzSafeJSON` (bridge messages and configuration), `FuzzValidPSSH`, `FuzzValidateJSON` and `FuzzParseKeys` (provider replies). `go test` runs only their seed inputs; to fuzz one, for example:

```sh
go test -run '^$' -fuzz '^FuzzValidPSSH$' -fuzztime=60s ./internal/decryptlabs
```

CI also runs these, which need network access to fetch the tools (versions are pinned in the workflows):

```sh
golangci-lint run ./...                         # configured in .golangci.yml
GOTOOLCHAIN=go1.26.11 govulncheck ./...         # Go vulnerability database
gitleaks git --redact --log-opts=--all .        # secret scan of all commits
```

`govulncheck` reports vulnerabilities for the Go toolchain it runs with, including the standard library, so select the toolchain explicitly. Go 1.26.11 is the currently verified toolchain: the build and all checks pass with it, and govulncheck v1.10.0 reported no known vulnerabilities in the database used at the time of the scan. An older patch, Go 1.26.8, had reachable standard-library findings. Build releases with Go 1.26.11, which `scripts/build.sh` selects by default. Other Go versions haven't been verified with these tools yet. `.gitleaks.toml` allowlists only specific synthetic test values; never add a real credential to it.

The command tests run the real entry point in a subprocess with a fake provider that exists only in `_test.go` files. The production binary contains no fake-provider path.

The diagnostics tests generate disposable random values for every sensitive item:

- the API key and certificate;
- the PSSH box and ASIN;
- the challenge, license response and session ID;
- the KID and content key;
- a signed URL;
- provider text.

The fake provider echoes these into unknown response fields, error bodies and headers, including the content key ahead of the response that delivers it. The tests then check that none of the values appears in diagnostic files, their names or stderr, in several encodings. Protocol frames are checked separately, because keys legitimately appear there.

These tests and the fixed allowlist reduce the risk of a leak. They can't prove that no encoding or future code path could leak a secret.

On Linux with libseccomp installed, `python3 -B scripts/socket_deny_exec.py` runs a command with selected socket system calls denied, as an extra guard against accidental network use. It only verifies that opening a new IPv4 socket fails, and it is not a complete sandbox: inherited sockets and io_uring are not covered.

**Never commit or post** real API keys, certificates, PSSHs, challenges, licenses or content keys, including in issues and logs. See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## More

- [Design notes](docs/design.md): session lifecycle, size limits and safety details.
- [Changelog](CHANGELOG.md)

This is an independent project, not affiliated with Audible or Decrypt Labs. Licensed under [MIT](LICENSE).

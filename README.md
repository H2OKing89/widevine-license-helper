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

- **Linux, macOS or another Unix.** Linux has the most careful configuration loader and is the only platform whose behavior the tests exercise at run time. Other Unix systems use a simpler loader (single open, then checks on the opened file) that is cross-compiled but untested at run time. Optional [diagnostics](#diagnostics-optional) are Linux-only: if you enable them elsewhere the helper refuses to work. On Windows and other non-Unix platforms the helper builds, but it answers a valid `check` with `helper_configuration_error` because safe configuration loading isn't implemented.
- **Go 1.26 or later** to build (use the latest patch release).
- A Decrypt Labs API key and the provider settings described below.

## Build

```sh
scripts/build.sh [OUTPUT_DIR]
```

This builds with the verified Go toolchain (`go1.26.11`, overridable through `GOTOOLCHAIN`), `-trimpath` and `CGO_ENABLED=0`, and writes to `dist/` (or `OUTPUT_DIR`):

- `widevine-license-helper`, the executable;
- `widevine-license-helper.sha256`, its SHA-256 in `sha256sum` format. Check it with `sha256sum -c widevine-license-helper.sha256` from that directory.

Go embeds the source commit, a modified flag and the build settings in the binary. Read them with `go version -m widevine-license-helper`; `vcs.modified=true` means the tree had uncommitted changes. The script has no locking, rollback or provenance checks. Builds from other machines or toolchains aren't compared, and nothing signs the output.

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

The helper can write a small diagnostic record of each session to a private directory. It is **off by default**; with it off, nothing is written and behavior is unchanged. It never writes to stdout (reserved for the protocol) or stderr (which audible-rs discards). Records contain only fixed event names, categories and bounded numbers, never credentials, keys, PSSH boxes, certificates, URLs or provider text.

To opt in, create a directory only you can access (`install -d -m 700 /path/to/private/helper-diagnostics`) and set `WIDEVINE_HELPER_DIAGNOSTICS_DIR` to its absolute path. **If diagnostics are enabled but unusable, the helper refuses to work.** Diagnostics are Linux-only.

The setup steps, file format, record fields, limits and what the records do and don't show are in [docs/diagnostics.md](docs/diagnostics.md).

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

# Development

The code is laid out as follows:

- `cmd/widevine-license-helper/` holds the executable and its tests.
- `internal/transport/` holds the size-bounded JSON Lines reader and writer.
- `internal/decryptlabs/` holds the provider adapter.
- `internal/strictjson/` validates JSON shared by the executable and adapter.

## Build from source

Install Go 1.26 or later, then run `scripts/build.sh [OUTPUT_DIR]`. By default the
script uses the Go version in `.go-version`, `-trimpath` and `CGO_ENABLED=0`, and writes the binary
and its SHA-256 file to `dist/`. `GOTOOLCHAIN` overrides the toolchain. Set
`GOOS` and `GOARCH` for a cross-build; target names then include the platform.
Local outputs are not signed. For signed downloads and their limits, see
[GitLab release verification](gitlab-release.md#verify-a-gitlab-download).

The beginner download and setup path is in [getting started](getting-started.md).

## Checks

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
GOTOOLCHAIN=go$(cat .go-version) govulncheck ./...  # Go vulnerability database
gitleaks git --redact --log-opts=--all .        # secret scan of all commits
```

`govulncheck` reports vulnerabilities for the Go toolchain it runs with, including the standard library, so select the toolchain explicitly. A later scan found reachable standard-library vulnerabilities in Go 1.26.11. The version in `.go-version` is the default for `scripts/build.sh` and the GitLab Go jobs, and Renovate updates them together; verify a new version against the current vulnerability database and the full test suite before releasing. `.gitleaks.toml` allowlists only specific synthetic test values; never add a real credential to it.

`.go-version` pins the exact Go patch used for releases. GitLab checks that its
Go test, vulnerability scan and release-build images match that version, and
the dormant GitHub release workflow uses and verifies the same pin. Update `.go-version`,
the GitLab Go images and the default in `scripts/build.sh` together. Renovate's
`golang` updates change all three in one merge request (see `renovate.json`).

The tests use subprocesses with fake providers that exist only in `_test.go`
files, and separately build and exercise the real entry point without a live
provider. The production binary contains no fake-provider path.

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

**Never commit or post** real API keys, certificates, PSSHs, challenges, licenses or content keys, including in issues and logs. See [CONTRIBUTING.md](../CONTRIBUTING.md) and [SECURITY.md](../SECURITY.md).

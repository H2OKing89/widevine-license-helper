# Troubleshooting

Start with the [Linux setup guide](getting-started.md). If a command fails, stop at that step rather than continuing with an unverified download or placeholder configuration.

## Download problems

Check your connection and open the [alpha release page](https://gitlab.qking.dev/quentin/widevine-license-helper/-/releases/v0.1.0-alpha.1) in a browser. The helper's Linux downloads are named `widevine-license-helper-linux-amd64` and `widevine-license-helper-linux-arm64`. A `403 Forbidden` response can depend on the client: anonymous `curl` downloads worked in the release check, while a Python-urllib user agent received 403. If `curl` also fails, record the status and report it without sending credentials. Do not execute an incomplete download.

## Verification fails

Run the verification commands in the [setup guide](getting-started.md#3-verify-the-download) from the directory where you downloaded the files. Confirm the key fingerprint matches, the signature says `Verified OK`, and the checksum output names **both** your selected Linux binary and `BUILDINFO.txt` with `OK`. `--ignore-missing` skips other platforms; it does not prove a missing selected file was checked. If a command fails, a line is missing, or the fingerprint differs, stop. Download the files again from the official release page and contact the maintainer if it persists; do not install the file. A checksum alone does not establish who published a file.

## Command not found or permission denied

If `audible` is not found, install [audible-rs](https://github.com/mkb79/audible-rs) and follow its setup instructions. Check that it is audible-rs rather than the separate audible-cli project. If the helper cannot be started, check `ls -l "$HOME/.local/bin/widevine-license-helper"`; use the [installation step](getting-started.md#4-install-the-helper) and ensure your selected download matches `uname -m`. Do not run an unverified binary. A filesystem mounted with `noexec` can also prevent a program from starting; use a location where your user is allowed to execute programs.

## Configuration error

`helper_configuration_error` can mean the configuration file is missing, malformed or not private, the platform or diagnostics settings are unsupported, or the provider returned HTTP 401. Check the file path in the command registered with audible-rs. The file must be a regular file, not a symlink, at most 64 KiB, and readable only by its owner; the setup guide uses mode `600` and a private directory. Check JSON punctuation, permitted field names and scheme, API key, and standard padded base64 certificate against the provider's instructions. Never share those values when asking for help. If optional diagnostics are enabled, an unusable diagnostics directory also causes this error before configuration is read. See [diagnostics](diagnostics.md).

A successful `check_ok` setup handshake does **not** read the provider file or validate credentials. A later title request can therefore fail even after setup succeeds.

## Provider unavailable or rejected

- `provider_unavailable`: the network request failed or timed out, or the provider reported a temporary error or rate limit. Check your connection and try again later. The helper has a 20-second timeout per provider call and does not retry automatically.
- `provider_rejected`: the provider declined the request, including HTTP 403 and other 4xx statuses not mapped to the configuration or availability errors. Check your provider account and entitlement with the provider.
- `invalid_provider_response`: the provider returned a response the helper could not safely use. This alpha uses an unofficial provider reference; collect only safe error information and report the problem.
- `invalid_request`: audible-rs sent a malformed or unexpected protocol message. Check that your audible-rs and helper versions support the same contract, then report the versions and error code.

The helper does not include provider response text in its error codes. The complete protocol error table is in the [protocol reference](protocol.md#errors).

## An existing helper or local CDM

The install command intentionally refuses to replace an existing helper. If you want to update it, first keep a backup and verify the new download, then replace it deliberately. Do not share your private configuration when making a backup.

An audible-rs account can use either a local `.wvd` CDM or a helper, not both. `audible account widevine set --helper ...` refuses to silently replace an existing CDM. If you deliberately want to switch, `audible account widevine remove` clears that account's current Widevine configuration; it leaves the `.wvd` file on disk. Then register the helper. There is no automatic fallback. Consult audible-rs documentation and select the intended account before changing anything.

## Asking for help safely

Share the helper version (`v0.1.0-alpha.1` if you installed this release), audible-rs version, Linux distribution and processor type, the step number, and the fixed error code. Do **not** post API keys, configuration files, certificates, `.wvd` or `.wvkey` files, content keys, PSSH data, challenges, license responses, signed URLs, or raw authenticated logs. Diagnostics are [optional and off by default](diagnostics.md); review any file before sharing it. Report vulnerabilities privately as described in [SECURITY.md](../SECURITY.md).

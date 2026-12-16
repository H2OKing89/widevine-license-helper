# Diagnostics

Need help getting started? Use the [Linux setup guide](getting-started.md) or
[troubleshooting](troubleshooting.md). The reference below describes an optional
feature; you do not need it for ordinary setup.

The helper can write a small diagnostic record of each session to a private directory. It is **off by default**; with it off, nothing is written and behavior is unchanged. It never writes to stdout (reserved for the protocol) or stderr (which audible-rs discards).

## Opting in

1. Create a directory that only you can access. The helper never creates it or changes its permissions:

   ```sh
   install -d -m 700 /path/to/private/helper-diagnostics
   ```

   Only the directory itself is checked, so its parent directories must not be writable by anyone else.

2. Set `WIDEVINE_HELPER_DIAGNOSTICS_DIR` to that directory's **absolute** path in the helper's environment. If audible-rs, a wrapper script or a sandbox clears or filters the environment, pass the variable explicitly (for example in the helper command, `env WIDEVINE_HELPER_DIAGNOSTICS_DIR=... /path/to/widevine-license-helper`), and allow the helper to write to the directory. The audible-rs `feat/widevine-helper` bridge at `85778fc` does not clear the environment; in the synthetic harness the variable reached the helper unchanged. A launcher or sandbox that clears the environment has not been tested.

An unset or empty variable disables diagnostics.

## What happens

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

## Records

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
| `error` | One of the [error codes](protocol.md#errors), or `stdout_failed` (a protocol frame couldn't be written). |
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

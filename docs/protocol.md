# Protocol reference


Each message is one UTF-8 JSON object per line, at most 1 MiB including the newline. Requests and successful responses have the form `{"version":1,"message":"...","data":{...}}`. An error from the helper has no `data`; it is `{"version":1,"message":"error","error_code":"..."}` (see [Errors](#errors)). Binary values are standard padded base64.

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

## Errors

On failure the helper tries to write one error message and exits with status 1:

```text
← {"version":1,"message":"error","error_code":"provider_unavailable"}
```

If writing to stdout fails, the helper exits without a complete error message: with status 1, or, if the stdout pipe was closed, terminated by `SIGPIPE` (the Go runtime's default). Clients must treat end of output or an incomplete line, followed by a nonzero exit status or termination by a signal, as a failure too.

| `error_code` | Meaning |
| --- | --- |
| `invalid_request` | A malformed, out-of-order or unexpected message from audible-rs, including a PSSH box or license that fails validation. |
| `helper_configuration_error` | Missing or unsafe config file, bad settings, an unsupported platform, or the provider reported invalid credentials (HTTP 401). |
| `provider_unavailable` | Network failure, timeout (including HTTP 408), a redirect (3xx; redirects are not followed), rate limiting (HTTP 429) or a provider server error (5xx). |
| `provider_rejected` | The provider declined the request, including HTTP 403 and other 4xx statuses not listed above. |
| `invalid_provider_response` | The provider's reply was malformed, ambiguous or too large. |

Error messages never include provider diagnostics or sensitive values. Other exit behavior:

- the helper exits 0 after sending `cached_keys` or `keys`, or when stdin closes after `check_ok`;
- it also exits 0, with no further output, if stdin closes while it is waiting for `license_response`. audible-rs can use this to cancel a session, for example when Audible declines the license request.

A clean exit on stdin closing requires the close to fall between messages. If stdin closes partway through a message (no trailing newline), the helper sends `invalid_request` and exits 1.

Each provider call has a 20-second timeout and is never retried. The helper doesn't time out while waiting for audible-rs's next message.


# Troubleshooting

Start with the [Linux setup guide](getting-started.md). If a command fails, stop at that step rather than continuing with an unverified download or placeholder configuration. Commands here use the account name `android-helper` from step 0 of the setup guide; replace it with your account's name.

| Symptom | Section |
| --- | --- |
| `STOP: a download failed`, `curl: (22) …` or `403` | [Download problems](#download-problems) |
| Any `STOP` line in step 3, or `STOP: installed file does not match` in step 4 | [Verification fails](#verification-fails) |
| `command not found`, `Permission denied`, `option -o: blank argument` or `STOP: FILE is empty or the download is missing` | [Command not found or permission denied](#command-not-found-or-permission-denied) |
| `the Widevine helper command could not be started` or `could not be run` | [Command not found or permission denied](#command-not-found-or-permission-denied) |
| `helper_configuration_error` | [Configuration error](#configuration-error) |
| `provider_unavailable`, `provider_rejected`, `invalid_provider_response`, `invalid_request` | [Provider and request errors](#provider-and-request-errors) |
| `the Widevine helper's cache holds no key …`, `timed out`, `returned an unexpected response`, `failed (exit …)`, or a message about the PSSH box | [Messages from audible-rs](#messages-from-audible-rs) |
| "A helper already exists", or audible-rs refuses because of a `.wvd` CDM | [An existing helper or local CDM](#an-existing-helper-or-local-cdm) |
| Your API key was pasted or shared somewhere | [If your API key may have leaked](#if-your-api-key-may-have-leaked) |

## Download problems

Check your connection and open the [alpha release page](https://gitlab.qking.dev/H2OKing/widevine-license-helper/-/releases/v0.1.0-alpha.1) in a browser. The helper's Linux downloads are named `widevine-license-helper-linux-amd64` and `widevine-license-helper-linux-arm64`. If `curl` reports `403 Forbidden` or another error, try again later; if it persists, [ask for help](#asking-for-help-safely) with the step and the status code, without sending credentials. If you downloaded with a browser, `wget` or a script and got 403, use the `curl` commands from [step 2](getting-started.md#2-download-the-files) instead: anonymous `curl` downloads worked in the release check, while another client received 403. Do not run an incomplete download.

If you opened a new terminal since step 1, `curl` reports `option -o: blank argument`: run `cd "$HOME/Downloads/widevine-helper-alpha.1"` and your `FILE=` line from step 1 again, then repeat step 2.

## Verification fails

Run the verification commands in [step 3 of the setup guide](getting-started.md#3-verify-the-download) from the folder where you downloaded the files. If you opened a new terminal since step 1, first run `cd "$HOME/Downloads/widevine-helper-alpha.1"` and your `FILE=` line from step 1 again.

- **`STOP: fingerprint differs` or `STOP: signature failed`:** the key or the signature is not the project's. Do not install the file.
- **`STOP: checksum check failed`:** your selected program or `BUILDINFO.txt` is missing, incomplete or altered. Check that `ls -1` lists your selected file name, and that `FILE` is set (`echo "$FILE"`).
- **`STOP: files are not from v0.1.0-alpha.1`:** `BUILDINFO.txt` does not show `tag=v0.1.0-alpha.1` and `commit=5124bad29a791f7308bfd09f3e4d3c43a2efcfa8`. These files are not this release, even though the signature verified: the same key signs every release. Check that the `BASE` line you used ends in `/release-assets/v0.1.0-alpha.1`.

In each case, delete the download folder and repeat steps 2 and 3 in a new, empty folder:

```sh
rm -r "$HOME/Downloads/widevine-helper-alpha.1"
```

If a check still fails, stop and do not install the file; [ask for help](#asking-for-help-safely). A checksum alone does not establish who published a file.

## Command not found or permission denied

- **`bash: openssl: command not found`** (or `curl`, `nano`): install the programs listed under [Before you start](getting-started.md#before-you-start).
- **`audible: command not found`:** install [audible-rs](https://github.com/mkb79/audible-rs) and follow its setup instructions. Check that it is audible-rs rather than the separate audible-cli project.
- **`option -o: blank argument` or `STOP: FILE is empty or the download is missing`:** the terminal has forgotten `FILE`, usually because it is a new window. Run `cd "$HOME/Downloads/widevine-helper-alpha.1"` and your `FILE=` line from step 1 again.
- **The helper cannot be started** (audible-rs says `the Widevine helper command could not be started` or `could not be run`): check `ls -l "$HOME/.local/bin/widevine-license-helper"`, repeat the [installation step](getting-started.md#4-install-the-helper), and make sure your selected download matches `uname -m`. If you moved or removed the program, run the [step 6](getting-started.md#6-register-the-helper-with-audible-rs) command again. Do not run an unverified program. A filesystem mounted with `noexec` can also prevent a program from starting; use a location where your user is allowed to run programs.

## Configuration error

**When did it appear?** At step 6 your configuration file is not the cause, because the helper has not read it yet. On Linux the only cause at that step is the optional `WIDEVINE_HELPER_DIAGNOSTICS_DIR` setting, which can be in the registered command or exported in your shell (check `echo "$WIDEVINE_HELPER_DIAGNOSTICS_DIR"`). Either remove it from both (run `unset WIDEVINE_HELPER_DIAGNOSTICS_DIR`, remove any `export` line for it from files such as `~/.bashrc`, and run the step 6 command from the guide again), or make it the absolute path of an existing folder that you own, that is not a symbolic link, that has mode 700, and that holds fewer than 1024 files. See [diagnostics](diagnostics.md).

If the error appears only when downloading (step 7), check the following in order. Never share your configuration values when asking for help.

1. If you set `WIDEVINE_HELPER_DIAGNOSTICS_DIR`, check it first: the helper checks it at the start of every download. The folder must still exist, be owned by you with mode 700, and hold fewer than 1024 files. Delete old diagnostic files or turn diagnostics off.
2. The registered command contains `WIDEVINE_HELPER_CONFIG=` followed by the full path to `config.json`; there is no default location. Show it with `audible config get accounts.android-helper.widevine_helper`. To correct it, run the [step 6](getting-started.md#6-register-the-helper-with-audible-rs) command again, copied exactly; it replaces the registered command.
3. You own the file (do not create it with `sudo`). `stat -c '%a %F' "$HOME/.config/widevine-license-helper/config.json"` shows `600 regular file` or `400 regular file`. Any group or other permission, even write-only, is rejected. The file must not be a symbolic link and must be at most 64 KiB.
4. The JSON punctuation is valid: run the optional check from [step 5](getting-started.md#5-write-your-private-provider-configuration).
5. Field names are exactly `api_key`, `scheme`, `service`, `service_certificate_b64` and `get_cached_keys`: lowercase, each used once, and no others.
6. `scheme` is exactly one of `ChromeCDM`, `L3`, `Widevine`, `L1`, `L2`.
7. `get_cached_keys` is `true` or `false` without quotes, or left out.
8. The certificate is one unbroken line of standard padded base64, with no spaces or line breaks.
9. The API key is not empty, at most 4096 characters, and has no accented letters, curly quotes or line breaks.
10. For `L1` or `L2`, `service` is not empty. `service` is at most 4096 bytes in UTF-8 (fewer characters if it contains accented or other non-ASCII letters) and `scheme` at most 128.
11. If everything above checks out, the provider may have rejected the key (HTTP 401), but a local check can fail with the same error. To tell them apart, turn on [diagnostics](diagnostics.md) and repeat the download. Open the file written by that download: the newest one, containing `start_received`. Ignore files whose `session_end` has `outcome` `setup_only`; those come from step 6's setup check, which never contacts the provider. In the download's file, a failed `provider_call` record with `http_status` 401 means the provider rejected the key, so check it with the provider. A missing record means something only if the file is [complete](diagnostics.md#what-happens) (sequence numbers without gaps, ending in `session_end`): then the helper stopped before contacting the provider, so recheck the items above. In an incomplete file, a missing record proves nothing; repeat the download.

The helper does not check the folders above the file. To spot a folder other users can write to, run `namei -l "$HOME/.config/widevine-license-helper/config.json"`: no folder you own should show `w` in the 6th or 9th character.

A successful setup handshake at step 6 does **not** read the provider file or validate credentials. A later title request can therefore fail even after setup succeeds.

## Provider and request errors

- `provider_unavailable`: the network request failed or took longer than 20 seconds, or the provider answered with a server error, redirect, timeout or rate limit (HTTP 5xx, 3xx, 408 or 429). Each provider call has its own 20-second limit, and a fresh exchange makes two calls. The helper never retries; run the download again later.
- `provider_rejected`: the provider refused the request, either with an explicit failure reply or with HTTP 403 or another 4xx status (other than 401, 408 and 429). Check your scheme, service and entitlement with the provider.
- `invalid_provider_response`: the provider returned a response the helper could not safely use. This alpha uses an unofficial provider reference; collect only safe error information and report the problem.
- `invalid_request`: the helper refused a message from audible-rs. Either the message was malformed or out of order, or the title's Widevine data (PSSH) or the license from Audible failed the helper's checks. If it happens for every title, check that your audible-rs and helper versions support contract 1. If it happens for only one title, report the error code, both versions and the step. Do not include PSSH, challenge or license data.

The helper does not include provider response text in its error codes. The complete protocol error table is in the [protocol reference](protocol.md#errors).

## An existing helper or local CDM

The install step intentionally refuses to replace an existing helper. If you re-ran step 4 after a successful install, or want to update, roll back or uninstall, follow [Update, roll back or uninstall](getting-started.md#update-roll-back-or-uninstall). Replacing the helper does not change `config.json`; do not copy it.

An audible-rs account can use either a local `.wvd` CDM or a helper, not both. `audible account widevine set --helper ...` refuses to silently replace an existing CDM, but it does replace a helper command already registered for that account. If you deliberately want to switch from a CDM, `audible account widevine remove --account <account name>` (the same account name you used in step 6, typed without the angle brackets) clears that account's current Widevine configuration; it leaves the `.wvd` file on disk. Then register the helper. There is no automatic fallback. Consult audible-rs documentation and select the intended account before changing anything.

## If your API key may have leaked

1. Revoke or regenerate the key with your provider first. Deleting a post does not make the key safe.
2. Put the new key in `config.json` with `nano -w`, then run `chmod 600 "$HOME/.config/widevine-license-helper/config.json"` again.
3. Run `ls -la "$HOME/.config/widevine-license-helper/"` and delete any leftover copy such as `config.json~` or `config.json.save`.
4. If you pasted the key into a terminal: first close every terminal window, because an open terminal writes its history back when it closes. Open one new terminal and run `unset HISTFILE`, so this terminal saves nothing. Then run `nano ~/.bash_history` (or `nano ~/.zsh_history` if you use zsh), delete every line containing the key, save with **Ctrl+O** and **Enter**, exit with **Ctrl+X**, and close that terminal. Clear any clipboard-history app too.
5. Remove old copies from backups or synced folders that include `~/.config`.

## Messages from audible-rs

Some errors come from audible-rs rather than the helper and contain no helper error code. Helper error codes appear as `the Widevine helper failed (<code>)`; look those up under [Provider and request errors](#provider-and-request-errors).

- **`the Widevine helper's cache holds no key for the audio track's key id … cache mismatch`:** the provider returned keys it had stored, but they do not fit this title, and the helper cannot ask for new ones in the same session. Set `"get_cached_keys": false` in `config.json` (see [step 5](getting-started.md#5-write-your-private-provider-configuration)) and run the download again. The provider can still send stored keys, so if the message repeats, [ask for help](#asking-for-help-safely).
- **`could not be started (exit 126/127)` or `could not be run`:** audible-rs could not start the registered command; see [Command not found or permission denied](#command-not-found-or-permission-denied).
- **`is not a Widevine helper` or `speaks an unsupported protocol version`:** the registered command is not this helper, or your audible-rs and helper versions do not share contract 1. Check the registered command with `audible config get accounts.android-helper.widevine_helper` and both versions.
- **`timed out`, `returned an unexpected response` or `failed (exit …)`:** [ask for help](#asking-for-help-safely) with the message, both versions and the step.
- **`requires a complete Widevine PSSH box` or `PSSH box is malformed`:** this title cannot be downloaded with the helper. Report the message and both versions, without the PSSH data.

## Asking for help safely

Open an issue on the project's [GitHub issue tracker](https://github.com/H2OKing89/widevine-license-helper/issues). You need a GitHub account.

Share the helper version (`v0.1.0-alpha.1` if you installed this release), audible-rs version, Linux distribution and processor type, the step number, and the fixed error code. Do **not** post API keys, configuration files, certificates, `.wvd` or `.wvkey` files, content keys, PSSH data, challenges, license responses, signed URLs, or raw authenticated logs. Diagnostics are [optional and off by default](diagnostics.md); review any file before sharing it. Report vulnerabilities privately as described in [SECURITY.md](../SECURITY.md).

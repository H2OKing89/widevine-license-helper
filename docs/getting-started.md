# Beginner's guide: set up the helper on Linux

This guide installs the published `v0.1.0-alpha.1` helper for your own Linux user. It uses a terminal: a window where you type commands. Open your applications menu and search for **Terminal**.

How to use the command boxes:

- Copy the whole box, paste it into the terminal with **Ctrl+Shift+V** (or right-click and choose Paste), and press **Enter**.
- Boxes labelled "You should see" show output. Do not type them. Where the guide says **must** or **exactly**, your output has to match.
- If the terminal shows a `>` prompt and waits, the paste was incomplete: press **Ctrl+C** and paste the whole box again.
- The commands are for bash or zsh, the default on most Linux systems. If a command fails with `Unsupported use of '='` or mentions `set`, your terminal is running fish. Type `bash`, press **Enter**, and start again from step 1 in that window.

**Early test version.** The helper has worked in live tests with development builds of audible-rs, both when the provider returned keys it already held and in a fresh license exchange followed by audible-rs's `--decrypt`. Those tests used one provider setup and a few titles, and the released audible-rs 0.1.0-alpha.13 tag itself has only been checked offline, so a download may still fail even if every step succeeds. If that happens, see [troubleshooting](troubleshooting.md). To undo the setup, see [Update, roll back or uninstall](#update-roll-back-or-uninstall). Details: [test evidence](test-evidence.md).

## What you will do

0. Prepare an Android-registered audible-rs account.
1. Choose the right download for your computer.
2. Download the helper and its verification files.
3. Verify the download.
4. Install the helper.
5. Write your private provider configuration.
6. Register the helper with audible-rs.
7. Download one title to test it.

This guide creates or changes:

| What | Where |
| --- | --- |
| Downloaded and verified files | `~/Downloads/widevine-helper-alpha.1/` |
| The helper program | `~/.local/bin/widevine-license-helper` |
| Your provider configuration (contains your API key) | `~/.config/widevine-license-helper/config.json` |
| The audible-rs account's Widevine setting | `widevine_helper` in the audible-rs configuration |
| The Android-registered audible-rs account from step 0, if you create one | `android-helper` in audible-rs, plus a registered device on your Amazon account |

`~` means your home folder.

## Before you start

You need:

- **Linux on a 64-bit Intel/AMD or ARM computer.** The ARM download is built but has not been run in a recorded test. Windows is not supported: the helper refuses to load its configuration there. macOS builds exist but have not been tested on a Mac, and this guide does not cover them.
- **[audible-rs](https://github.com/mkb79/audible-rs) v0.1.0-alpha.13 or a newer version that supports Widevine helper contract 1**, installed and set up (`audible setup`). Step 6 checks the contract. The `audible` command can also belong to a different project, audible-cli; make sure you installed **audible-rs**.
- **Your provider details.** The helper does not create these. If you do not have them, stop and get them from your provider; do not guess them or post them in an issue.

  | Field | What it is | Where it comes from |
  | --- | --- | --- |
  | API key | Your private Decrypt Labs API key | Your provider account |
  | Scheme | One of `ChromeCDM`, `L3`, `Widevine`, `L1`, `L2`, spelled exactly | Your provider, for your setup |
  | Service identifier | A name for the service; required for `L1` and `L2`, may be empty for others | Your provider, for your setup |
  | Service certificate | A long base64 text | Your provider, for your setup |

- **Internet access and these programs:** `curl`, `openssl`, `sha256sum`, `install` and `nano`. To install them:
  - Debian, Ubuntu or Raspberry Pi OS: `sudo apt update && sudo apt install curl openssl nano`
  - Fedora: `sudo dnf install curl openssl nano`
  - Arch: `sudo pacman -S --needed curl openssl nano`

  `sudo` may ask for your computer's password. `sha256sum` and `install` are already part of every standard Linux system.

Check your audible-rs installation:

```sh
audible --version
```

You should see `audible 0.1.0-alpha.13` or a later version (extra text after `+` is fine). If you see `audible, version 0.…` instead, that is audible-cli, not audible-rs; install audible-rs. If the command is not found, install audible-rs first and open a new terminal if its instructions say to.

Finally, check your processor now, before creating anything:

```sh
uname -m
```

Continue only if it prints `x86_64`, `aarch64` or `arm64`. Otherwise no download exists for your computer, so do not create an audible-rs account for this helper.

## 0. Prepare an Android-registered audible-rs account

The helper works only with an audible-rs account that was registered as an **Android** device. This is about how audible-rs signed in; your computer does not need to be an Android phone.

audible-rs signs in as an iPhone unless you chose `--device android`, and `audible account list` does not show which device type an account uses. If you did not choose Android yourself, add a new registration. This adds a device and leaves your existing account as it is:

```sh
audible account login --device android --name android-helper -m us
```

Replace `us` with your Audible store's country code (for example `uk`, `de` or `ca`). Do not use `--force`, which replaces an existing account. Follow the sign-in instructions audible-rs prints; its account documentation explains them.

audible-rs then asks `New password for the converted auth file:` and `Repeat password:`. This password protects the new account's sign-in file on your computer; the word "converted" also appears for a new sign-in. Nothing appears on screen as you type. Remember it: later commands ask `Password for account "android-helper":`, which is not an error. Type the same password and press **Enter**.

This guide uses the account name `android-helper` in later commands. If you already have an Android-registered account, or chose a different name, replace `android-helper` with that name everywhere below. If you are unsure whether an existing account is Android-registered, step 6 tells you: audible-rs refuses to register the helper on an account that is not.

## 1. Choose the right download

Type:

```sh
uname -m
```

If the output is `x86_64`, copy these lines into the terminal:

```sh
FILE=widevine-license-helper-linux-amd64
echo "Selected: $FILE"
```

If the output is `aarch64` or `arm64`, copy these lines instead:

```sh
FILE=widevine-license-helper-linux-arm64
echo "Selected: $FILE"
```

You should see `Selected:` followed by the file name. If you see `armv7l`, `armv8l` or `i686`, your system is 32-bit and no download exists for it; on a Raspberry Pi you would need a 64-bit operating system. For any other output, stop: this release has no Linux download for your processor.

Keep using the **same terminal window** for steps 1 to 4. The window remembers `FILE`; a new window does not.

## 2. Download the files

> Opened a new terminal since step 1? First run `cd "$HOME/Downloads/widevine-helper-alpha.1"` (if the folder exists) and your `FILE=` line from step 1 again.

The following commands create an empty folder under your Downloads folder, then download the selected program, its signed checksum list, the signature, build information, and the public verification key. They do not ask for your provider details.

```sh
mkdir -p "$HOME/Downloads/widevine-helper-alpha.1"
cd "$HOME/Downloads/widevine-helper-alpha.1"
BASE='https://gitlab.qking.dev/api/v4/projects/6/packages/generic/release-assets/v0.1.0-alpha.1'
curl -fL --proto '=https' --retry 3 -o "$FILE" "$BASE/$FILE" &&
curl -fL --proto '=https' --retry 3 -o SHA256SUMS "$BASE/SHA256SUMS" &&
curl -fL --proto '=https' --retry 3 -o SHA256SUMS.sig "$BASE/SHA256SUMS.sig" &&
curl -fL --proto '=https' --retry 3 -o BUILDINFO.txt "$BASE/BUILDINFO.txt" &&
curl -fL --proto '=https' --retry 3 -o release-signing-public.pub 'https://gitlab.qking.dev/api/v4/projects/6/repository/files/release-signing-public.pub/raw?ref=5124bad29a791f7308bfd09f3e4d3c43a2efcfa8' &&
echo 'DOWNLOADS OK' || echo 'STOP: a download failed'
ls -1
```

You must see `DOWNLOADS OK`, and `ls -1` must list these five names, in any order (`widevine-license-helper-linux-amd64` is shown here; yours is the name you selected in step 1):

```text
BUILDINFO.txt
SHA256SUMS
SHA256SUMS.sig
release-signing-public.pub
widevine-license-helper-linux-amd64
```

If you see `STOP`, do not install anything; see [download troubleshooting](troubleshooting.md#download-problems). The [release page](https://gitlab.qking.dev/H2OKing/widevine-license-helper/-/releases/v0.1.0-alpha.1) lists the same files.

## 3. Verify the download

> Opened a new terminal? First run `cd "$HOME/Downloads/widevine-helper-alpha.1"` and your `FILE=` line from step 1 again.

These checks confirm that the files were signed with the project's release key, that your download matches the signed checksum list, and that the files belong to `v0.1.0-alpha.1`. Run:

```sh
if [ "$(openssl pkey -pubin -in release-signing-public.pub -outform DER | sha256sum | cut -d' ' -f1)" = 29b53b9b33c1e07c84c5e960eea7aa126c2a5ee5c957a6cdace620d687b1bc57 ]; then echo 'FINGERPRINT OK'; else echo 'STOP: fingerprint differs'; fi
openssl dgst -sha256 -verify release-signing-public.pub -signature SHA256SUMS.sig SHA256SUMS && echo 'SIGNATURE OK' || echo 'STOP: signature failed'
if [ -n "$FILE" ] && [ "$(grep -cE "  ($FILE|BUILDINFO\.txt)\$" SHA256SUMS)" -eq 2 ] && grep -E "  ($FILE|BUILDINFO\.txt)\$" SHA256SUMS | sha256sum -c -; then echo 'CHECKSUMS OK'; else echo 'STOP: checksum check failed'; fi
if grep -qFx 'tag=v0.1.0-alpha.1' BUILDINFO.txt && grep -qFx 'commit=5124bad29a791f7308bfd09f3e4d3c43a2efcfa8' BUILDINFO.txt; then echo 'BUILDINFO OK'; else echo 'STOP: files are not from v0.1.0-alpha.1'; fi
```

You must see all four of these lines, among other output such as `Verified OK` and `: OK` lines:

```text
FINGERPRINT OK
SIGNATURE OK
CHECKSUMS OK
BUILDINFO OK
```

Any line starting with `STOP` means do not install; see [verification troubleshooting](troubleshooting.md#verification-fails).

What each check does:

- **Fingerprint:** the public key must have the SHA-256 fingerprint `29b53b9b33c1e07c84c5e960eea7aa126c2a5ee5c957a6cdace620d687b1bc57`.
- **Signature:** the checksum list was signed with that key.
- **Checksums:** your selected program and `BUILDINFO.txt` both match the signed checksum list.
- **Build information:** `BUILDINFO.txt` names tag `v0.1.0-alpha.1` and commit `5124bad29a791f7308bfd09f3e4d3c43a2efcfa8`. The same key signs every release, so this check stops files from a different release being passed off as this one. The file also contains `pipeline=` and `go=` lines; those are expected.

The key, this guide and the downloads all come from the same GitLab server. As an optional cross-check, compare the key with the GitHub mirror's copy at the same commit:

```sh
curl -fsSL --proto '=https' 'https://raw.githubusercontent.com/H2OKing89/widevine-license-helper/5124bad29a791f7308bfd09f3e4d3c43a2efcfa8/release-signing-public.pub' | cmp - release-signing-public.pub && echo 'MIRROR KEY MATCHES' || echo 'STOP: mirror key differs or could not be fetched'
```

If you run this check and see `STOP`, do not install. If `curl` printed a network or HTTP error, try again later; otherwise [ask for help](troubleshooting.md#asking-for-help-safely).

The mirror is copied automatically from GitLab, so this catches a download tampered with on the way to you, not a compromised repository. The signature proves the files were signed with the project key; it is not proof of how the program was built. Background on what the signature does and does not prove: [release verification](gitlab-release.md#verify-a-gitlab-download).

## 4. Install the helper

> Opened a new terminal? Run your `FILE=` line from step 1 again first.

Install the verified program into your personal program folder:

```sh
SRC="$HOME/Downloads/widevine-helper-alpha.1/$FILE"
mkdir -p "$HOME/.local/bin"
if [ -z "$FILE" ] || [ ! -f "$SRC" ]; then
  echo 'STOP: FILE is empty or the download is missing; repeat steps 1-3 in this window.'
elif [ -e "$HOME/.local/bin/widevine-license-helper" ] || [ -L "$HOME/.local/bin/widevine-license-helper" ]; then
  echo 'A helper already exists. See "Update, roll back or uninstall" in the guide.'
else
  install -m 755 "$SRC" "$HOME/.local/bin/widevine-license-helper" && echo 'INSTALLED OK'
fi
```

You should see `INSTALLED OK`. If you see that a helper already exists, do not replace it yet; see [Update, roll back or uninstall](#update-roll-back-or-uninstall). If you are re-running this step after an earlier successful install, the check below tells you whether anything needs replacing.

Confirm that the installed program is the one you verified:

```sh
EXPECTED=$(awk -v f="$FILE" '$2 == f {print $1}' "$HOME/Downloads/widevine-helper-alpha.1/SHA256SUMS")
ACTUAL=$(sha256sum "$HOME/.local/bin/widevine-license-helper" | cut -d' ' -f1)
if [ -n "$EXPECTED" ] && [ "$EXPECTED" = "$ACTUAL" ]; then echo 'INSTALLED FILE OK'; else echo 'STOP: installed file does not match the verified download'; fi
```

You must see `INSTALLED FILE OK`. If you see `STOP`:

- First run `echo "$FILE"`. If it prints nothing, run your `FILE=` line from step 1 and repeat the check.
- If step 4 said a helper already exists, the installed helper is a different build: follow [Update](#update-roll-back-or-uninstall). You have already done steps 1 to 3.
- If you see `STOP` right after `INSTALLED OK`, run `rm "$HOME/.local/bin/widevine-license-helper"`, repeat steps 2 to 4 in a new, empty folder, and [ask for help](troubleshooting.md#asking-for-help-safely) if it happens again.

The helper is started by audible-rs and has no screen of its own. Do not run it by itself to test it. If you start it by accident, it waits silently for input; press **Ctrl+C** to quit.

## 5. Write your private provider configuration

Create a private folder and open a text editor. The parentheses limit the private file-creation setting to the editor, so later downloads are not affected:

```sh
mkdir -p "$HOME/.config/widevine-license-helper"
chmod 700 "$HOME/.config/widevine-license-helper"
( umask 077 && nano -w "$HOME/.config/widevine-license-helper/config.json" )
```

In the editor, enter the following, replacing each value in angle brackets with your provider's value. Keep the double quotes and commas.

```json
{
  "api_key": "<your provider API key>",
  "scheme": "ChromeCDM",
  "service": "<your service identifier, or nothing between the quotes>",
  "service_certificate_b64": "<your provider certificate as one line of base64>",
  "get_cached_keys": true
}
```

- **`api_key`** and **`service_certificate_b64`** are required.
- **`scheme`** must be exactly one of `ChromeCDM`, `L3`, `Widevine`, `L1` or `L2`, including capital letters. `ChromeCDM` is only an example; use the scheme your provider gave you.
- **`service`** is required for `L1` and `L2`. If your setup has no service identifier, write `"service": ""`.
- **The certificate** must be pasted as one unbroken line: only letters, digits, `+` and `/`, possibly ending in `=` or `==`, with no spaces, line breaks or `-----BEGIN` lines.
- **`get_cached_keys`** is optional (leaving it out means `false`) and is written without quotes. `true` asks the provider to reuse keys it already holds for the title. In live tests with the setting off, the provider once returned stored keys anyway and once performed a fresh license exchange, so it may return stored keys even when this is `false`. A live test with `true` has not been recorded.
- Use plain straight quotes (`"`), not curly quotes. Do not leave any angle-bracket placeholder in the file. The API key must not contain accented letters or line breaks.
- Field names must be spelled exactly as shown, in lowercase, each used once. Misspelled, differently capitalised, repeated or extra field names are rejected.

To paste in nano, press **Ctrl+Shift+V** or right-click and choose Paste. To save, press **Ctrl+O**, then **Enter**; to exit, press **Ctrl+X**. Then make sure only you can read the file:

```sh
chmod 600 "$HOME/.config/widevine-license-helper/config.json"
```

Optional check, which prints no secrets:

```sh
F="$HOME/.config/widevine-license-helper/config.json"
stat -c '%a %F' "$F"
grep -c '<your' "$F"
python3 -I -m json.tool < "$F" > /dev/null && echo 'JSON OK'
```

`stat` should print `600 regular file`, `grep` should print `0`, and the last line should print `JSON OK`. An error from that line means a punctuation mistake; `python3: command not found` can be ignored. The helper checks everything else when you download your first title.

**Keeping it private.** Do not paste your key or certificate into a terminal command, issue, chat, screenshot or shared backup. If it may have leaked, see [If your API key may have leaked](troubleshooting.md#if-your-api-key-may-have-leaked).

The helper refuses the file unless it is a regular file (not a symbolic link) with no group or other permissions, such as mode 600 or 400. It does **not** check the folders above it. Keeping `~/.config/widevine-license-helper` at mode 700, and making sure no other user can write to it, to `~/.config` or to your home folder, is up to you. To check, run:

```sh
ls -ld "$HOME" "$HOME/.config" "$HOME/.config/widevine-license-helper"
```

No line should show `w` in the 6th or 9th character. If you back up or sync your home folder, exclude this folder or make sure the backup is encrypted and private.

## 6. Register the helper with audible-rs

Copy this command exactly, replacing `android-helper` if your account has another name. The single quotes keep `$HOME` for audible-rs's shell to expand when it starts the helper; do not put your API key in the command.

```sh
audible account widevine set --account android-helper --helper 'WIDEVINE_HELPER_CONFIG="$HOME/.config/widevine-license-helper/config.json" "$HOME/.local/bin/widevine-license-helper"'
```

If audible-rs asks `Password for account "android-helper":`, type the password you chose in step 0 and press **Enter**. On success audible-rs prints:

```text
set widevine_helper
```

- If audible-rs says the account is registered as a different device and needs an Android one, go back to [step 0](#0-prepare-an-android-registered-audible-rs-account).
- If it refuses because the account already has a local `.wvd` CDM, do not remove the CDM unless you intend to switch: [troubleshooting](troubleshooting.md#an-existing-helper-or-local-cdm) explains the tradeoff.
- Any other message means the helper was not registered; see [troubleshooting](troubleshooting.md).

This setup check means audible-rs started the helper and completed a local handshake. **It does not read the provider configuration or contact the provider**, so it does not prove your provider details work. Running this step again replaces any helper command already registered for that account.

Once registered, audible-rs also uses the helper automatically for streaming-only titles (titles with no standard download), even without `--widevine`. Each such download makes a provider request. To stop this, run `audible account widevine remove --account android-helper`.

## 7. Try one title

These commands may ask for the account password you chose in step 0. First load your library and find a title's ASIN, Audible's 10-character title ID (such as `B08XDZCH78`). Replace the words in quotes with words from a title you own:

```sh
audible library sync --account android-helper
audible library search --account android-helper "words from the title"
```

Then download it, replacing `B0XXXXXXXX` with the ASIN from the search result:

```sh
audible download --account android-helper --asin B0XXXXXXXX --widevine
```

This may need additional audible-rs download options; see its documentation.

- **Expected result:** the encrypted file is saved in your audible-rs download folder, or in the folder given with `--dir`. Without `--decrypt` (or the matching audible-rs configuration setting), you get an encrypted `.cenc` file that media players cannot open.
- **Playable file:** add `--decrypt` to the download command. audible-rs then needs `aaxclean-cli` or `ffmpeg` (version 4.4 or newer) installed; the helper itself only obtains keys. audible-rs's decryption with keys from this helper has worked in one live test, using aaxclean-cli; the ffmpeg path has not been tested live. If the download succeeds but decryption fails, the helper part worked: keep the `.cenc` and `.wvkey` files, do not change `config.json`, and [report](troubleshooting.md#asking-for-help-safely) the audible-rs message and both versions (not the files).
- **Keep the key file private:** audible-rs saves a private `.wvkey` file next to the encrypted `.cenc` file. It holds the key needed to decrypt that file, so keep the two together and out of shared or synced folders. Delete the `.wvkey` only if you also delete its `.cenc`. During `--decrypt`, the key is passed on the decryption tool's command line, where other users logged in to the same computer can see it. Use `--decrypt` only on a computer nobody else logs in to.

For failures, start with [troubleshooting](troubleshooting.md). Optional [diagnostics](diagnostics.md) are off by default and Linux-only.

## You're done

The helper is installed and registered. audible-rs starts it whenever a download needs a Widevine key. To change your provider details later, edit `config.json` with `nano -w` as in step 5; nothing else needs repeating. For problems, see [troubleshooting](troubleshooting.md).

## Update, roll back or uninstall

**Already installed this release?** Run the "installed program" check from [step 4](#4-install-the-helper). If it prints `INSTALLED FILE OK`, nothing needs replacing; continue with step 5.

**Which release is installed?** The helper has no version command. Run `sha256sum "$HOME/.local/bin/widevine-license-helper"` and compare the result with the lines in that release's `SHA256SUMS`.

**Update:** for a newer release, repeat steps 1 to 3 in a new, empty folder, using that release's guide for the file names and expected values. If step 4 sent you here for this same release, you have already done steps 1 to 3: run `cd "$HOME/Downloads/widevine-helper-alpha.1"`. Then, in the same terminal and in that folder, run:

```sh
H="$HOME/.local/bin/widevine-license-helper"
if [ -z "$FILE" ] || [ ! -f "$PWD/$FILE" ] || [ ! -f "$PWD/SHA256SUMS" ]; then
  echo 'STOP: run this in the verified download folder, after your FILE= line from step 1'
elif [ "$(sha256sum < "$H")" = "$(sha256sum < "$PWD/$FILE")" ]; then
  echo 'ALREADY UP TO DATE: nothing was changed'
else
  cp -p "$H" "$H.previous" && install -m 755 "$PWD/$FILE" "$H.new" && mv -f "$H.new" "$H" && echo 'REPLACED'
fi
```

Then check the installed program against this folder's checksum list:

```sh
EXPECTED=$(awk -v f="$FILE" '$2 == f {print $1}' "$PWD/SHA256SUMS")
ACTUAL=$(sha256sum "$HOME/.local/bin/widevine-license-helper" | cut -d' ' -f1)
if [ -n "$EXPECTED" ] && [ "$EXPECTED" = "$ACTUAL" ]; then echo 'INSTALLED FILE OK'; else echo 'STOP: installed file does not match the verified download'; fi
```

You must see `INSTALLED FILE OK`. If you see `STOP` after `REPLACED`, run Roll back below and [ask for help](troubleshooting.md#asking-for-help-safely). The command registered with audible-rs is unchanged, so step 6 does not need repeating. Replacing the helper does not change `config.json`; do not copy it.

**Roll back** to the previous program:

```sh
mv -f "$HOME/.local/bin/widevine-license-helper.previous" "$HOME/.local/bin/widevine-license-helper"
```

**Uninstall:** first find every audible-rs account that uses the helper, because removing the program while an account still points to it breaks that account's Widevine downloads. List your accounts, then check each one, replacing `android-helper` with each account name:

```sh
audible account list
audible config get accounts.android-helper.widevine_helper
```

- If it prints a command that runs the program in `~/.local/bin` (written as `$HOME/.local/bin/widevine-license-helper` or with your home folder spelled out, such as `/home/you/.local/bin/widevine-license-helper`), remove that registration: `audible account widevine remove --account android-helper`. This includes the step 6 command and versions of it with extra settings such as `WIDEVINE_HELPER_DIAGNOSTICS_DIR=`.
- If it prints a command that runs a helper installed somewhere else (for example `/opt/widevine-license-helper`), leave it alone; this uninstall does not touch that copy.
- If it prints a command and you are not sure which program it runs (for example, it calls a script or another name), stop and find out before deleting anything.
- If it prints `… is not set`, that account does not use the helper (it may use a local `.wvd` CDM instead). Do **not** run `widevine remove` for it, because that would remove its CDM setting.

Only when no account prints a command that runs the program in `~/.local/bin` any more, delete it:

```sh
rm -f "$HOME/.local/bin/widevine-license-helper" "$HOME/.local/bin/widevine-license-helper.previous" && echo 'UNINSTALLED'
```

If you created `android-helper` in step 0 only for this helper, `audible account logout --account android-helper` deregisters that device with Amazon and deletes the account from audible-rs. `audible account remove` does not deregister the device.

Optionally delete `~/.config/widevine-license-helper/config.json`, which contains your API key, and the `~/Downloads/widevine-helper-alpha.1` folder.

## Glossary

- **aarch64 / arm64:** names for 64-bit ARM processors, such as those in a Raspberry Pi 4 or 5 running a 64-bit system.
- **ASIN:** Audible's 10-character ID for a title.
- **base64:** a way of writing binary data as letters, digits, `+`, `/` and `=`.
- **CDM / `.wvd`:** a Content Decryption Module. A `.wvd` file is a local CDM that audible-rs can use instead of this helper; an account uses one or the other.
- **`.cenc` / `.wvkey`:** an encrypted audiobook download, and the private file holding the key to decrypt it.
- **Scheme:** the provider's name for the kind of Widevine license request to make.

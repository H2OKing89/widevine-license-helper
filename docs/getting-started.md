# Beginner's guide: set up the helper on Linux

This guide installs the published `v0.1.0-alpha.1` helper for your own Linux user. It uses a terminal: a window where you type commands. Open your applications menu and search for **Terminal**. Copy each command into that window and press **Enter**. Lines shown as output are examples; do not type them.

This is an early alpha. A live provider cache hit worked with an audible-rs branch build; a fresh license exchange and a live session using audible-rs v0.1.0-alpha.13 remain unverified. The helper does not run by itself: audible-rs starts it when needed.

## Before you start

You need:

- Linux on a 64-bit Intel/AMD or ARM machine. The ARM Linux binary is cross-compiled and has no recorded ARM runtime test. This guide does not cover Windows or macOS. macOS builds exist, but have not been tested on a Mac.
- [audible-rs](https://github.com/mkb79/audible-rs) v0.1.0-alpha.13 or a compatible newer version, installed and set up with an Android-registered Audible account. Its commands and account setup are explained in its own documentation. The `audible` command can also belong to a different project, audible-cli; check that you installed **audible-rs**.
- Your own Decrypt Labs API key, the service certificate as standard padded base64, and the scheme and any service identifier supplied for your setup. The helper does not create these. If you do not have them, stop and obtain them from your provider; do not guess or post them in an issue.
- Internet access and the `curl`, `openssl`, `sha256sum`, `install` and `nano` commands. For example, on Ubuntu or Debian, `sudo apt install curl openssl coreutils nano` installs them; other Linux distributions use different package managers. `sudo` may ask for your computer's password.

Check your audible-rs installation:

```sh
audible --version
```

If the command is not found, install audible-rs first and open a new terminal if its instructions say to. If you have more than one Audible account configured, you may need audible-rs's `--account NAME` option in the commands below.

An Android-registered account is an audible-rs account whose device type was
set to Android during sign-in; it does not mean your computer must be an Android
phone. `audible account list` shows configured accounts. If you need to add an
Android registration, read audible-rs's account documentation first: this
creates a device registration and does not convert an existing account. For
example, `audible account login --device android -m us` starts sign-in for the
US marketplace; replace `us` with your own marketplace code before running it.
Choose a distinct account name when prompted and do not use `--force` to replace
an existing account. Follow the sign-in instructions from audible-rs, then use
`--account NAME` to select the Android-registered account if necessary.

## 1. Choose the right download

Type:

```sh
uname -m
```

If the output is `x86_64`, copy this line into the terminal:

```sh
FILE=widevine-license-helper-linux-amd64
```

If the output is `aarch64` or `arm64`, copy this line instead:

```sh
FILE=widevine-license-helper-linux-arm64
```

For any other output, stop: this release does not provide a tested download for it. Keep using the **same terminal window** for the download and installation steps so it remembers `FILE`.

## 2. Download the files

The following commands create a folder under your Downloads folder, then download the selected binary, its signed checksum list, the signature, build information, and the public verification key. They do not ask for your provider credentials.

```sh
mkdir -p "$HOME/Downloads/widevine-helper-alpha.1"
cd "$HOME/Downloads/widevine-helper-alpha.1"
BASE='https://gitlab.qking.dev/api/v4/projects/6/packages/generic/release-assets/v0.1.0-alpha.1'
curl -fL -o "$FILE" "$BASE/$FILE"
curl -fL -o SHA256SUMS "$BASE/SHA256SUMS"
curl -fL -o SHA256SUMS.sig "$BASE/SHA256SUMS.sig"
curl -fL -o BUILDINFO.txt "$BASE/BUILDINFO.txt"
curl -fL -o release-signing-public.pub 'https://gitlab.qking.dev/quentin/widevine-license-helper/-/raw/v0.1.0-alpha.1/release-signing-public.pub'
```

If any `curl` command reports an error, stop; do not install the file. See [download troubleshooting](troubleshooting.md#download-problems). The [release page](https://gitlab.qking.dev/quentin/widevine-license-helper/-/releases/v0.1.0-alpha.1) lists the same assets.

## 3. Verify the download

First, display the public key's fingerprint:

```sh
openssl pkey -pubin -in release-signing-public.pub -outform DER | sha256sum
```

The first part of the output must be exactly:

```text
29b53b9b33c1e07c84c5e960eea7aa126c2a5ee5c957a6cdace620d687b1bc57
```

A key and fingerprint obtained from the same compromised source do not establish identity on their own. For stronger assurance, confirm this fingerprint with the maintainer through a separate trusted channel. Then verify the signature:

```sh
openssl dgst -sha256 -verify release-signing-public.pub -signature SHA256SUMS.sig SHA256SUMS
```

It must say `Verified OK`. Then check the files:

```sh
sha256sum -c --ignore-missing SHA256SUMS
```

The output must include `BUILDINFO.txt: OK` **and** the name you selected in step 1 followed by `: OK`. Only downloaded files are checked; other platform binaries are intentionally absent. If either line is missing, any check fails, or you see an error, stop and see [verification troubleshooting](troubleshooting.md#verification-fails). The signature authenticates the checksums and included build metadata using the project key; it is not independent proof of how the binary was built. More detail is in [release verification](gitlab-release.md#verify-a-gitlab-download).

## 4. Install the helper

Create your personal executable folder and install the file:

```sh
mkdir -p "$HOME/.local/bin"
if [ -e "$HOME/.local/bin/widevine-license-helper" ] || [ -L "$HOME/.local/bin/widevine-license-helper" ]; then
  echo 'A helper already exists. Stop and see the troubleshooting guide before replacing it.'
else
  install -m 755 "$FILE" "$HOME/.local/bin/widevine-license-helper"
fi
```

If you see the existing-helper message, do not continue until you decide what to do with it; see [existing installation](troubleshooting.md#an-existing-helper-or-local-cdm). Otherwise, confirm the file exists:

```sh
ls -l "$HOME/.local/bin/widevine-license-helper"
```

The helper is started by audible-rs and does not have a normal interactive screen. Do not run it by itself to test it.

## 5. Create your private provider configuration

Create a private directory and open a text editor:

```sh
mkdir -p "$HOME/.config/widevine-license-helper"
chmod 700 "$HOME/.config/widevine-license-helper"
umask 077
nano "$HOME/.config/widevine-license-helper/config.json"
```

In the editor, enter the following, replacing the values in angle brackets with the values from your provider. Keep the double quotes and commas. `service` may be empty for some schemes, but is required for `L1` and `L2`; the certificate and API key are required. `ChromeCDM` is an example scheme, not a promise that it matches your account. The permitted schemes are `ChromeCDM`, `L3`, `Widevine`, `L1`, and `L2`.

```json
{
  "api_key": "<your provider API key>",
  "scheme": "ChromeCDM",
  "service": "<your service identifier, or an empty string if optional>",
  "service_certificate_b64": "<your provider certificate in standard padded base64>",
  "get_cached_keys": true
}
```

Use plain text, not curly quotes. Do not leave the angle-bracket placeholders in the file. In nano, press **Ctrl+O**, then **Enter** to save, and **Ctrl+X** to exit. Secure the file:

```sh
chmod 600 "$HOME/.config/widevine-license-helper/config.json"
```

Do not paste your key or certificate into a terminal command, issue, chat, screenshot or shared backup. The helper requires a regular file, not a symbolic link, with no group or other permissions. The directory and its parents must also be trusted. The API key must be nonempty and use printable ASCII (spaces and tabs are accepted); the certificate must be nonempty canonical standard padded base64. Unknown configuration fields are rejected.

## 6. Connect it to audible-rs

Copy this command exactly. The single quotes keep `$HOME` for audible-rs's shell to expand when it starts the helper; do not put your API key in the command.

```sh
audible account widevine set --helper 'WIDEVINE_HELPER_CONFIG="$HOME/.config/widevine-license-helper/config.json" "$HOME/.local/bin/widevine-license-helper"'
```

A successful setup check means audible-rs started the helper and completed a local handshake. **It does not read the provider configuration or contact the provider**, so it does not prove the credentials or a live exchange work.

If an account already has a local `.wvd` CDM configured, audible-rs refuses to replace it automatically. Do not remove it unless you intend to switch: [troubleshooting](troubleshooting.md#an-existing-helper-or-local-cdm) explains the tradeoff.

## 7. Try an eligible title

Use the audible-rs command for a title available to your account, replacing `ASIN` with that title's identifier:

```sh
audible download --asin ASIN --widevine
```

This may need additional audible-rs account or download options; see its documentation. A successful live request is a stronger check than the setup handshake, but alpha compatibility is not guaranteed. `--decrypt` asks audible-rs to decrypt after the download; the helper only obtains keys. audible-rs may save a private `.wvkey` sidecar beside the encrypted `.cenc` file, and its decryption backends pass key material in process arguments. Keep that sidecar private.

For failures, start with [troubleshooting](troubleshooting.md). Optional [diagnostics](diagnostics.md) are off by default and Linux-only.

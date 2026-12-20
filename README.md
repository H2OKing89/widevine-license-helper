# Widevine License Helper

Widevine License Helper is a small program that works with [audible-rs](https://github.com/mkb79/audible-rs) to obtain Widevine license keys through a Decrypt Labs account. audible-rs runs the helper when it needs it; this is not a standalone app or a replacement for Audible.

**Current release: [v0.1.0-alpha.1](https://gitlab.qking.dev/H2OKing/widevine-license-helper/-/releases/v0.1.0-alpha.1).** This is an early test release. Both provider paths have worked in live tests: a cached-key response with an audible-rs branch build, and a fresh license exchange, including audible-rs's built-in decryption, with a development build just after audible-rs v0.1.0-alpha.13. The released alpha.13 tag itself has only been checked offline. See [test evidence](docs/test-evidence.md) for details.

## Start here

1. Read the [beginner's Linux setup guide](docs/getting-started.md). It explains how to download and verify the helper, create its private configuration, and connect it to audible-rs.
2. If something goes wrong, use [troubleshooting](docs/troubleshooting.md).

You need Linux on a 64-bit Intel/AMD or ARM computer, a compatible audible-rs installation with an Android-registered Audible account, and a Decrypt Labs API key and provider settings. You do **not** need to install Go to use a downloaded release. The ARM Linux binary is cross-compiled; no ARM runtime test is recorded. macOS binaries are provided but have not been run on a Mac. Windows is not supported by this helper.

The setup uses a terminal and a private configuration file. The helper does not receive your Audible login; audible-rs does not receive your provider API key. Keep provider credentials, certificates, content keys and diagnostic files private.

## More information

- [Troubleshooting](docs/troubleshooting.md) and [optional diagnostics](docs/diagnostics.md)
- [Release downloads](https://gitlab.qking.dev/H2OKing/widevine-license-helper/-/releases), [release verification](docs/gitlab-release.md), and [changelog](CHANGELOG.md)
- [Build from source and development](docs/development.md), [protocol reference](docs/protocol.md), [design](docs/design.md), and [provider adapter notes](internal/decryptlabs/README.md)
- [Contributing](CONTRIBUTING.md) and [private vulnerability reporting](SECURITY.md)

The canonical repository is on [GitLab](https://gitlab.qking.dev/H2OKing/widevine-license-helper); [GitHub](https://github.com/H2OKing89/widevine-license-helper) is a mirror. This independent project is not affiliated with Audible or Decrypt Labs. Licensed under [MIT](LICENSE).

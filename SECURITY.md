# Security

## Reporting a vulnerability

Please do not open a public issue containing a security vulnerability, account information, credentials, or content keys. Report it privately through [GitHub's private vulnerability reporting](https://github.com/H2OKing89/widevine-license-helper/security/advisories/new). If that is unavailable, contact the maintainer through a private channel you already trust; do not post sensitive details in a public issue. Include the affected version and a minimal synthetic reproduction, not real credentials or content keys.

## Scope and precautions

The helper is implemented but early: it implements the audible-rs [Widevine helper contract v1](https://github.com/mkb79/audible-rs/blob/4e2adfe28480b25f4a73f2ed8622525f207a9da4/docs/widevine-helper-contract.md), has no stable release yet, and Linux is the only platform tested at run time (see the [README](README.md)). Changes must keep provider credentials and certificate material out of command-line arguments, stdout, logs, fixtures, and version control. Stdout is reserved for protocol messages, which may themselves contain sensitive key material and must not be logged by the bridge or helper. The optional diagnostics files must never contain such material either.

Use synthetic data in tests and reports. Git ignore rules are only a safety net, not a substitute for reviewing files before staging or publishing.

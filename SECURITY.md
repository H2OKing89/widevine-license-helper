# Security

## Reporting a vulnerability

Please do not open a public issue containing a security vulnerability, account information, credentials, or content keys. Contact the maintainer privately; if GitHub private vulnerability reporting is enabled for this repository, use the Security tab to submit a private report.

## Scope and precautions

This project is not yet implemented or released. Future changes should keep provider credentials and certificate material out of command-line arguments, stdout, logs, fixtures, and version control. The intended stdout channel is reserved for protocol messages, which may themselves contain sensitive key material and must not be logged by the bridge or helper.

Use synthetic data in tests and reports. Git ignore rules are only a safety net, not a substitute for reviewing files before staging or publishing.

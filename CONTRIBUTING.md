# Contributing

The project is in the planning stage. Before implementing a substantial change, open an issue or discuss the design with the maintainer.

## Development

- Keep provider-specific behavior in this project and the audible-rs helper interface provider-neutral.
- Add focused tests using synthetic data. Tests should not require provider credentials, Audible credentials, live network access, or real media.
- Run `python3 -m unittest discover -s tests -v` and `python3 scripts/check_repo.py`. These checks currently cover repository scaffolding only; add and run implementation-specific checks when code exists.
- Explain changes and any untested behavior in your pull request.

## Sensitive material

Never commit credentials, account files, private service certificates, signed URLs, PSSHs from real titles, challenges, license responses, content keys, or raw authenticated logs. Use clearly synthetic fixtures. Do not include secrets in issues, pull requests, terminal output, or test failures.

See [SECURITY.md](SECURITY.md) for reporting sensitive issues.

# Widevine License Helper

An independent, planned Widevine licensing helper. Its first intended integration is the external-helper interface being developed for [audible-rs](https://github.com/mkb79/audible-rs); Decrypt Labs is the first provider being considered, not part of the project name or generic protocol.

**Status: repository setup only.** The standalone helper has not been implemented or released. There is no executable or supported configuration yet. The helper protocol is still being discussed with the audible-rs maintainer.

## Intended design

- audible-rs starts one helper process per licensing session and communicates with it using JSON Lines over stdin/stdout.
- The helper owns provider-specific configuration and maintains provider-session context in memory. Provider-supplied service certificate material stays with the helper.
- audible-rs retains Audible authentication, the authenticated Audible license request, media downloads, track selection, and decryption. The helper does not receive Audible login credentials.
- The helper can return provider-cached keys, or a challenge for audible-rs to send to Audible. audible-rs verifies returned key IDs against the selected track.
- audible-rs's existing local Widevine device path should remain available; the provider-specific helper is optional.

The experimental Rust/Python integration demonstrated both cached and fresh licensing, but it is not this standalone helper and is not a release of this repository. Protocol details remain subject to maintainer feedback and testing.

## Development

The implementation language, runtime layout, and support for additional providers have not been finalized. Repository-only checks can be run now:

```sh
python3 -m unittest discover -s tests -v
python3 scripts/check_repo.py
```

These checks validate repository documentation and structure only; they do not test the Widevine helper or contact Audible or Decrypt Labs.

See [the design notes](docs/design.md), [CONTRIBUTING.md](CONTRIBUTING.md), and [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). This independent project is not affiliated with Audible or Decrypt Labs.

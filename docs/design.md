# Design notes

This is a working design, not an implemented or finalized contract. The maintainer's current Widevine draft and shared transport are under discussion.

## Boundaries

1. The first intended bridge, audible-rs, starts the configured helper for one licensing session. Other bridge integrations are not yet specified or tested.
2. A local handshake identifies the Widevine contract and optional cache capability. Setup can close stdin after the handshake; a download can continue on the same process.
3. audible-rs sends the selected title's ASIN and complete Widevine PSSH box. The helper obtains either cached keys or a challenge from its provider.
4. For a challenge, audible-rs performs the authenticated Audible request and sends the license response back to the same helper process. The helper asks the provider to process it.
5. The helper returns KID/key pairs. audible-rs checks the returned KID against the selected track and handles media and decryption.

The proposed protocol uses one UTF-8 JSON object per line, 1 MiB per line including LF, a 30-second deadline per exchange and for shutdown, and standard Base64 for binary fields. The current draft asks reviewers to confirm required padding and the absence of embedded whitespace. Those details are not finalized here.

Provider credentials and the provider-supplied service certificate belong to helper configuration. Audible credentials remain in audible-rs. The handshake should not require a title or make a network request. A cached result missing the selected track's KID is a cache mismatch, not proof that a fresh challenge can be forced.

Decrypt Labs is the first intended provider based on the successful experiments. The project name and bridge contract are provider-neutral; additional provider implementations are neither promised nor implemented.

## Decisions and checks before implementation

- Confirm the final Widevine message and error contract with the maintainer, including Base64 validation and handling a manifest that contains raw initialization data rather than a complete PSSH box.
- Choose an implementation language after comparing the tested experimental provider client, maintenance, packaging, and supported platforms. Do not copy code without reviewing its provenance and license notices.
- Design configuration and secret handling, bounded I/O and provider timeouts, and behavior on EOF, cancellation, failed shutdown, and an expired provider session.
- Test the handshake, cache hit, fresh exchange, malformed messages, timeouts, and safe failures with synthetic data and no live provider. Verify the bridge and helper together once both implementations exist.
- Preserve the existing local `.wvd` workflow in audible-rs; this repository does not modify it.

A tested experimental licensing flow is evidence for a design, not evidence that this separate helper has been implemented or that every upstream behavior is supported.

## References

- [audible-rs shared helper transport and FairPlay bridge PR](https://github.com/mkb79/audible-rs/pull/170)
- [FairPlay helper contract at the referenced revision](https://github.com/mkb79/audible-rs/blob/5f152e78c1dbd82992df9ab4e3665364289f9797/docs/fairplay-helper-contract.md)

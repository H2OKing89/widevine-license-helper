# Test evidence

Live and synthetic evidence are kept separate here. Neither alone establishes everything; the gaps are listed.

## Published alpha

GitLab built and published `v0.1.0-alpha.1` from commit
`5124bad29a791f7308bfd09f3e4d3c43a2efcfa8` in
[pipeline 193](https://gitlab.qking.dev/quentin/widevine-license-helper/-/pipelines/193).
Its checks passed, and all four published binaries and the build metadata were
downloaded and checked against the signed checksum list. The signature was
verified with the project public key. This verifies the release files against
that key; it is not independent build provenance, a live provider test, or a
macOS runtime test. Anonymous downloads worked with curl; a Python-urllib user
agent received HTTP 403 during the release check.

## Earlier live test

One live test used audible-rs commit `85778fc5a2de761970fe024ea9d1ed7f07df5498` and this helper at commit `a787dfe8138bc99bf0e4031f332385c67a95a78f`, which predates the optional diagnostics:

- An AAC download and a separate spatial-audio download both succeeded using the helper.
- MediaInfo identified the spatial output as Dolby Digital Plus with Dolby Atmos (E-AC-3 JOC). The audio played, and a full software decode completed without error-level diagnostics.

Limits of this evidence:

- **Provider path unknown for this test.** It was not recorded whether either download used provider-cached keys or a fresh license exchange. The later test below records the cache branch separately.
- **Media capture unverified.** A common strong validator across the contributing media responses was not established. Downloading media and validating byte ranges are audible-rs's job, not this helper's.
- **Not audible-rs's decryption.** The playable M4B was produced by a separate key-pipe remux tool, not by audible-rs's built-in decrypt path. That remux added no chapters or cover art.
- **Atmos rendering untested.** Immersive Dolby Atmos playback was not tested on an Atmos-capable receiver.
- The test doesn't verify the device security level or hardware attestation.

## Later live cached-key test

On December 8, 2026, audible-rs branch commit `9386a1e9e48931410365c742d366fec603fb5ee1` and helper commit `925a448c121612349ee2f0f331553b1d86c08da6` completed a live Widevine AAC encrypted download. Helper diagnostics recorded the provider's `cached_keys` branch and successful delivery to the caller. The request did not ask for cached keys, but the provider returned them anyway.

This was a branch build, **not** the Alpha 13 release. It did not exercise a fresh challenge/license exchange, audible-rs's built-in decryption, playback, or Atmos rendering. The remote media source identity was not independently established. These results do not establish general provider compatibility or entitlement.

## Alpha 13 setup check

audible-rs `v0.1.0-alpha.13` and a helper built from commit `41d44c7a3130a23eab84d01c0b55a56706c48fe6` passed an offline setup handshake. A separate network-isolated synthetic start reached the provider call and failed as expected because networking was unavailable, rather than because the helper configuration was rejected. No live provider request or media download was made in this Alpha 13 check.

## Synthetic tests

- **This repository:** subprocess tests run the session with an in-memory fake
  provider and generated values. A separate production-binary test exercises
  the real entry point through setup and configuration failure without a live
  provider. This includes the diagnostics tests described in
  [development.md](development.md).
- **Cross-process with audible-rs:** a private harness, not part of either repository, runs 23 cross-process tests: audible-rs `85778fc` against a Go test build of this helper, with a loopback stand-in for Audible and an in-memory provider. It passed 23 of 23 with the helper at `a787dfe`. With the optional diagnostics change applied, it passed 23 of 23 again, both with diagnostics off and with diagnostics enabled.
  - In the enabled run, `WIDEVINE_HELPER_DIAGNOSTICS_DIR` was set only in the test process environment. It reached the helper through audible-rs's bridge and its `sh -c` launch.
  - Each of the 17 helper processes wrote one schema-valid file, and 16 were complete.
  - The exception was the simulated Audible denial: the bridge stopped that helper after `license_request_sent`.
  - In the successful sessions the bridge waited for the helper to exit normally, so `result_sent` and `session_end` were recorded.

  See the [design notes](design.md) for the earlier 19-test version.

# Code signing policy

Windows release binaries of StremioRPC are meant to be signed with free code signing provided by [SignPath.io](https://about.signpath.io), with a certificate from the [SignPath Foundation](https://signpath.org) (application pending). Until then, releases are unsigned and Windows SmartScreen may warn you; every release still carries `SHA256SUMS.txt` and a GitHub build provenance attestation.

## What gets signed

Only `StremioRPC.exe`, built by the [Release workflow](.github/workflows/release.yml) on GitHub-hosted runners, from the tagged source in this repository. Nothing built on a personal computer is ever signed.

## Roles

| Role | Member |
|---|---|
| Committers and reviewers | [@VOIDpsps](https://github.com/VOIDpsps) |
| Approver (each signing request is approved manually) | [@VOIDpsps](https://github.com/VOIDpsps) |

## Privacy

StremioRPC does not transfer any information to networked systems unless the user enables or uses a feature that needs it:
- Discord (local IPC only) to show the Rich Presence;
- Cinemeta (`v3-cinemeta.strem.io`) for titles and posters;
- TMDB, only if the user adds an API key;
- the Stremio API with the user's own session, only if the user turns on presence from other devices;
- TheIntroDB, AniSkip and Kitsu (title ID and episode number), only if the user turns on the skip button.

No analytics or telemetry are collected.

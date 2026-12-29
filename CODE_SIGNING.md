# Code signing policy

Releases of StremioRPC are not signed, so Windows SmartScreen may warn you. The [SignPath Foundation](https://signpath.org), which signs open-source projects for free, asks for a better known project; we may apply again later. Every release carries `SHA256SUMS.txt` and a GitHub build provenance attestation.

## What would be signed

Only `StremioRPC.exe`, built by the [Release workflow](.github/workflows/release.yml) on GitHub-hosted runners, from the tagged source in this repository. Nothing built on a personal computer would be signed.

## Roles

| Role | Member |
|---|---|
| Committers and reviewers | [@VOIDpsps](https://github.com/VOIDpsps) |
| Approver (each signing request is approved manually) | [@VOIDpsps](https://github.com/VOIDpsps) |

## Privacy

See the [privacy policy](PRIVACY.md).

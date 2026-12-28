# Security policy

## Supported versions

Only the latest version (the most recent [release](https://github.com/VOIDpsps/stremio-discord-rpc/releases/latest)) receives security fixes.

## Reporting a vulnerability

**Do not open a public issue.** Use GitHub's private reporting:
the **Security → Report a vulnerability** tab of this repository.

If possible, include:
- the StremioRPC version (`--diagnose` shows it) and your Windows version;
- steps to reproduce or a proof of concept;
- the expected impact (what an attacker can do, and under which conditions).

You should get a first reply within 7 days. Once the fix is published, the reporter is credited if they wish.

Reports in English or Portuguese are welcome.

## Scope

The threat model and the existing protections are described in the **Security** section of the [README](README.md#security).
**Out of scope:** the residual risks listed there (the debugging port used by local programs, malware already running in the user's account) and vulnerabilities in Stremio, WebView2 or Discord themselves, which should be reported to those projects.

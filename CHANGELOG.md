# Changelog

All notable changes to this project are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow [SemVer](https://semver.org/).

## [Unreleased]

## [2.6.3] - 2026-12-29

### Changed
- **Skip button:** moved to version 4 of TheIntroDB. The one used until now stops on January 18, 2027, so this update is needed to keep skipping in series.
- **Card:** in the menu and in privacy mode it shows the icon of StremioRPC instead of Stremio's logo. An image set in `config.json` is kept.

## [2.6.2] - 2026-12-28

### Changed
- **Paused:** the card now says "Paused at 44:20 of 2:39:00" and the clock counts the time since the pause, instead of a clock that ran and jumped back every few seconds (Discord cannot stop it). `paused_timer` has two alternatives: `frozen` (still, full bar) and `clock` (the previous behaviour).
- **Other devices no longer keeps StremioRPC in the background:** it works while Stremio is open on the PC and stores nothing. Showing them with Stremio closed is now a separate option (`other_devices_background`, off by default, also in the tray). If you used `other_devices` in 2.6.0 or 2.6.1 with Stremio closed, turn the new option on.

## [2.6.1] - 2026-12-28

### Changed
- **New badges on the card**, drawn for this project in one style: playing, paused, other device, title page and privacy. The blue emoji used for the paused state is gone. Images customized in `config.json` are kept, and each badge can be replaced (`images.playing`, `images.paused`, `images.device`, `images.menu`, `images.private`).

## [2.6.0] - 2026-12-28

### Added
- **Other devices** (`other_devices`, off by default): shows what you watch on a phone or TV signed in to the same Stremio account, with title, episode and progress, even with Stremio closed on the PC. The session is stored encrypted by Windows (DPAPI) and deleted when the option is turned off. While it is on, StremioRPC starts with Windows and stays active.
- **Skip button** (`skip_button`, off by default): skip intro, recap and credits inside Stremio, with times from TheIntroDB (series) and AniSkip (anime). Gives way to Stremio's own button when it has data.
- **Scoop:** `scoop bucket add stremio-rpc https://github.com/VOIDpsps/stremio-discord-rpc`, then `scoop install stremio-rpc`. The Release workflow updates the bucket on every release.
- **winget** manifests (`VOIDpsps.StremioRPC`) and a job that opens the winget-pkgs pull request on each release once enabled.
- Release workflow ready for free code signing through the SignPath Foundation (`CODE_SIGNING.md`); it turns on when the SignPath settings are added.

### Changed
- When installed by Scoop or winget, settings, log and `status.json` live in `%APPDATA%\StremioRPC`, so updates do not erase them. Portable copies keep them next to the `.exe`.

## [2.5.1] - 2026-12-28

### Fixed
- **Menu clock after watching something:** when going back to the catalog, the card showed the time since Stremio opened, including the whole movie (e.g. "In the menu · 1:01:57" right after a movie). It now counts from when you left the player. Right after opening Stremio, it still counts from the opening.

## [2.5.0] - 2026-12-28

### Added
- **Shortcut mode (`launch`) is the default and takes over Stremio's own shortcuts.** `install.bat` makes Stremio's shortcuts (Desktop, Start menu and taskbar) open Stremio together with StremioRPC, keeping their icon and name. No admin rights are needed and nothing runs in the background.
  - Each original shortcut is copied first; `uninstall.bat` restores them, even if the StremioRPC folder was moved (and running `install.bat` from the new folder points the shortcuts there). A shortcut you deleted stays deleted, and a shortcut pinned after installing goes back to opening Stremio.
  - Installing or uninstalling as administrator does not touch shortcuts and asks you to run the `.bat` normally.
  - Shortcuts that cannot be changed (e.g. all-users shortcuts without admin rights) are not retried on every launch, only when running `install.bat`.
  - If a Stremio update recreates a shortcut, it is taken over again the next time Stremio opens through StremioRPC.
  - Only shortcuts without arguments that point to the Stremio StremioRPC starts are taken over; if there are none, the "Stremio (Discord)" shortcut is created as before.
  - Anyone who already has `run_mode` in `config.json` keeps the chosen mode.

## [2.4.0] - 2026-12-28

### Added
- **7 languages:** Portuguese, English, Spanish, French, German, Italian and Japanese on the Discord card, in the tray, in install notices and in the diagnostics.
  - The language follows Windows (`"language": "auto"`) and can be switched from the tray's **Language** submenu, without restarting.
  - TMDB titles follow the chosen language unless `tmdb.language` is set.
  - Card texts (`text.*`) are empty in `config.json` and use the language default; fill in only what you want to customize. Portuguese defaults saved by earlier versions are cleared automatically.
  - The log stays in Portuguese, to make support easier.
- README in English.

## [2.3.0] - 2026-12-28

First version published on GitHub, after a full review and a pre-release audit.

### Publishing
- Code on GitHub with CI: `gofmt`, `go vet` (Linux and Windows), tests with the race detector (including Chrome and Node) and `govulncheck`.
- Release `.exe` files are built by GitHub Actions with the latest stable Go, with `SHA256SUMS.txt` and a verifiable build attestation (`gh attestation verify`).
- `SECURITY.md` with private vulnerability reporting, and issue templates.
- Own Discord application ("Stremio", ID `1587195248851943476`). The default used to be the original project's application: if it were deleted, the presence would stop working. An old ID in `config.json` is migrated automatically; a custom ID is kept.

### Fixed in the pre-release audit
- **Menu clock:** now comes from when Windows started the Stremio process. It used to come from the page, which could reload and reset the clock.
- **Privacy mode while paused:** the clock keeps showing the time in Stremio. Discord used to start counting from the pause.
- **"Stremio (Discord)" shortcut:** the RPC always closes with Stremio, even with `run_mode` set to `auto`. Editing `config.json` while running no longer switches the mode mid-run.
- **Log:** error messages from the page go through the same cleanup as other texts (no forged line breaks).
- **`update.bat`:** the retry limit is now respected.

### Full review

Fixes for problems seen in real use and found by an automated review (code, silent failures, tests and documentation):

- **A restarted Discord no longer loses the presence:** if Discord restarted while the same video was playing, the card disappeared until something changed. The app now notices the closed pipe, reconnects and resends.
- **Reconnections explained in the log:** Discord disconnections are logged with the reason (before, only in debug mode). Discord replies are matched by request ID, so out-of-order messages no longer confuse the conversation.
- **Discord's official limit (5 updates every 20 s):** anything beyond it is sent as soon as the window frees up, without freezing the app or losing the final state.
- **Progress bar with total duration even when Stremio does not report it:** uses the longest duration seen for that video; if there is none, uses the listed runtime ("121 min") as an estimate.
- **Pause:** the clock is re-anchored at the exact moment of the pause (it could be a few seconds ahead).
- **Seeking detected right away on the real Stremio too:** it used to work only in a fallback detection mode.
- **A single error no longer ends the session:** a page reload or a delay used to make the card flicker and the clock restart. The app now gives up only after 3 failures in a row.
- **Background metadata:** Cinemeta/TMDB lookups no longer freeze the app, the tray and "Quit" (they could hang for up to ~20 s).
- **Shortcut mode:**
  - Reopening Stremio right after closing it no longer leaves it without a presence.
  - `install.bat` in `launch` mode now **removes the debugging port** left by an earlier install in `auto` mode.
- **Failures that used to be silent are now reported:**
  - Folder without write permission: the log goes to `%LOCALAPPDATA%\StremioRPC`.
  - Failure to save a tray option: the option is reverted and you are told (privacy mode could "turn itself off").
  - Also reported now: invalid `config.json`, rejected TMDB key, hook error in the page, incomplete uninstall and "Open log" with no associated program.
- **Tray:** retries if Windows is not ready yet right after sign-in, and no longer leaks icons on every session.
- **Privacy mode:** the pause icon no longer shows a literal `{position}`.
- **68.7% of the code covered by tests** (up from 63%). New tests cover Discord reconnection, out-of-order messages, the send limit, the fallback duration, async metadata, reloading settings, reverting tray options, error tolerance and the JavaScript hook (Node).

## [2.2.0]

- **Active only together with Stremio** (`run_mode`):
  - `auto` (default): waits with no icon, no connections and no network, only checking the process list every 3 s.
    When Stremio opens, the icon, events and Discord turn on. When it closes, everything shuts down and memory is released.
  - `launch`: **no background process**. The "Stremio (Discord)" shortcut opens Stremio and the RPC together,
    and the RPC exits when Stremio closes. No admin rights needed either.
  - `always`: old behaviour (always on).
- **Pause shows the playback position:** Discord always shows a running clock, even without timestamps.
  It used to count the time since the pause. It now shows the playback position (e.g. 24:55), re-adjusted every ~10 s.
  The pause icon shows "Paused at 24:55 of 47:00".

## [2.1.1]

Security audit with automated attack tests (see the Security section of the README): only connects to DevTools on `127.0.0.1`, ignores pages outside `trusted_hosts`, cleans addon titles and links, caps response sizes, masks the TMDB key, opens the Discord pipe with `SECURITY_IDENTIFICATION`, never runs as administrator and loads Windows DLLs from their System32 path.

## [2.1.0]

- **Real time:** pausing, resuming, seeking, switching episodes and going back to the menu show up on Discord in about 1 to 3 s.
  The app used to ask Stremio every 5 s. Now a script inside the page tells the app only when something changes,
  and it keeps working after a page reload or a Stremio update.
- **Tray icon:** shows the status. From its menu you can pause for 1 h, turn on privacy mode,
  choose whether to show while in the menu, open and reload the settings, open the log, run diagnostics and quit.
- **Diagnostics** (`--diagnose` or from the tray): checks each step: registry, port, Stremio page,
  API, real-time events, player reading, Discord, running instance and last activity sent.
- **Privacy:** privacy mode ("Watching something on Stremio"), a blocklist (by ID or part of the title)
  and hidden types (movies, series...).
- **Time:** elapsed + total (bar), elapsed only, remaining only or nothing.
- **Visuals:**
  - "Ep. 5 of 12" (Discord party field).
  - Clickable title, episode and poster.
  - Kitsu/MAL/AniList anime with a "View on Kitsu" button and "Ep. 5 · Name".
  - Poster or episode thumbnail as the large image.
  - Custom name at the top ("Watching Breaking Bad").
- **Translated titles** via TMDB (optional, needs a free key).
- **Automatic clearing:** disappears after N minutes paused or idle in the menu (optional).
- **More robust:**
  - If Discord rejects a new field, the app resends without it instead of disappearing.
  - Respects Discord's official limit (5 updates every 20 s) without freezing the app.
  - Writes `status.json` atomically.
- **No admin, if you prefer:** `--launch` opens Stremio with the port enabled through an environment variable, without touching the registry.
- Own `.exe` icon and high-DPI support.

## [2.0.0]

Complete Go rewrite of StremioDiscordRichPresence 0.0.8 (C++/DLL), now for Stremio 5.

[Unreleased]: https://github.com/VOIDpsps/stremio-discord-rpc/compare/v2.6.3...HEAD
[2.6.3]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.6.3
[2.6.2]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.6.2
[2.6.1]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.6.1
[2.6.0]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.6.0
[2.5.1]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.5.1
[2.5.0]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.5.0
[2.4.0]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.4.0
[2.3.0]: https://github.com/VOIDpsps/stremio-discord-rpc/releases/tag/v2.3.0

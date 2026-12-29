# StremioRPC: Discord Rich Presence for Stremio 5

[![CI](https://github.com/VOIDpsps/stremio-discord-rpc/actions/workflows/ci.yml/badge.svg)](https://github.com/VOIDpsps/stremio-discord-rpc/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/VOIDpsps/stremio-discord-rpc)](https://github.com/VOIDpsps/stremio-discord-rpc/releases/latest)
[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue)](LICENSE)

Shows on Discord what you are watching in **Stremio 5** (Windows, `stremio-shell-ng`):
title, season, episode and episode name, "Ep. 3 of 13", poster, progress bar, paused state
and clickable links, updated **in real time**.

![Discord card: watching, paused and in the menu](docs/discord-presence.png)

<sub>Watching (progress bar), paused and browsing the menu (time in the menu: since Stremio opened, or since you left the player). Shown here in Portuguese; the card follows your language.</sub>

**Optional extras:** show what you watch on your [phone or TV](#other-devices), and a [skip intro button](#skip-button) inside Stremio.

A complete rewrite of *StremioDiscordRichPresence* 0.0.8 (Loukious, GPL-3.0).

**Languages:** English, Português, Español, Français, Deutsch, Italiano and 日本語, on the Discord card, in the tray, in notices and in the diagnostics. It follows the Windows display language and can be changed from the tray. · [Leia em português](README.pt-BR.md)

> **Notice:** independent project, not affiliated with Stremio or Discord. Names and trademarks belong to their owners.

**[⬇ Download the latest version](https://github.com/VOIDpsps/stremio-discord-rpc/releases/latest)** · [Changelog](CHANGELOG.md)

## How it works

```
Stremio 5 (WebView2) ──DevTools (127.0.0.1:9339)──▶ StremioRPC.exe ──pipe discord-ipc-0──▶ Discord
   └─ hook.js in the page: watches the player once a second │
      and calls __stremioRPC() only when something changes   └─ Cinemeta / TMDB (only for missing data)
```

## Installing and updating

**With Scoop:**
```
scoop bucket add stremio-rpc https://github.com/VOIDpsps/stremio-discord-rpc
scoop install stremio-rpc
StremioRPC --install
```
Updates come with `scoop update stremio-rpc`. Settings live in `%APPDATA%\StremioRPC`. Run `StremioRPC --uninstall` before `scoop uninstall stremio-rpc` to restore Stremio's shortcuts.

**With winget** (once the package is accepted): `winget install VOIDpsps.StremioRPC`, then `StremioRPC --install`.

**By hand:** Download the `.zip` from the [latest release](https://github.com/VOIDpsps/stremio-discord-rpc/releases/latest), extract it to a permanent folder (e.g. `C:\StremioRPC`) and pick one of the modes below. Check the file against the release's `SHA256SUMS.txt` or with `gh attestation verify StremioRPC.exe --repo VOIDpsps/stremio-discord-rpc`.

- **First time:** close Stremio and run `install.bat`. That's it: open Stremio as always.
  The installer makes **Stremio's own shortcuts** (Desktop, Start menu and the taskbar pin) open Stremio together with StremioRPC. Icon and name stay the same, no admin rights are needed and nothing keeps running in the background: StremioRPC closes with Stremio.
  A copy of each original shortcut is kept in `%LOCALAPPDATA%\StremioRPC\shortcuts`, and `uninstall.bat` puts the shortcuts back as they were. If no Stremio shortcut is found, a **Stremio (Discord)** shortcut is created instead.
  If a Stremio update recreates an original shortcut, StremioRPC takes it over again the next time it opens. If the card stops showing, run `install.bat` again.
  What does not go through a shortcut is not covered: `stremio://` links and Stremio starting by itself with Windows. For those, use `auto` mode.
- **`auto` mode:** set `"run_mode": "auto"` in `config.json` and run `install.bat` (asks for administrator rights once). StremioRPC starts with Windows, waits lightly and turns on whenever Stremio opens, by any route.
- **Updating from an earlier version:** extract the new `.zip` to a temporary folder, rename its `StremioRPC.exe` to `StremioRPC.new.exe`, copy it to your current folder and run `update.bat`.
  It stops the old version, swaps the file and starts the new one. `config.json` is kept, and new options are added automatically.
- **Uninstall:** `uninstall.bat` (also restores Stremio's original shortcuts).

On Discord, *Settings → Activity Privacy → Share your detected activities with others* must be on.

## Command line

```
StremioRPC.exe              runs in the background, with a tray icon
StremioRPC.exe --install    sets up the registry + autostart (asks for admin)
StremioRPC.exe --uninstall  undoes everything
StremioRPC.exe --launch     opens Stremio with the port enabled (no registry) + StremioRPC
StremioRPC.exe --shortcut   creates the "Stremio (Discord)" shortcut (Desktop and Start menu)
StremioRPC.exe --diagnose   checks everything and shows the result
StremioRPC.exe --stop       stops the running instance
StremioRPC.exe --console    runs with a detailed log in the console
```

Files next to the `.exe`:
- `config.json`: settings.
- `stremio-rpc.log`: log, recreated when it passes 1 MB. Log messages are in Portuguese.
- `status.json`: what is being shown right now.

## Settings (`config.json`)

Edit it and use **Reload settings** in the tray. No restart is needed, with three exceptions:
- `tray_icon`: applies the next time Stremio opens.
- `run_mode`: run `install.bat` again.
- `realtime`: applies on the next reconnection.

| Key | Default | Description |
|---|---|---|
| `language` | `auto` | Language of the card and the interface: `auto` (the Windows language), `pt-BR`, `en`, `es`, `fr`, `de`, `it` or `ja`. Can also be changed under **Language** in the tray |
| `client_id` | `1587195248851943476` | Discord Application ID (the app name shows as "Watching **Stremio**"). The ID used before 2.3.0, from the original project, is replaced automatically |
| `cdp_port` | `9339` | DevTools port. If you change it, run `install.bat` again |
| `run_mode` | `launch` | `launch` (Stremio's shortcuts open StremioRPC too; nothing in the background), `auto` (starts with Windows and waits for Stremio) or `always`. After changing it, run `uninstall.bat` and then `install.bat` |
| `paused_timer` | `text` | While paused (Discord cannot stop its clock or freeze the bar halfway): `text` (the position is written on the card and the clock counts the time since the pause), `frozen` (also written, with a still, full bar that ends at the position), `clock` (the bar stays near the position, jumping back every 8–10 s) or `none` |
| `realtime` | `true` | Real-time events (hook in the page) |
| `poll_interval` | `5` | Safety read, in seconds (1–60) |
| `tray_icon` | `true` | Tray icon |
| `show_in_menu` | `true` | Shows "Browsing the catalog" / "Viewing details" |
| `other_devices` | `false` | Also shows what you watch on other devices (see [Other devices](#other-devices)). Also in the tray |
| `other_devices_background` | `false` | With `other_devices`: also while Stremio is closed on the PC. StremioRPC then starts with Windows and stays in the background |
| `skip_button` | `false` | Skip intro / recap / credits button inside Stremio (see [Skip button](#skip-button)). Also in the tray |
| `show_when_paused` | `true` | `false` hides the card while paused |
| `clear_paused_after_min` | `0` | Hides it after N minutes paused (0 = never) |
| `clear_menu_after_min` | `0` | Hides it after N minutes in the menu (0 = never) |
| `time_display` | `elapsed_total` | `elapsed_total`, `elapsed`, `remaining` or `none` |
| `show_episode_progress` | `true` | "(3 of 13)" next to the episode |
| `large_image` | `poster` | `poster` or `episode` (episode thumbnail) |
| `show_episode_thumbnail` | `false` | Episode thumbnail as the small icon |
| `activity_name` | `""` | Replaces "Stremio" at the top. E.g. `"{name}"` → "Watching Breaking Bad". If Discord rejects it, the app retries without the custom name and, if still rejected, without party and links |
| `show_buttons` | `true` | IMDb/anime + Stremio buttons (only **other people** see buttons) |
| `link_target` | `web` | `web` (web.stremio.com) or `app` (`stremio://`) |
| `status_display` | `details` | Member list line: `name`, `details` (title) or `state` (episode) |
| `privacy.enabled` | `false` | Privacy mode (also in the tray) |
| `privacy.blacklist` | `[]` | IDs (`tt0903747`, `kitsu:7442`) or parts of titles |
| `privacy.blacklist_mode` | `privacy` | `privacy` (generic text) or `hide` (disappears) |
| `privacy.hide_types` | `[]` | E.g. `["movie"]` to never show movie names |
| `tmdb.api_key` | `""` | TMDB v3 key or v4 token, for translated titles |
| `tmdb.language` | `""` | Language of TMDB titles (e.g. `en-US`, `pt-BR`). Empty follows `language` |
| `text.*` | `""` | Templates with `{name}` `{year}` `{season}` `{episode}` `{episode_name}` `{type}` `{title}` `{site}` `{position}` `{duration}`. Empty uses the text of the chosen language; fill in only what you want to customize |
| `images.logo` | URL | Large logo (`https://` URL up to 256 characters, as in every image) |
| `images.playing` / `paused` / `device` / `menu` / `private` | project icons | Small badge while playing, paused, on another device, on a title page and in privacy mode |
| `trusted_hosts` | `stremio.com`, `strem.io`, `127.0.0.1:11470`, `localhost:11470` | Origins whose pages may be read. Only change it if the diagnostics say the Stremio page is "untrusted" |
| `strict_discord_pipe` | `false` | Only talks to the Discord pipe if it belongs to a known executable (Discord, PTB, Canary, Development, Vesktop, Legcord) |
| `debug` | `false` | Detailed log |

**TMDB key (optional):** create an account at themoviedb.org, go to *Settings → API* and copy the v3 key or the v4 read token.

## Other devices

Turn on **Show other devices (phone, TV)** in the tray to also show what you watch in Stremio on any device signed in to the same account, while Stremio is open on this PC. To show it with Stremio closed too, turn on the option right below it.

- Your Stremio session is read from Stremio itself and kept in memory. Only the second option stores it, in `%LOCALAPPDATA%\StremioRPC\session.bin`, encrypted by Windows for your user; turning it off (or signing out in Stremio on the PC) deletes it.
- The PC must be on, with Discord open. With the second option, StremioRPC starts with Windows and stays in the background, in every `run_mode`; without it, nothing stays behind when Stremio closes.
- It follows the position that Stremio syncs with your account: the card usually appears within half a minute of opening Stremio and playing something, and disappears about 10 seconds after you pause or leave.
- Limits: Stremio syncs every 3 minutes while playing and when the video stops, but not when it resumes. So the card is hidden while paused and can take up to 3 minutes to come back. When the video stops in the first 90 seconds, it is probably loading: the card stays, and goes away within about 3 minutes if playback did not go on. Starting a second title right after another can also take up to 3 minutes to show. The player on this PC always has priority.

## Skip button

Turn on **Skip intro button in Stremio** in the tray. During an opening, recap or credits, a button appears for 15 seconds in the player of Stremio on this PC.

- The times come from [TheIntroDB](https://theintrodb.org) (series) and [AniSkip](https://api.aniskip.com/api-docs) (anime from Kitsu or MyAnimeList catalogs), both filled in by their communities: not every episode is there. These services receive the title ID and the episode number.
- When Stremio has its own skip data for the episode, its button is used instead.
- Needs `realtime` on.

## Troubleshooting

Always start with **Diagnostics** (tray or `--diagnose`): it points to the step that failed.

- **✖ Debugging port:** Stremio was not fully restarted after `install.bat`, or the registry was not written.
- **✖ Stremio API:** stremio-web changed internally. Title and poster still come from Cinemeta, but without the progress bar.
- **✖ Real-time events:** it keeps working through periodic reads, just slower.
- **Last Discord error:** Discord rejected a field. The log says which one.

## Security

Version 2.1.1 went through an audit, reviewed again before 2.3.0, with automated attack tests (`attack_test.go` and the real-Chrome test).

**Threat model:**
- malicious local programs;
- websites opened inside the Stremio tab;
- addons with malicious metadata (titles and links);
- fake servers posing as Stremio or Discord;
- privilege escalation through UAC.

| Risk | Protection |
|---|---|
| A local program takes port 9339 and redirects the connection | Only connects to `ws://127.0.0.1:<port>/devtools/...`; any other address is refused |
| A strange website opened in the Stremio tab | The page origin comes from the **browser** (not from the page, which could fake it). Outside `trusted_hosts`, nothing is read or evaluated: the injected hook detects the origin and stays inert, and events from those pages are dropped |
| Fake events from iframes or websites | Only events from the main frame with a trusted origin are accepted |
| Event flooding | Reads limited to one every 400 ms and Discord updates to 5 every 20 s, without freezing the app |
| Addon with a malicious title | Control characters, line breaks (log forging), bidi/zero-width characters (disguised text) removed; length capped |
| Addon with a malicious link | IDs validated (`tt` + digits, numeric anime IDs); images only `https://`; links always to IMDb/Kitsu/MAL/AniList/Stremio |
| Template injection (`{name}` inside a title) | Single-pass substitution |
| Huge responses (memory) | Limits: page list 1 MB, messages 8 MB, Cinemeta 16 MB, TMDB 1 MB, Discord 1 MB |
| Stremio session (only with `other_devices`) | In memory only; with `other_devices_background`, encrypted with DPAPI for your Windows user, sent only to `api.strem.io` over HTTPS without following redirects, never logged; deleted when the option is turned off, on sign-out, if Stremio refuses it and by `uninstall.bat` |
| Wrong or malicious skip times | Only numbers are used, checked against the length of the video; the button only moves the playback position, and only when you click it |
| TMDB key in the log | Masked (`api_key=***`) in every error |
| A fake Discord pipe posing as Discord (impersonation) | Pipe opened with `SECURITY_IDENTIFICATION`; pipe owner logged; optional strict mode |
| Escalation through UAC | The app **never** runs as administrator. The elevated step only writes the registry and exits; an elevated process writes no file in the folder. If you open the app as admin, it refuses to run |
| A DLL planted next to the `.exe` (e.g. in Downloads) | Every Windows DLL is loaded from its absolute System32 path |

**Risks that remain and that no app can remove:**
- **The debugging port:** while Stremio runs with it, **local programs** (including from another account on the same PC) can control the Stremio page and the signed-in session.
  It only listens on `127.0.0.1` (the network cannot reach it), and Chromium blocks connections from websites in the browser (Origin and Host checks).
  On a shared PC, prefer `--launch` over leaving the registry installed, and run `uninstall.bat` when you do not want the RPC.
- **Another program posing as Discord:** by default, any program in your account that creates the `discord-ipc-0` pipe before Discord receives what you are watching (the pipe owner is logged). With `"strict_discord_pipe": true` the app only talks to known executables (Discord, PTB, Canary, Development, Vesktop and Legcord); other clients, such as arRPC, stop working.
- **Malware already running in your account:** can read Stremio's files anyway, with or without this app. That includes the session stored by `other_devices_background`, which Windows decrypts for any program of your user.
- **Unsigned executable:** Windows SmartScreen may warn you. Check the hash in the release's `SHA256SUMS.txt`, verify the build attestation (the `.exe` is built by GitHub Actions from this code) or build it yourself.

## Building

Requires Go 1.24.7+ (releases use the latest stable version) and no external dependencies.

```
git clone https://github.com/VOIDpsps/stremio-discord-rpc
cd stremio-discord-rpc
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o StremioRPC.exe .
go test -race ./...   # includes end-to-end tests with headless Chrome, a simulated Discord and the hook in Node (Linux/macOS)
```

The icon and manifest are embedded through `rsrc_windows_amd64.syso`, generated from `assets/icon.ico` and `assets/app.manifest` with `python3 assets/ico2syso.py assets/icon.ico rsrc_windows_amd64.syso assets/app.manifest`.
The `install.bat`, `uninstall.bat` and `update.bat` scripts live in `scripts/` and ship in the release `.zip`.

**Translations** live in `i18n.go`: the card templates (`cardTexts`) and the interface messages (`messages`). The tests check that every language has every message, the same placeholders and buttons within Discord's 32-character limit. Corrections from native speakers are welcome.

**Publishing a version:** update `CHANGELOG.md` and `version` in `main.go` and commit to `main`. On GitHub, under *Releases → Draft a new release*, create the tag `vX.Y.Z` on `main` and click *Publish release*. GitHub Actions checks that the tag matches the code and the changelog, tests, builds and attaches the `.zip`, the `.exe`, `SHA256SUMS.txt` and the build attestation to the release, with notes taken from the changelog.

## Code signing and privacy

Free code signing provided by [SignPath.io](https://about.signpath.io), certificate by [SignPath Foundation](https://signpath.org) (application pending: current releases are not signed yet). See the [code signing policy](CODE_SIGNING.md) and the [privacy policy](PRIVACY.md).

## Contributing and reporting bugs

- Bugs and ideas: open an [issue](https://github.com/VOIDpsps/stremio-discord-rpc/issues). Attach the `--diagnose` output and the relevant part of `stremio-rpc.log` (check it for anything personal first).
- Vulnerabilities: **do not open a public issue**; see [SECURITY.md](SECURITY.md).

## License

GPL-3.0 (the same as the original project), see [LICENSE](LICENSE). A derivative work of Loukious's *StremioDiscordRichPresence*, rewritten from scratch in Go.

Stremio is a trademark of Smart Code OOD. Discord is a trademark of Discord Inc. This project is not affiliated with, endorsed or sponsored by either.

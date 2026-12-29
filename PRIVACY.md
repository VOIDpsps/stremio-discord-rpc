# Privacy policy

StremioRPC has no servers, accounts, analytics or telemetry. Its author receives no data from it.

What the program sends, and to whom:

| Destination | What | When |
|---|---|---|
| Discord app on the same PC | The card: title, episode, poster address, progress | While Stremio is open; visible to others according to your Discord settings |
| Cinemeta (`v3-cinemeta.strem.io`) | ID of the title | When Stremio itself does not provide the title's details |
| TMDB (`api.themoviedb.org`) | ID of the title and your API key | Only if you add a TMDB key |
| Stremio (`api.strem.io`) | Your own Stremio session key, to read your library | Only if you turn on **other devices** |
| TheIntroDB, AniSkip and Kitsu | ID of the title and episode number | Only if you turn on the **skip button** |

Images on the card (posters and icons) are loaded by Discord from their public addresses. As with any request, these services can see the IP address it comes from; their own privacy policies apply.

What is stored, only on your PC:

- settings (`config.json`), a log and the current status, next to the program or in `%APPDATA%\StremioRPC`;
- copies of the Stremio shortcuts it replaced, in `%LOCALAPPDATA%\StremioRPC`;
- with **other devices, even while Stremio is closed** on, the Stremio session key, encrypted by Windows for your user. It is deleted when you turn the option off, sign out of Stremio or run `uninstall.bat`.

Privacy mode, a blacklist and hidden content types control what appears on the card (see the [README](README.md#settings-configjson)).

Questions: open an [issue](https://github.com/VOIDpsps/stremio-discord-rpc/issues).

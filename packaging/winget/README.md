# Publishing to winget

`VOIDpsps.StremioRPC` installs the release `.zip` as a portable app (`StremioRPC` command).

## First version (one-time, by hand)

The automation can only update a package that already exists in [microsoft/winget-pkgs](https://github.com/microsoft/winget-pkgs), so the first version is a manual pull request:

1. Fork `microsoft/winget-pkgs`.
2. Copy the three files from `packaging/winget/2.5.1/` to `manifests/v/VOIDpsps/StremioRPC/2.5.1/` in your fork.
3. Optional check on Windows: `winget validate --manifest manifests\v\VOIDpsps\StremioRPC\2.5.1` and `winget install --manifest manifests\v\VOIDpsps\StremioRPC\2.5.1`.
4. Open the pull request and follow the bot's checks until a moderator merges it.

## Later versions (automatic)

1. Create a **classic** personal access token with the `public_repo` scope.
2. In this repository: *Settings → Secrets and variables → Actions*:
   - secret `WINGET_TOKEN` = the token;
   - variable `WINGET_ENABLED` = `true`.
3. Each published release then opens the winget-pkgs pull request by itself (job `winget` in the Release workflow).

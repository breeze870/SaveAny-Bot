<div align="center">

# <img src="docs/static/logo.svg" width="45" align="center"> Save Any Bot

**English** | [简体中文](./README_zh.md)

> **Save Any Telegram File to Anywhere 📂. Support restrict saving content and beyond telegram.**

[![Release Date](https://img.shields.io/github/release-date/krau/saveany-bot?label=release)](https://github.com/krau/saveany-bot/releases)
[![tag](https://img.shields.io/github/v/tag/krau/saveany-bot.svg)](https://github.com/krau/saveany-bot/releases)
[![Build Status](https://img.shields.io/github/actions/workflow/status/krau/saveany-bot/build-release.yml)](https://github.com/krau/saveany-bot/actions/workflows/build-release.yml)
[![Stars](https://img.shields.io/github/stars/krau/saveany-bot?style=flat)](https://github.com/krau/saveany-bot/stargazers)
[![Downloads](https://img.shields.io/github/downloads/krau/saveany-bot/total)](https://github.com/krau/saveany-bot/releases)
[![Issues](https://img.shields.io/github/issues/krau/saveany-bot)](https://github.com/krau/saveany-bot/issues)
[![Pull Requests](https://img.shields.io/github/issues-pr/krau/saveany-bot?label=pr)](https://github.com/krau/saveany-bot/pulls)
[![License](https://img.shields.io/github/license/krau/saveany-bot)](./LICENSE)

</div>

## fnOS custom build (`custom`)

This branch is based on [krau/SaveAny-Bot v1.2.0](https://github.com/krau/SaveAny-Bot/releases/tag/v1.2.0) and retains its upstream features. In this fork, `main` mirrors official stable releases; `custom` carries the differences below. The custom build is published to GitHub Container Registry (GHCR); the upstream Docker image shown in Quick Start does not contain these changes.

### Changes from upstream

| Feature | Behavior and scope |
| --- | --- |
| Telegram filename template | Use `{{.fileid}}` to include the Telegram media ID, for example `{{.fileid}}_{{.origname}}`. Missing extensions can be inferred from media type, and existing files using the older naming convention are still recognized. |
| Download deduplication | With **Always skip**, active downloads of the same media ID to the same storage and directory do not queue twice. The optional history switch under **Users → Edit → Filename conflict strategy → Always skip** is off by default. When enabled, a successful receipt can prevent another download even if the file moved. Removing task-list records does not remove receipts. |
| One-time redownload | A manual Bot forward that matches history can be downloaded again just once, without turning off the switch or clearing history. Watched chats skip silently. Failed or cancelled downloads do not create receipts; older downloads without receipts are not backfilled automatically. Persistent history is not supported for Telegram chats used as destination storage. |
| Cancellable file preparation | Preparation for a single Telegram forward or a reply with `/save` can be cancelled and has a 60-second timeout. Neither creates a download task. After admission, download progress takes over the original notice; if Telegram rejects the edit, the Bot sends a replacement and attempts to remove the stale notice. This preparation control does not cover albums, timed merge-forward (when enabled), links or webpage extraction. |
| Web diagnostics | Administrators can open **System → View logs** to see stages, outcomes, reason categories and elapsed time. The last 24 hours and at most 256 entries are kept in memory and cleared on restart. Filenames, URLs, credentials and raw errors are omitted. |
| Expandable batch details | A forwarded media group remains one scheduled task. Desktop and mobile views can expand the summary to see each file's name, size, status and available progress without changing how the batch is processed. |
| Telegram video thumbnails | Single-video rows and batch details show Telegram's native static thumbnail when available without downloading the video. A placeholder appears when the source or supported thumbnail is unavailable or the fetch fails. |
| Replace failed rows on retry | Retry only failed or unfinished files. Once the replacement is queued, a fully failed record is removed; a partially completed original is hidden from the list but its successful file details are kept. If admission fails, the original stays visible. Downloaded files and receipts are untouched. |
| Read-only download records | Open **Download Records** in the web console to page through task records and saved Telegram message references, or browse the separate deduplication receipts. The history shows the stored path and receipt key only; legacy records do not contain a time or source message. |
| Clear completed downloads | A confirmation is required. The action removes completed download records across filters, not queued, active, failed, partial, cancelled, upload or storage-transfer tasks. Files on disk and deduplication receipts remain intact. |

The current custom release is `1.2.0+custom.1`, incorporating upstream broadcast channel filtering in 1.1.3 and configurable Telegram progress edits in 1.2.0 (Settings → Telegram, 1–60 seconds, default 1, no restart) while retaining all previous custom features. Future custom releases use Docker images instead of standalone binary packages. The custom Docker image cannot be replaced with an upstream release through the web updater.

**Upgrade note:** v1.1.0 migrates the database schema to 2 even with timed merge-forward disabled. Back up the stopped previous instance, including its database, configuration and cache. Rolling back to 1.0.0 requires restoring the pre-upgrade database snapshot. Upgrading from custom.1 keeps schema 2 and preserves automatic folders for existing users who already merge forwards.

### Custom Docker deployment and upgrades

Use the pinned image `ghcr.io/breeze870/saveany-bot:1.2.0-custom.1` (Linux amd64/arm64) or the moving `:latest` custom tag. Docker tags use a hyphen instead of the plus in the application version `1.2.0+custom.1`. Authenticate with read:packages if the GHCR package is private.

For existing installations, wait for active downloads, stop cleanly and back up data, downloads, cache, configuration and the Compose file. Replace only the image reference and preserve the existing network, ports, environment and persistent volume mounts. Remove any old binary mount over `/app/saveany-bot`, or it will mask the new image's executable. Never run `docker compose down -v`. After recreating the container, check its version and existing records, receipts and storage. For a rollback to schema 1, restore the pre-upgrade backup.

```yaml
image: ghcr.io/breeze870/saveany-bot:1.2.0-custom.1
```

The Compose file on this branch pins that image. Updating both `.github/custom-image-version` and the Compose image tag on custom triggers CI and the GHCR publication workflow; main continues to mirror the upstream stable release.

### Batch folders and history in 1.1.0+custom.2

Use **Users → Edit** or `/config`. Both preferences are off for new users.

- **Merge forwards → Auto-create batch folder** (`merge_create_dir`) controls implicit folders for merged forwards. With it off, the batch stays together in the selected directory. Explicit paths and `NEW-FOR-ALBUM` rules still take precedence.
- **Always skip → Skip previously downloaded files → Skip across folders in this storage** (`history_across_dirs`) matches active downloads and successful receipts by storage ID, storage name, Telegram media kind and media ID across directories. Existing receipts work without scanning files. Turning it off restores directory-specific checks. A one-time redownload uses the current target folder. Watched chats skip silently.

## Upstream features

- Support documents / videos / photos / stickers… and even [Telegraph](https://telegra.ph/)
- Bypass "restrict saving content" media
- Batch download
- Streaming transfer
- Multi-user support
- Auto organize files based on storage rules
- Watch specified chats and auto-save messages, with filters
- Upload local files from the web console to any configured storage
- Transfer files between different storage backends
- Integrate with yt-dlp to download and save media from 1000+ websites
- Aria2 integration to download files from URLs/magnets and save to storages
- Write JS parser plugins to save files from almost any website
- Storage backends:
  - Alist
  - S3
  - WebDAV
  - Local filesystem
  - Rclone (via command line)
  - Telegram (re-upload to specified chats)

## Upstream quick start

SaveAny-Bot is configured in the web console. Start it with empty data, downloads, and cache directories:

```bash
docker run -d --name saveany-bot \
    -p 28080:28080 \
    -e SAVEANY_LISTEN=0.0.0.0:28080 \
    -v ./data:/app/data \
    -v ./downloads:/app/downloads \
    -v ./cache:/app/cache \
    ghcr.io/krau/saveany-bot:latest
```

The web UI listens on `127.0.0.1:28080` by default. The startup log prints a direct URL with an access token:

```bash
docker logs saveany-bot | grep -E "Web UI available at|Generated web admin password"
```

The logged `127.0.0.1` URL is the host-side address when the port is published. If Docker runs on another machine, replace `127.0.0.1` with that machine's IP.

`latest` tracks the newest stable release. Pin an exact image tag such as `1.1.0` when you need a reproducible deployment.

For a binary deployment, pass the address directly:

```bash
./saveany-bot --listen 0.0.0.0:28080
```

Open the URL to sign in. On the first start, the same log also contains the generated admin password; use it to change the password from the sidebar after signing in. Unless an access token is set under **Settings → Web**, a new token is generated on every start. The Guide page covers the required setup:

1. Connect your Telegram bot.
2. Add a storage destination.
3. Allow your Telegram account.

Then send files or message links to the bot and watch them in the Tasks page.

To run the binary, download a release, extract it, and start it. It creates `data/` and prints the same tokenized URL:

```bash
./saveany-bot
```

Please [**read the docs**](https://sabot.unv.app/en/) for storage backends and usage.

## Sponsors

If this project is helpful to you, consider sponsoring me via:

- [Afdian](https://afdian.com/a/unvapp)
- TRON: `TDyuEkV6qChgFbMRtveLiLcGWrF5hEYLap`
- EVM: `0xAB77832Ed3E17A5967A8bA3618A7c9bD022f548c`

## Thanks To

- [gotd](https://github.com/gotd/td)
- [TG-FileStreamBot](https://github.com/EverythingSuckz/TG-FileStreamBot)
- [gotgproto](https://github.com/celestix/gotgproto)
- [tdl](https://github.com/iyear/tdl)
- All the dependencies, contributors, sponsors and users.

## Contact

- [![Group](https://img.shields.io/badge/ProjectSaveAny-Group-blue)](https://t.me/ProjectSaveAny)
- [![Discussion](https://img.shields.io/badge/Github-Discussion-white)](https://github.com/krau/saveany-bot/discussions)
- [![PersonalChannel](https://img.shields.io/badge/Krau-PersonalChannel-cyan)](https://t.me/acherkrau)

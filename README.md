<div align="center">

# YesPlayMusic Enhanced

**A community-enhanced desktop music player built on [YesPlayMusic](https://github.com/qier222/YesPlayMusic)**

macOS, Windows & Linux · Cross-source best audio quality · Multi-platform comments & bios · Chorus waveform timeline · Daily upstream sync

[![Release](https://img.shields.io/github/v/release/AleHeinesen/YesPlayMusic-Enhanced?style=flat-square&color=D6B0FA)](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest)
[![Sync](https://img.shields.io/github/actions/workflow/status/AleHeinesen/YesPlayMusic-Enhanced/upstream-sync.yml?branch=main&style=flat-square&label=Upstream%20Sync)](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/actions/workflows/upstream-sync.yml)
[![License](https://img.shields.io/badge/license-GPL--3.0-8FE3C0?style=flat-square)](./LICENSE)

English | [简体中文](README.zh-CN.md)

[Enhancements](#whats-enhanced-over-upstream) · [Download](#download--install) · [Companion Plugins](#companion-enhanced-plugins-recommended) · [Auto-Updates](#auto-updates--upstream-sync) · [Build from Source](#building-from-source) · [Feedback & Credits](#feedback--credits)

</div>

> **About this edition**: **YesPlayMusic Enhanced** is an independent community fork of [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic) (Go / [MyGo](https://github.com/egoist/mygo) 3.2+, GPL-3.0). It keeps the clean interface and full config/library directory compatibility with upstream while adding deep multi-source playback, audio quality, discovery, and UX enhancements.

---

## What's Enhanced Over Upstream

### 1. Cross-Source Audio Quality & Smooth High-Bitrate Streaming
- **In-player quality switcher**: One-click quality button & popover on both the player bar and Now Playing page listing original quality tiers, codecs, bitrates, and file sizes across all enabled sources.
- **Automatic cross-source best quality**: Ranks original tiers up to Hi-Res across enabled plugins (filtering out platform-processed / AI-upscaled effects), preferring exact matches over approximate matches and breaking ties by file size and active source.
- **Seamless mid-track switching**: Switches quality without losing playback position, rolling back safely on failure.
- **Smoother lossless/Hi-Res streaming**: Multi-range streaming cache proxy and tuned `libmpv` buffering eliminate stutter on large FLAC / Hi-Res streams.

### 2. Multi-Source Search & Unavailable Track Fallback
- **Aggregated track search**: Combines results from all enabled online plugins with clear source badges, including greyed-out / uncopyrighted entries so you can still inspect or add them to playlists.
- **Automatic cross-source fallback for unavailable tracks**: Greyed-out tracks remain clickable and automatically play from another enabled source when available.
- **Cross-source playlist adds**: Right-click "Add to playlist" groups playlists cleanly under source headers and supports adding tracks across compatible sources with preserved cover art and playback delegation.
- **Upgraded cross-source track matching**: Cleans artist-prefixed titles, uses token-set matching, kana-to-romaji normalization, NFKC normalization, version qualifier guards (Live / Inst / Remix), Top-3 fallback, and subtle low-confidence indicators.

### 3. Multi-Platform Comments, Bios & Rich Metadata
- **Multi-platform song & album comments**: Switch seamlessly across all enabled comment sources (all platform tabs stay visible with clear empty states); supports Recommended / Hot / Latest sorting, top comments, and floor replies.
- **Cross-platform album & artist bios**: View and switch descriptions across sources on album and artist pages.
- **Selectable metadata & song stats**: Copy track titles, artists, and album names directly; click album links from Now Playing; view song likes and comment counts.
- **Enhanced artist page**: Expandable album grid plus a dedicated "All Songs" paginated view with Hot / Latest sorting.

### 4. Now Playing & UI Polish
- **Adaptive chorus waveform timeline & hover lyric preview**: Displays a flush-bottom chorus micro-waveform framed by start/end anchor dots with dual-end magnetic snapping; hovering previews the lyric line at that timestamp (switching to the scrubbed time while pressed/dragging) with symmetric inverse-contrast forward/backward hover zones and an adaptive highlight drag handle.
- **Immersive full-screen mode**: Click the full-screen button to the right of the Queue tab in Now Playing to switch to Lyrics, enter OS full screen, and immediately hide all chrome so only the cover and song/lyrics remain; both top and bottom bars reveal smoothly only when touching the top or bottom screen edges, and `ESC` exits full screen first without closing Now Playing.
- **Cover layout switcher & lightbox save**: Toggle between **Classic Tilt** and **Full Cover** in Now Playing; long-press any cover to open a full-resolution lightbox and save the original image.
- **Unified play-mode popover**: Combines Shuffle and Repeat into a single popover menu (Repeat All / Repeat One / Shuffle).
- **Full numbered playback queue**: Displays the entire queue including already-played tracks with index numbers; clicking Previous jumps directly to the previous track.
- **Per-section sidebar memory & auto-locate**: Remembers the last route per sidebar tab (without polluting tabs with standalone artist/album pages), auto-scrolls playing lists to the active track, and provides a floating locate button.
- **Universal in-list song search, sorting, scrollbar & full playlist editing**: Search inside playlists, folders, Library Songs, Album Tracks, Artist All Songs, Profile Top Songs, and the Now Playing Queue by title, artist, album, full Pinyin, or Pinyin initials with live match counts; sort playlists by Default, Title, Artist, Album, or Added Time; scroll smoothly with a web-style vertical scrollbar (draggable thumb + clickable/holdable up/down arrows); create empty playlists and edit playlist name, description, tags, and cloud cover image across supported platforms.
- **4-channel song sharing**: Share any track via copy link, copy share text, scannable QR code dialog, or high-resolution PNG share card export.
- **HD artwork & progressive cross-source cover backfill**: Auto-upgrades CDN cover resolution, backfills coverless playlists (e.g. Liked Songs) and cross-source tracks with synchronous disk-cache hydration, playlist prefetching, and 250ms progressive high-res upgrades.

### 5. Lightweight Backups, Unified Data Directory, Privacy & Built-In Updates
- **Lightweight playlist backup**: Saves minimal UTF-8 `Title - Artist - Album` records on every playlist change (including full track snapshots before deletion) plus configurable periodic full backups under a shared total byte-size cap with automatic oldest-file pruning.
- **Unified, transparent data directory & strict plugin containment**: Stores settings, plugins, plugin data, backups, caches, and logs under a single visible directory (inspectable and migratable with write-permission verification on both macOS and Windows; Windows installs default to a user-writable folder with clean uninstall; plugin subprocesses are strictly contained inside their own plugin-data directory).
- **Playback reporting toggle**: Paired with companion plugins to disable play-history reporting when you don't want third-party listening to affect platform recommendation feeds.
- **Zero-dependency in-app updater & smart proxy routing**: Checks and installs macOS / Windows / Linux Releases in-app with live download progress & speed (for both app updates and plugin installs/updates), prefers the active system proxy for GitHub downloads (keeping domestic music APIs direct-first) with automatic fallback, falls back to `github.com` 302 redirects on API rate limits, and writes structured diagnostic logs to `logs/app.log`.

---

## Download & Install

Grab the package for your platform from [Releases](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest):

| Platform | File | Notes |
| :--- | :--- | :--- |
| **macOS 13+ (Apple Silicon)** | `YesPlayMusic-<version>-macos.dmg` | M-series Macs; see the unsigned app note below |
| **macOS 13+ (Intel)** | `YesPlayMusic-<version>-macos-x64.dmg` | Intel Macs |
| **Windows 10/11 (x64)** | `-windows-x64-setup.exe` or `-portable.zip` | Unsigned build — click "More info → Run anyway" if SmartScreen prompts |
| **Windows 10/11 (ARM64)** | `-windows-arm64-setup.exe` or `-portable.zip` | Windows on ARM |
| **Linux (x64 / ARM64)** | `-linux-x64.tar.gz` / `-linux-arm64.tar.gz` | Requires `libmpv2` and GTK 4.14+ (`libwebkitgtk-6.0-4` optional for web sign-in) |

### macOS "App is damaged / Unverified developer" prompt
Community builds are ad-hoc signed without a paid Apple Developer certificate. After dragging the app to `/Applications`, run once in Terminal:
```zsh
xattr -cr /Applications/YesPlayMusic.app
```

---

## Companion Enhanced Plugins (Recommended)

YesPlayMusic ships with **no built-in online music services**. To unlock the full enhanced feature set (per-track quality tiers, chorus timestamps, floor replies, album comments, cross-platform bios, cross-source playlist adds, playback reporting toggle, and HD artwork), install these matching enhanced plugins via **Settings → Plugins → Install Plugin**:

| Plugin | Install URL (paste directly) | Upstream & Enhancements |
| :--- | :--- | :--- |
| **Kugou Music Lite (Enhanced)** | `github.com/AleHeinesen/ypm-plugin-kugoulite-enhanced` | Based on `lanyi233/ypm-plugin-kugoulite`; original 4 quality tiers, `appid=1005` availability recheck, chorus timestamps, floor & album comments, bios, HD covers & coverless playlist backfill, playlist metadata & cloud cover upload, cross-source placeholder adds, report toggle (host handles universal cross-source fallback across all enabled plugins) |
| **NetEase Cloud Music (Enhanced)** | `github.com/AleHeinesen/ypm-plugin-netease-enhanced` | Based on `lymzzyh/ypm-plugin-netease`; original 4 quality tiers, chorus timestamps, v2 comments & floor replies, album comments, track stats, bios, artist all-songs sorting, playlist metadata & NOS cloud cover upload, cross-source adds, report toggle |
| **LingaiyueLX Multi-Source (Enhanced)** | `github.com/AleHeinesen/ypm-plugin-lingaiyuelx-enhanced` | Based on `Linmord/ypm-plugin-lingaiyuelx`; dual QQ + NetEase + LX fallback, full 4-tier quality reporting & Hi-Res preservation, chorus timestamps, playlist editing & NetEase cover upload, strict plugin-data directory containment, cross-source adds, aligned comments/bios/artistSongs & report toggle |

> Official upstream plugins (Emby, Jellyfin, Plex, Subsonic, WebDAV, Last.fm, ListenBrainz, Discord) and other [`yesplaymusic-plugin`](https://github.com/topics/yesplaymusic-plugin) repositories remain fully compatible.

---

## Auto-Updates & Upstream Sync

- **Daily Cloud Sync**: GitHub Actions automatically rebases onto `qier222/YesPlayMusic` every 24 hours, runs verification checks, builds all 6 platform packages, and publishes a new Release when clean (or opens an Issue and aborts on conflict).
- **In-App Updates**: Open **Settings → About** to check for and install new Releases directly — zero `git` or `go` dependencies needed.

---

## Building from Source

Requires Go 1.27.3+ and `libmpv` at runtime (`brew install mpv` on macOS, `libmpv2` on Linux, `libmpv-2.dll` next to the exe on Windows):

```sh
git clone https://github.com/AleHeinesen/YesPlayMusic-Enhanced.git
cd YesPlayMusic-Enhanced/mygo
go run .
go test -race ./...
```

See [mygo/README.md](mygo/README.md) and [docs/plugins.md](docs/plugins.md) for architecture and plugin API details.

---

## Feedback & Credits

- **Issues & Suggestions**: Please open an [Issue](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/issues/new/choose).
- **License**: [GPL-3.0](LICENSE). Third-party notices are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
- **Credits**: Built on top of [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic), with companion plugins based on [lanyi233/ypm-plugin-kugoulite](https://github.com/lanyi233/ypm-plugin-kugoulite), [lymzzyh/ypm-plugin-netease](https://github.com/lymzzyh/ypm-plugin-netease), and [Linmord/ypm-plugin-lingaiyuelx](https://github.com/Linmord/ypm-plugin-lingaiyuelx).

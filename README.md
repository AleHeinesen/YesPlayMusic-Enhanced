<div align="center">

# YesPlayMusic Enhanced

**A community-enhanced desktop music player built on [YesPlayMusic](https://github.com/qier222/YesPlayMusic)**

macOS, Windows & Linux · Cross-platform best audio quality · Multi-platform comments & images · Immersive full screen & chorus rail · Full official sign-in

[![Release](https://img.shields.io/github/v/release/AleHeinesen/YesPlayMusic-Enhanced?style=flat-square&color=D6B0FA)](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest)
[![License](https://img.shields.io/badge/license-GPL--3.0-8FE3C0?style=flat-square)](./LICENSE)

English | [简体中文](README.zh-CN.md)

[Enhancements](#whats-enhanced-over-upstream) · [Download](#download--install) · [Companion Plugins](#companion-enhanced-plugins-recommended) · [Feedback & Credits](#feedback--credits)

</div>

> **About this edition**: **YesPlayMusic Enhanced** is a community-enhanced edition of [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic) (GPL-3.0). It preserves upstream's clean design and full local data compatibility while focusing on a smoother, richer multi-platform listening experience, staying up to date with upstream improvements.

---

## What's Enhanced Over Upstream

### 1. Audio Quality & Smooth Playback
- **One-click quality switcher**: Switch between original quality tiers (Standard / 320k / Lossless / Hi-Res, filtering out platform AI effects) across all enabled sources directly from the player bar or Now Playing, with clear format, bitrate, and file size details.
- **Cross-platform best quality**: Automatically picks the highest original quality available across your enabled sources, switches mid-track without losing playback position, and streams lossless / Hi-Res audio smoothly.

### 2. Search & Cross-Platform Listening
- **Aggregated search**: Searches all enabled music sources at once with clear source labels, including greyed-out / unavailable tracks so you can still browse or save them.
- **Automatic fallback for unavailable tracks**: Greyed-out tracks remain playable whenever another enabled source has the song.
- **Cross-platform playlist adds**: Right-click "Add to playlist" groups playlists by source and lets you add tracks across compatible playlists while keeping cover artwork and automatic cross-source playback.
- **Smarter cross-source matching**: Distinguishes original versions from Live, Remix, and Instrumental variants to prevent mismatched playback, with a subtle indicator for lower-confidence matches.

### 3. Now Playing & Interface Polish
- **Minimal chorus pill rail & hover lyric preview**: A sleek micro pill rail along the bottom of the timeline marks the chorus section, brightening on hover and snapping cleanly to the chorus start and end with a soft glow; hovering previews the lyric line at that position, while pressing/dragging switches to exact timestamps.
- **Immersive full-screen mode**: Click the full-screen button in Now Playing to switch to Lyrics, enter full screen, and hide top and bottom controls so only cover art and lyrics remain; touching the top or bottom screen edges smoothly reveals the controls, and `ESC` exits full screen first.
- **Cover layout toggle & original image save**: Switch between **Classic Tilt** and **Full Cover**; long-press covers to open a full-resolution lightbox and save the original image.
- **Refined controls & navigation**: Unified play-mode menu (Repeat All / Repeat One / Shuffle); full numbered playback queue including already-played tracks with direct Previous navigation; per-tab sidebar route memory; automatic scroll to the active track with a floating locate button.

### 4. Comments, Metadata & Playlist Management
- **Multi-platform comments with images & stickers**: Switch seamlessly across all enabled sources for both song and album comments, with Recommended/Hot/Latest sorting, featured comments, floor replies, and **comment images/stickers** (click any thumbnail for full-size preview and save).
- **Smart likes & comments display**: Shows track likes and comment counts cleanly in the Now Playing header—preferring the current platform whenever it has audio, falling back to the most active platform when it doesn't, and hiding counts when every platform is 0.
- **Cross-platform bios & artist views**: Browse album and artist descriptions across sources, expand full artist album grids, view paginated Artist All Songs sorted by Hot or Latest, and select/copy track titles, artists, or album names.
- **Universal search, sorting & web-style scrollbar**: Search inside playlists, folders, Library Songs, Album Tracks, Artist All Songs, and Profile Top Songs by title, artist, album, or Pinyin with live match counts; sort playlists by Default, Title, Artist, Album, or Added Time; scroll comfortably with a web-style vertical scrollbar and up/down step arrows.
- **Full playlist editing & 4-channel sharing**: Create empty playlists and edit playlist names, descriptions, tags, and cloud covers; share tracks via copy link, copy share text, scannable QR code, or high-resolution PNG share card; automatically backfill coverless playlists and cross-source tracks with the highest-resolution cover available.

### 5. Full Sign-In, Backups & Hassle-Free Maintenance
- **Official multi-method sign-in**: Sign in directly inside the app dialog using every method supported by your plugins (QR code, SMS verification code, password, wide embedded web login, or Cookie) without juggling settings pages.
- **Lightweight automatic playlist backups**: Saves compact `Title - Artist - Album` text backups on every playlist change (including a full snapshot before deleting a playlist) plus optional periodic full backups, automatically pruning the oldest files to stay within your size limit.
- **Unified data folder**: Keeps settings, plugins, backups, and caches inside a single visible folder that you can inspect or move in Settings on both macOS and Windows, with clean uninstall on Windows.
- **Privacy & one-click in-app updates**: Pair with enhanced plugins to disable play-history reporting; check and install updates right inside **Settings → About** with live download progress, transfer speed, and automatic system proxy support.

---

## Download & Install

Grab the package for your platform from [Releases](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest):

| Platform | File | Notes |
| :--- | :--- | :--- |
| **macOS 13+ (Apple Silicon)** | `YesPlayMusic-<version>-macos.dmg` | M-series Macs; see the note below if prompted on first launch |
| **macOS 13+ (Intel)** | `YesPlayMusic-<version>-macos-x64.dmg` | Intel Macs |
| **Windows 10/11 (x64)** | `-windows-x64-setup.exe` or `-portable.zip` | Click "More info → Run anyway" if SmartScreen prompts |
| **Windows 10/11 (ARM64)** | `-windows-arm64-setup.exe` or `-portable.zip` | Windows on ARM |
| **Linux (x64 / ARM64)** | `-linux-x64.tar.gz` / `-linux-arm64.tar.gz` | Requires `libmpv2` and GTK 4.14+ (`libwebkitgtk-6.0-4` optional for web sign-in) |

### macOS "App is damaged / Unverified developer" prompt
After dragging the app to `/Applications`, run once in Terminal:
```zsh
xattr -cr /Applications/YesPlayMusic.app
```

---

## Companion Enhanced Plugins (Recommended)

YesPlayMusic includes **no built-in online music services**. Open **Settings → Plugins → Install Plugin** and paste any URL below for one-click install and automatic updates:

| Plugin | Install URL (paste directly) | Highlights |
| :--- | :--- | :--- |
| **Kugou Music Lite (Enhanced)** | `github.com/AleHeinesen/ypm-plugin-kugoulite-enhanced` | Based on `lanyi233/ypm-plugin-kugoulite`; full 4-tier original audio quality, Kugou QR / WeChat QR / SMS / password sign-in, chorus markers, song & album comments with images and floor replies, album & artist bios, HD artwork & empty playlist cover backfill, playlist editing & cover upload, cross-platform playlist adds, and playback reporting toggle |
| **NetEase Cloud Music (Enhanced)** | `github.com/AleHeinesen/ypm-plugin-netease-enhanced` | Based on `lymzzyh/ypm-plugin-netease`; full 4-tier original audio quality, QR / SMS / password / web / Cookie sign-in, chorus markers, song & album comments with images and floor replies, likes & comment stats, album & artist bios, artist all-songs sorting, playlist editing & cover upload, cross-platform playlist adds, and playback reporting toggle |
| **LingaiyueLX Multi-Source (Enhanced)** | `github.com/AleHeinesen/ypm-plugin-lingaiyuelx-enhanced` | Based on `Linmord/ypm-plugin-lingaiyuelx`; unified NetEase + QQ Music + LX fallback, in-dialog platform switching with all official sign-in methods, 4-tier original quality with LX Hi-Res preserved, chorus markers, song & album comments with images, bios & artist all-songs, playlist editing & NetEase cover upload, cross-platform playlist adds, and playback reporting toggle |

> Official upstream plugins (Emby, Jellyfin, Plex, Subsonic, WebDAV, Last.fm, ListenBrainz, Discord) and other [`yesplaymusic-plugin`](https://github.com/topics/yesplaymusic-plugin) plugins remain fully compatible.

---

## Feedback & Credits

- **Issues & Suggestions**: Open an [Issue](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/issues/new/choose).
- **Build from Source**: Requires Go 1.27.3+ and `libmpv`; run `go run .` in `mygo/` (see [mygo/README.md](mygo/README.md)).
- **License**: [GPL-3.0](LICENSE). Third-party notices are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
- **Credits**: Built on [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic), with companion plugins based on [lanyi233/ypm-plugin-kugoulite](https://github.com/lanyi233/ypm-plugin-kugoulite), [lymzzyh/ypm-plugin-netease](https://github.com/lymzzyh/ypm-plugin-netease), and [Linmord/ypm-plugin-lingaiyuelx](https://github.com/Linmord/ypm-plugin-lingaiyuelx).

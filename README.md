<div align="center">

# YesPlayMusic Enhanced

**A multi-source desktop music player built on [YesPlayMusic](https://github.com/qier222/YesPlayMusic)**

macOS / Windows / Linux · Cross-platform best audio quality · Automatic fallback for unavailable tracks · Cross-platform comments · Immersive playback

[![Release](https://img.shields.io/github/v/release/AleHeinesen/YesPlayMusic-Enhanced?style=flat-square&color=D6B0FA)](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest)
[![License](https://img.shields.io/badge/license-GPL--3.0-8FE3C0?style=flat-square)](./LICENSE)

English | [简体中文](README.zh-CN.md)

[Highlights](#highlights) · [Download](#download--install) · [Companion Plugins](#companion-enhanced-plugins) · [Feedback & Credits](#feedback--credits)

</div>

> **About**: A community-enhanced edition of [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic) (GPL-3.0) that keeps upstream's clean design and full local data compatibility while solving multi-platform audio quality, fragmented catalog availability, and cross-source playlist management.

---

## Highlights

- **Cross-Platform Best Audio Quality**: Ranks original lossless and Hi-Res tiers across all enabled sources (filtering out platform AI-upscaled effects), automatically playing the highest original quality and supporting seamless mid-track quality switching.
- **Aggregated Search & Automatic Unavailable-Track Fallback**: Searches every enabled source at once; greyed-out or region-locked tracks play seamlessly from another available source, and tracks from different platforms can be collected into the same playlist with version guards (isolating Live / Remix / Instrumental variants to prevent mismatches).
- **Cross-Platform Comments & Bios**: Listen to a lossless stream from any source while switching freely across platforms to read song and album comments (including floor replies and comment images) as well as album and artist bios.
- **Immersive Playback**: Full-screen immersive mode strips away everything except artwork and lyrics, smoothly revealing controls only at the top or bottom screen edges; a minimal bottom pill rail marks the chorus section with hover lyric previews and magnetic chorus start/end snapping.
- **Automatic Playlist Backups**: Keeps lightweight plain-text backups on every playlist change (including a full snapshot before deletion) plus scheduled full backups with automatic size-cap pruning so cross-platform playlists are never lost.
- **Single Portable Data Folder & Privacy Control**: Consolidates settings, plugins, caches, and backups under one visible folder (migratable anytime, with clean zero-leftover uninstall on Windows), plus optional playback-history opt-out via companion plugins.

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

## Companion Enhanced Plugins

YesPlayMusic includes **no built-in online music services**. Open **Settings → Plugins → Install Plugin** and paste any URL below for one-click install:

| Plugin | Install URL (paste directly) | Highlights |
| :--- | :--- | :--- |
| **Kugou Music Lite (Enhanced)** | `github.com/AleHeinesen/ypm-plugin-kugoulite-enhanced` | Original 4-tier lossless/Hi-Res quality discovery (filtering AI effects & recovering misflagged tracks), cross-platform playlist adds, chorus markers & comments/bios, playback reporting opt-out |
| **NetEase Cloud Music (Enhanced)** | `github.com/AleHeinesen/ypm-plugin-netease-enhanced` | Original 4-tier lossless/Hi-Res quality discovery (filtering AI effects), cross-platform playlist adds, chorus markers & full comments/bios, playback reporting opt-out |
| **LingaiyueLX Multi-Source (Enhanced)** | `github.com/AleHeinesen/ypm-plugin-lingaiyuelx-enhanced` | Unified NetEase + QQ Music + LX Hi-Res fallback, consistent 4-tier original quality discovery, cross-platform playlist adds, dual-platform chorus & comments/bios, playback reporting opt-out |

> Official upstream plugins (Emby, Jellyfin, Plex, Subsonic, WebDAV, Last.fm, ListenBrainz, Discord) and other [`yesplaymusic-plugin`](https://github.com/topics/yesplaymusic-plugin) plugins remain fully compatible.

---

## Feedback & Credits

- **Issues & Suggestions**: Open an [Issue](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/issues/new/choose).
- **Build from Source**: Requires Go 1.27.3+ and `libmpv`; run `go run .` in `mygo/` (see [mygo/README.md](mygo/README.md)).
- **License**: [GPL-3.0](LICENSE). Third-party notices are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
- **Credits**: Built on [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic), with companion plugins based on [lanyi233/ypm-plugin-kugoulite](https://github.com/lanyi233/ypm-plugin-kugoulite), [lymzzyh/ypm-plugin-netease](https://github.com/lymzzyh/ypm-plugin-netease), and [Linmord/ypm-plugin-lingaiyuelx](https://github.com/Linmord/ypm-plugin-lingaiyuelx).

# Audio Quality Switcher & Plugin Quality Protocol Design

Date: 2026-12-24
Status: Ready for approval (builder check completed)

## 1. Intent & Why

Users want to inspect and switch audio quality directly from the playback UI — clicking a quality badge button to view available tiers for the current song and switching immediately, just like official music platform clients (Kugou, NetEase Cloud Music, etc.).

Today, YesPlayMusic hardcodes `quality = "high"` when calling plugin `stream({ id, quality })`, exposes no quality switcher in either the playback UI or settings, and uses a plugin protocol limited to three fixed strings (`standard`, `high`, `lossless`) with no way for plugins to advertise platform-specific tiers (e.g., Hi-Res, DSD, Viper Master/Atmos, Dolby Atmos, NetEase Master/Spatial) or per-song availability and file sizes. As a workaround, plugins like `ypm-plugin-kugoulite` and `ypm-plugin-netease` added their own `settings.quality` dropdowns, which require digging into plugin settings, wipe all plugin caches on change, and only take effect on the next track.

This project makes audio quality a first-class capability across:
1. **YesPlayMusic host app** (`mygo/` + `docs/`): extended plugin protocol, per-source quality preferences, quality-scoped audio cache & prefetch, seamless mid-track quality switching, and playback UI + settings UI.
2. **`ypm-plugin-kugoulite`** (`/Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite`, pushed to `AleHeinesen/ypm-plugin-kugoulite`): updated to declare all Kugou tiers and query per-song availability/sizes.
3. **`ypm-plugin-netease`** (forked from `lymzzyh/ypm-plugin-netease` into `AleHeinesen/ypm-plugin-netease`, cloned to `/Users/heinesenale/VscodeProjects/ypm-plugin-netease`): updated to declare NetEase tiers and query per-song availability/sizes.

## 2. Goals, Non-Goals, and Anti-Goals

### Goals
- Extend the plugin protocol with two-tier quality support:
  - Optional static `qualities` array in `plugin.json` (instant menu rendering, platform-specific tier IDs, short badges, descriptions, and grouping).
  - Optional dynamic `qualities({ id })` op returning per-track availability, file sizes, bitrates, sample rates/bit depths, formats, and unavailable/VIP reasons.
  - Arbitrary plugin-defined `quality` IDs in `stream({ id, quality })`, with `AudioStream.quality` reporting the actual delivered tier ID.
- Maintain 100% backward compatibility: plugins with neither `qualities` in `plugin.json` nor a `qualities` export continue to work seamlessly with the built-in 3 tiers (`standard`, `high`, `lossless`).
- Provide a compact quality switcher button + upward popover menu on both the **Now Playing** control bar and the **bottom floating player bar**, plus a synced selector in **General Settings → Playback** when an online source is active.
- Persist preferred quality **per plugin source** so platform-specific IDs (e.g., `viper_tape` on Kugou vs. `jymaster` on NetEase) never collide.
- Switch quality mid-track **seamlessly**: keep current audio playing while fetching the new stream, swap and resume from the live playback position without restarting from 0:00 or double-scrobbling, and preserve pause state if paused.
- Isolate cached audio files and preloaded streams by quality while keeping `host.cache.invalidate("stream/<id>")` working across all cached qualities of a track.
- Update both `ypm-plugin-kugoulite` and forked `ypm-plugin-netease` to adopt the new protocol end to end.

### Non-Goals
- Multi-quality switching for local files (local tracks are single files on disk; the switcher button hides for local tracks).
- Permanent track downloads / offline library export.
- Per-track sticky quality overrides (selecting a quality updates the preferred quality for that plugin source going forward, matching standard music clients).
- Bypassing platform VIP/copyright restrictions.
- Refactoring unrelated plugin settings or MCP tool APIs.

### Anti-Goals
- Switching quality must **never** restart the track from `0:00` or emit duplicate `nowPlaying` / `scrobble` / `playEnded` events.
- Opening the quality menu must **never** block the UI or show an empty menu while waiting on a network call.
- Switching quality must **never** clear unrelated plugin caches (home, playlists, API cache).
- Switching failure must **never** interrupt already-playing audio.
- UI controls must **never** clip or overflow in longer locales (e.g. German, Russian).

## 3. Constraints
- **Go / MyGo app** (`mygo/`): must pass `go vet ./...`, `go test -race ./...`, cross-compilation for all 6 platform/arch targets (`darwin|linux|windows` × `amd64|arm64`), and `go test ./internal/ui/l10n`.
- **No hardcoded UI strings**: every new host string must be added to `app_zh.arb` (with `@description`), `app_zh_Hant.arb` (Taiwan/Hong Kong wording), all other 12 `.arb` files, and `mygo/internal/ui/l10n/keys.go`.
- **Linear git history & Conventional Commits** in `YesPlayMusic` (no merge commits; English commit messages and code comments).
- **Plugin compatibility**: plugin runtime is QuickJS with existing host APIs (`fetch`, `host.setting`, `host.storage`, `host.crypto`, etc.). Do not break existing `stream` plugins.
- **Version coordination (designer call)**: keep `appVersion` in `mygo/system.go` at its current value (`3.2.0`) rather than doing a release version bump in a feature change, and keep both updated plugins' `minAppVersion` at `3.0.0` / `3.2.0` so they load cleanly in local/dev builds. Document the new `qualities` protocol as available on `main` in `docs/plugins.md` / `docs/plugins.zh-CN.md`.
- **Legacy `settings.quality` migration (designer call)**: if a plugin has no entry in `prefs.StreamQualities[source]` yet, and its saved `plugin-data/<id>/settings.json` contains a non-empty legacy `"quality"` value matching one of the source's declared/standard quality IDs, adopt that value as the initial preference for that source so existing users keep their prior choice.
- **Git branch policy (user rule)**: never modify or push to `main` in any forked repository (`YesPlayMusic`, `ypm-plugin-kugoulite`, `ypm-plugin-netease`); keep `main` strictly clean tracking upstream. Do all work on dedicated feature branches (`feat/audio-quality-switcher`, cut from `main` in `YesPlayMusic` and `ypm-plugin-netease`, and from `feat/netease-fill` in `ypm-plugin-kugoulite` so existing Kugou enhancements are preserved), and push only feature branches to `origin` without creating GitHub Releases/tags unless requested.
- **GitHub token**: located at `/Users/heinesenale/Desktop/github token` for forking `lymzzyh/ypm-plugin-netease` to `AleHeinesen/ypm-plugin-netease` and pushing plugin branches; must never be printed, logged, or committed.

## 4. Approaches Considered

### Approach 1: Static manifest `qualities` + dynamic per-track `qualities({ id })` op (Selected)
- Plugins optionally declare `qualities` in `plugin.json` and optionally export `qualities({ id })`.
- `stream({ id, quality })` accepts any plugin-defined quality ID.
- Host opens the menu immediately from static manifest tiers (or default 3 tiers for legacy plugins) and reactively enriches it with per-track availability, sizes, bitrates, and lock reasons when `qualities({ id })` resolves.
- **Trade-offs**: Slightly more implementation in host (per-track quality cache + merge + loading state) and plugins (calling platform per-track privilege/detail endpoints), in exchange for an authentic official-client experience where users see what each song actually offers before clicking.
- **Why selected**: Chosen by the user for full platform-native quality visibility across Kugou and NetEase while preserving backward compatibility for all other plugins.

### Approach 2: Static manifest `qualities` only (Rejected)
- Plugins only list platform-wide tiers in `plugin.json`; no per-track `qualities({ id })` query.
- **Trade-offs**: Simpler and zero extra network requests, but users cannot see whether a specific track has lossless/Hi-Res/Master/Atmos or how large each file is until after clicking and observing fallback.

### Approach 3: Expose existing plugin `settings[key="quality"]` in the playback UI (Rejected)
- Host reflects the plugin's `settings` entry named `quality` into the player bar.
- **Trade-offs**: Zero plugin edits, but changing plugin settings invalidates all plugin caches (`PluginHost.Dropped`), cannot represent per-song availability or actual fallback tiers, and couples playback UX to generic settings.

## 5. Detailed Design

### 5.1 Plugin Protocol Extension (`docs/plugins.md`, `docs/plugins.zh-CN.md`, `mygo/internal/model`, `mygo/internal/plugin`)

#### Data Model (`QualityOption`)
```go
// QualityOption describes an audio quality tier declared by a plugin or
// returned for a specific track.
type QualityOption struct {
	ID          string // opaque ID passed to stream({ id, quality }); non-empty, no '/'
	Label       string // display name in menu, e.g. "无损 FLAC"
	ShortLabel  string // compact badge on player bar, e.g. "无损", "Hi-Res" (defaults to Label)
	Description string // optional subtitle, e.g. "CD 音质修复"
	Group       string // optional section header in menu, e.g. "音质", "魔法音乐"
	Default     bool   // marks plugin's default preferred quality (manifest only)

	// Per-track dynamic fields (populated by qualities({ id })):
	BitRate     int    // bps, e.g. 960000; 0 if unknown
	Size        int64  // bytes; 0 if unknown
	SampleRate  int    // Hz, e.g. 96000; 0 if unknown
	BitDepth    int    // bits, e.g. 24; 0 if unknown
	Format      string // e.g. "flac", "mp3", "m4a", "mkv"
	Unavailable bool   // true when the track/account does not have this tier (JSON: available === false)
	Reason      string // short badge when unavailable or restricted, e.g. "VIP", "暂无"
}
```

> Note on JSON polarity for `available`: In JS/JSON returned by plugins, omitting `available` (or setting `available: true`) means available (`Unavailable: false`); explicitly setting `available: false` sets `Unavailable: true`. This keeps plugin payloads minimal.

#### Manifest (`plugin.json`)
Optional top-level `qualities` array parsed into `model.SourceInfo.Qualities`:
```json
"qualities": [
  { "id": "standard", "label": "标准 128k", "shortLabel": "标准", "description": "128 kbps", "group": "音质" },
  { "id": "high", "label": "极高 320k", "shortLabel": "320k", "description": "320 kbps", "group": "音质", "default": true }
]
```
Validation in `ParseManifest` / `SourceInfoOf`:
- Skip entries with empty `id` or `id` containing `/` or whitespace/control chars or length > 64, or duplicate `id`s (keep first).
- If `label` is empty, default `label` to `id`.
- If `shortLabel` is empty, default `shortLabel` to `label`.
- Localization: `label`, `shortLabel`, `description`, `group`, and `reason` pass through `source.Translate(lang, text)` when presented in the UI, matching existing manifest settings localization.

#### New Optional Plugin Op: `qualities`
- Add `OpQualities Op = "qualities"` to `mygo/internal/plugin/source.go` and `KnownOps`.
- Signature: `qualities({ id: string }) => QualityOption[] | { qualities: QualityOption[] }`.
- Host method: `(s *Source) Qualities(id string) ([]model.QualityOption, error)`.
- Add `"qualities"` to `plugin.CacheRoots` in `mygo/internal/plugin/cachepaths.go` so plugins can invalidate `qualities` or `qualities/<trackId>` via `host.cache.invalidate`.
- **Merging dynamic + static options**:
  - When `qualities({ id })` succeeds and returns a non-empty list, the dynamic list defines the order and entries shown for that track.
  - For any entry whose `id` matches a manifest `qualities` entry, empty `Label`, `ShortLabel`, `Description`, and `Group` fields inherit from the manifest entry (so plugins can return concise dynamic payloads if desired, or override any field per track).
  - When `qualities({ id })` fails or returns an empty list, the UI falls back to the manifest `qualities` list (or built-in 3 standard tiers if the manifest has none).

#### Extended `stream({ id, quality })`
- `quality` is no longer restricted to `"standard" | "high" | "lossless"`; any valid quality ID from the plugin's tiers is passed through.
- `AudioStream.quality` reports the actual delivered tier ID (e.g., `"lossless"` when `"hires"` fell back to lossless).
- Legacy plugins that neither declare `qualities` nor export `OpQualities` receive one of `"standard"`, `"high"`, or `"lossless"` as before.

### 5.2 Preferences & Settings (`mygo/internal/platform`, `mygo/internal/app/settings`)

- Add to `platform.Prefs`:
  ```go
  // StreamQualities is the user's preferred audio quality ID per plugin source.
  StreamQualities map[string]string `json:"streamQualities,omitempty"`
  ```
- Add to `settings.Settings`:
  - `StreamQuality(source string) string` — returns saved quality ID for `source`, or `""` if never set.
  - `SetStreamQuality(source, quality string)` — clones map, stores `quality` for `source` (deletes if empty), debounced save via `s.change`.
- Add to `settings.Live`:
  - `StreamQuality(source string) string` (subscribes to `l.changes.Get()`).
  - `SetStreamQuality(source, quality string)` (updates `Settings`, bumps `l.changes`).
- **Effective quality resolution** (single helper shared by `Streams`, `Playback`, and UI):
  Given `(sourceID, savedPref, manifestQualities)`:
  1. If `savedPref != ""` and (no manifest qualities and `savedPref` is one of `standard`/`high`/`lossless`, OR manifest qualities is non-empty): return `savedPref`.
  2. If manifest qualities has an entry with `Default == true`: return its `ID`.
  3. If manifest qualities contains `"high"`, or manifest qualities is empty: return `"high"`.
  4. Otherwise return `manifestQualities[0].ID`.

### 5.3 Streams, Audio Cache, and Prefetch (`mygo/internal/app/online`, `mygo/internal/cache`, `mygo/internal/plugin/cachepaths.go`)

- **Audio Cache Key**:
  - Change `Streams.Key(t *model.Track)` from `<source>@<account>/<trackId>` to `<source>@<account>/<quality>/<trackId>`, where `<quality>` is the resolved quality ID for `t.Source` (guaranteed non-empty and free of `/`).
  - `cache.Audio.metaPath(key)` already splits on the first `/` (`<source>@<account>`) for the namespace directory and hashes the full `key` for the file name — no disk format migration needed (`audioVersion` stays 1). Old cached entries without quality naturally expire via LRU/TTL.
  - Update `plugin.CacheAudioMatches(source, path, all, key)` so `"stream/<id>"` matches:
    - Legacy format: `rest == id` (where `rest` is everything after first `/`), AND
    - New format: `afterQuality == id` (where `_, afterQuality, ok := strings.Cut(rest, "/")`).
- **`online.Streams`**:
  - Add `Quality func(source string) string` field on `Streams` (defaults to `"high"` when nil).
  - `fresh(t)` calls `s.Stream(t.Source, t.ID, s.qualityOf(t.Source))`.
  - Add `ResolveFor(t *model.Track, quality string) (*model.AudioStream, error)` (or `KeyFor(t, quality)`) so mid-track quality switching explicitly resolves for the target quality `q` even if the user rapidly clicks another quality, and caches under `<source>@<account>/<q>/<trackId>`.
  - Note on `AudioStream.Quality`: if a plugin returns an empty `AudioStream.Quality`, leave it empty (UI treats requested quality as active or shows format/bitrate).
- **`online.Content` — Per-Track Quality Cache**:
  - Add `PolicyQualities = Policy{Fresh: 10 * time.Minute, MaxAge: time.Hour, Memory: true}` in `mygo/internal/app/online/data.go`.
  - Add `Content.SourceQualities(source string) []model.QualityOption`: returns localized static manifest qualities for `source`, or nil if the source declares none.
  - Add `Content.TrackQualities(t *model.Track, done func([]model.QualityOption, error))`:
    - If source doesn't support `OpQualities`, immediately invokes `done(staticOrDefault, nil)`.
    - Otherwise fetches via `online.Get(c.Data, c.key(t.Source, "qualities/"+url.PathEscape(t.ID)), PolicyQualities, ...)` off the main thread, merges missing fields from localized manifest qualities, translates dynamic labels/reasons, and posts `done(merged, err)` on the main thread.
  - When `AccountChanged` or `host.cache.invalidate("qualities")` fires, `online.Data` namespace/invalidation handles freshness automatically.
- **`online.Prefetch`**:
  - When quality changes for the current source, `shell` re-invokes `Ahead(current, upcoming, playing)`. Because `Streams.Key(t)` includes the new quality, `Prefetch.Follow` automatically cancels any in-flight prefetch for the old quality, forgets old preloaded URLs, and queues prefetches for the new quality.

### 5.4 Playback State & Seamless Mid-Track Switching (`mygo/internal/app/playback`)

- **Stream Metadata Signal**:
  - Define `playback.StreamInfo`:
    ```go
    type StreamInfo struct {
        TrackKey  string // t.Key() this info belongs to
        Requested string // quality ID requested
        Quality   string // actual quality ID returned by plugin (may be empty)
        Type      string // format, e.g. "flac", "mp3"
        BitRate   int    // bps
        Size      int    // bytes
        Switching bool   // true while a quality switch request is in flight
    }
    ```
  - Expose `Playback.Stream() ui.Reader[StreamInfo]`.
  - Store `stream StreamInfo` on `armed` entries too, so gapless transitions (`advanced`) immediately publish the next track's `StreamInfo` with zero flicker.
  - When a local track plays or queue empties, reset `StreamInfo` to zero value.
  - When an online track loads via `Ready`, `Resolve`, or `Reopen`, set `StreamInfo` from the resolved `*model.AudioStream` (plus `Requested` from `Streams.QualityFor(t.Source)` if available, or passed alongside).
  - Extend `playback.Streams` interface cleanly:
    - Keep `Resolve(t)`, `Reopen(t)`, `Ready(t)` as-is for existing tests, and add an optional sub-interface (or direct method on a helper / optional interface `QualityStreams` with `ResolveQuality(t *model.Track, quality string) (*model.AudioStream, error)` and `Quality(source string) string`) so existing mock `Streams` in tests don't break!
- **Seamless Mid-Track Switch (`Playback.SwitchQuality(source, quality string, commit func(), onResult func(StreamInfo, error))`)** (engine-failure & seek behavior settled as designer call):
  - **Engine open notification**: add `player.EventOpened` emitted from `Player.opened(m)` in `mygo/internal/player/events.go` (alongside `EventDuration`) so `Playback` knows when a switched file has actually opened and decoded cleanly in libmpv — including when switching while paused.
  - **Seek tolerance**: do **not** set `player.File.Resume = true` (which enforces a strict `±250 ms` check designed for stream-interruption recovery) on quality switches, because switching across containers/codecs (MP3 ↔ FLAC ↔ Dolby MKV ↔ Magic Music) legitimately lands on the nearest keyframe/audio frame. Use normal `engine.Load(f, resumeAt, paused)` (`Resume: false`).
  - **Case A** (queue empty, current track is local, `current.Source != source`, or `!p.loaded`):
    - Call `commit()` immediately (saves preference and refreshes prefetch). Clear any stale `StreamInfo` if `!p.loaded` for `source`. Call `onResult(StreamInfo{}, nil)`.
  - **Case B** (current track is online, `current.Source == source`, and `p.loaded`):
    - Bump `p.switchGen++` (cancelling/ignoring any earlier in-flight switch).
    - Snapshot the currently working stream (`prevStream := p.stream.Peek()`, `prevFile := p.currentStreamFile` containing path/headers/expiresAt/gain) and set `Switching: true` on `p.stream` — **do NOT call `p.engine.Stop()` yet**, so current audio keeps playing uninterrupted during resolution.
    - Capture `track := current`, `gen := p.switchGen`, `entryID := p.queue.current().ID`.
    - Resolve `st, err := qs.ResolveQuality(track, quality)` in a goroutine.
    - Back on main thread (`p.post`):
      - If `p.switchGen != gen` or `!p.loaded` or current queue entry changed (`p.queue.current().ID != entryID`): ignore stale result.
      - If `err != nil`: clear `Switching: false` on `p.stream`, do **not** call `commit()`, do **not** touch `p.engine`, invoke `onResult(StreamInfo{}, err)` (UI displays error toast).
      - If `err == nil`:
        - Compute `resumeAt := p.position.Peek()` (live position at swap time) and `paused := !p.playing.Peek()`.
        - Disarm any gapless follower (`p.disarm()`).
        - Allocate new `p.lastFile++`, build `player.File{ID: p.lastFile, Path: st.Path(), Headers: st.Headers, ExpiresAt: st.ExpiresAt, Gain: p.gainOf(), Resume: false}`.
        - Store a pending switch rollback state (`fileID: f.ID`, `prevFile`, `prevStream`, `resumeAt`, `paused`, `nextInfo`, `commit`, `onResult`), update `p.file = f.ID`, `p.retried = false`, `p.reopening = false`, and call `p.engine.Load(f, resumeAt, paused)`.
        - Do **NOT** reset `p.listening` (no duplicate `nowPlaying`/`scrobble`/`playEnded`).
    - When `player.EventOpened` arrives for the pending switch's `fileID`:
      - Commit the switch: invoke `commit()`, publish `nextInfo` (`Switching: false`) on `p.stream`, clear rollback state, re-arm gapless follower (`p.arm()`), and invoke `onResult(nextInfo, nil)`.
    - If `player.EventFailed` arrives for the pending switch's `fileID` before `EventOpened` (e.g., libmpv cannot decode the new format or CDN returns an error):
      - Do **not** call `commit()` and do **not** call `p.fail()` (must not skip track or halt at `0:00`).
      - Clear rollback state, restore `p.stream` to `prevStream` (`Switching: false`), allocate a fresh `fileID` for `prevFile` and reload it at `resumeAt` with `paused`, and invoke `onResult(StreamInfo{}, err)` so the UI shows an error toast while playback continues on the previous working quality.
  - Note: What if the user clicks the already-active quality? If `quality == currentRequested` and `!Switching` and actual quality matches requested, close menu as a no-op. (If the track had fallen back and the user retries or picks another, proceed cleanly.)

### 5.5 Playback UI & Settings UI (`mygo/internal/ui/widget`, `nowplaying`, `shell`, `pages`, `l10n`)

#### Shared Quality Switcher Component (`mygo/internal/ui/widget/quality.go` or `mygo/internal/ui/shell/quality.go`)
Because both the **Now Playing bar** and the **bottom floating player bar** need the exact same quality menu logic with slightly different button styling (matching how `widget.Segment` and `widget.Volume` are shared between both bars!), implement a shared `widget.QualitySwitcher` (or `widget.QualityButton` + `QualityMenu`) parameterized by a `QualityLook`:

- **Visibility**: Rendered only when `pb.Current().Get().FromPlugin()` is true.
- **Button Layout & Look**:
  - **Now Playing bar**: between `Volume` and `More`, height `72`, radius `24`, `Rest: black(0.22)`, `Hover: black(0.42)`, text `theme.White` (or `theme.Accent` when lossless/hi-res+ or active), min-width `58`, horizontal padding `14`, max-width `108` with ellipsis so long localized short labels never break the bar.
  - **Bottom Player Bar**: between `Volume` and `Queue`, height `64`, radius `22`, `Box: s.Shadow(segmentShadow)`, `Rest: theme.Floating`, `Hover: theme.Hover`, text `theme.Ink`, min-width `52`, horizontal padding `12`, max-width `96` with ellipsis.
  - **Button Text**:
    - Displays the short label of the **actual playing quality** if `StreamInfo.Quality` matches a known option for the track/source; otherwise displays the short label of the **preferred quality** for the source.
    - While `StreamInfo.Switching` is true, dims text slightly or shows a compact spinner/indicator so the user knows the switch is in progress.
  - **Tooltip** (`widget.BarTip`): `"音质 · <Full Label>"` (plus `" · 960 kbps"` if bitrate > 0).

- **Popover Menu** (opened via `MenuBase` with `Side: ui.SideTop, Align: s.End, Offset: 8, EdgeMargin: 8`):
  - Width: `300` px (scrollable `MenuPanel` when options exceed viewport height — essential for Kugou's 17 tiers!).
  - **Header** (pinned above first separator):
    - Row 1: `"音质"` (`l10n.AudioQuality()`) on the left; if dynamic `qualities({ id })` is currently loading, a tiny spinner/status text on the right.
    - Row 2 (when `StreamInfo` has active stream details): formatted spec line, e.g. `"当前：FLAC · 960 kbps · 32.4 MB"` (omitting unknown fields; using `l10n` byte/bitrate formatting). If actual `Quality` differs from `Requested` (and both are non-empty), append a subtle note: `"（已回落至 <actualLabel>）"`.
  - **Options List**:
    - Trigger `Content.TrackQualities(currentTrack, ...)` when the track changes (or when the menu opens, deduplicated by `online.Data` cache) so opening the menu is usually already populated, and if still in flight, immediately renders static manifest options and reactively updates in place when dynamic data arrives!
    - Group headers: whenever `opt.Group != ""` and differs from previous option's group, render a subtle divider (if not first) and compact uppercase/muted group label (`11px`, `theme.Faint`, padded).
    - Each option row (height auto / `48px` when subtitle is present, `36px` without subtitle):
      - Top line: `opt.Label` (14px/600, `theme.Ink`, or `theme.Faint` if `Unavailable`) + optional compact pill badge for `opt.Reason` when `opt.Reason != ""` (e.g., `VIP`, `SVIP`).
      - Second line (when `Description`, `BitRate`, `SampleRate`/`BitDepth`, or `Size` is present): compact muted metadata joined with `" · "`, e.g., `"24-bit / 96 kHz · 48.2 MB"` or `"320 kbps · 8.9 MB"`.
      - Right side: `check` icon (`theme.Accent`) if `opt.ID == preferredQuality`. If `opt.ID == actualQuality && actualQuality != preferredQuality`, show a subtle muted dot or `"当前"` tag so the fallback target is unmistakably clear.
      - Clicking an available option triggers `SwitchQuality` and closes the menu. Unavailable options are disabled and non-clickable.

- **General Settings → Playback (`mygo/internal/ui/pages/general.go`)**:
  - When `p.Plugins != nil` and the active source is an online plugin (`source != "local"`), show a row `"音质"` (`l10n.SettingsAudioQuality()`) with a `pick(...)` dropdown listing that source's static manifest qualities (or standard 3 tiers), synced with `Settings.StreamQuality(source)`. Changing it here calls the same quality-switch handler (so if a song from that source is currently playing, it switches seamlessly too!).

#### Localization (`mygo/internal/ui/l10n`)
Add keys to all 14 `.arb` files + `keys.go`:
- `audioQuality` ("音质" / "Audio Quality")
- `audioQualityCurrent` ("当前：{spec}" / "Playing: {spec}")
- `audioQualityFallback` ("已回落至 {quality}" / "Fell back to {quality}")
- `audioQualityLoading` ("正在获取可用音质…" / "Checking available qualities…")
- `audioQualitySwitchFailed` ("切换音质失败" / "Couldn't switch audio quality")
- `qualityStandard` / `qualityStandardShort` / `qualityStandardDesc` ("标准" / "标准" / "128 kbps")
- `qualityHigh` / `qualityHighShort` / `qualityHighDesc` ("极高" / "极高" / "320 kbps")
- `qualityLossless` / `qualityLosslessShort` / `qualityLosslessDesc` ("无损" / "无损" / "FLAC")
- Keep `app_zh_Hant.arb` idiomatic TW/HK Chinese (e.g. `音質`, `無損`, `已降級至`, `無法切換音質`).

### 5.6 Plugin Updates

#### A. `ypm-plugin-kugoulite` (`/Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite`)
1. **`plugin.json`**:
   - Add `qualities` array covering all 17 tiers:
     - Group `"音质"`:
       - `standard` (`标准 128k`, short `标准`, `128 kbps MP3`)
       - `high` (`极高 320k`, short `320k`, `320 kbps MP3`, `default: true`)
       - `lossless` (`无损 FLAC`, short `无损`, `16-bit FLAC`)
       - `hires` (`Hi-Res 无损`, short `Hi-Res`, `24-bit 高解析度无损`)
       - `super` (`DSD`, short `DSD`, `高采样母带级`)
       - `viper_clear` (`蝰蛇超清`, short `超清`, `CD 音质修复`)
       - `viper_tape` (`蝰蛇母带`, short `母带`, `蝰蛇全景母带`)
       - `viper_atmos` (`蝰蛇全景声`, short `全景声`, `空间全景音频`)
       - `viper_hifi` (`蝰蛇 HiFi`, short `HiFi`, `HiFi 现场音效`)
       - `dolby` (`杜比全景声`, short `杜比`, `Dolby Atmos`)
       - `multitrack` (`多轨`, short `多轨`, `人声 + 伴奏多轨`)
     - Group `"魔法音乐"`:
       - `piano` (`钢琴`, short `钢琴`), `acappella` (`人声/伴奏`, short `人声`), `subwoofer` (`骨笛`, short `骨笛`), `ancient` (`尤克里里`, short `尤克里里`), `surnay` (`唢呐`, short `唢呐`), `dj` (`DJ`, short `DJ`).
   - Remove redundant `quality` item from `settings` (keep `autoCheckin`, `neteaseFallback`).
   - Bump `version` (e.g. `1.4.0`).
2. **`index.js`**:
   - Add `export async function qualities({ id })`:
     - Parse track ID with `parseId(id)`.
     - If NetEase fallback track (`neteaseFallbackForHash(t.hash) && neteaseFallbackOn()`): return `standard` & `high` as available (with subtitle noting NetEase fallback) and omit unavailable Kugou-only tiers.
     - Query Kugou resource privilege API (`/v1/get_res_privilege` on `media.store.kugou.com` via signed `api()`, with `relate: 1, resource: [{ type: 'audio', page_id: 0, hash: t.hash, album_id: Number(t.albumId) || 0 }]` — or `/v2/get_res_privilege/lite` as supported by Kugou Lite).
     - Inspect returned `relate_goods` / `info`: map each item's `quality` / `level` / `bitrate` / `filesize` / `extname` / `privilege` to our declared tier IDs (`128`→`standard`, `320`→`high`, `flac`→`lossless`, `high`→`hires`, `super`, `viper_clear`, `viper_tape`, `viper_atmos`, `viper_hifi`, `dolby`, `multitrack`).
     - For each standard/high-res tier in `"音质"`:
       - If present in `relate_goods`: populate exact `size`, `bitRate`, `format`; if account lacks privilege (`privilege >= 10` and not VIP, or `status === 2`), mark `available: false` with `reason: 'VIP'` (or keep selectable when signed-in VIP / free).
       - If absent from `relate_goods` (when `relate_goods` was successfully returned): mark `available: false`, `reason: '此歌曲暂无'`.
     - Append `"魔法音乐"` group options as available (Kugou generates them on demand without listing them in `relate_goods`).
     - If the privilege API fails or returns no `relate_goods`, return the static list (all available) so playback switching is never blocked.
   - Update `stream({ id, quality })`:
     - Use passed `quality` directly (`const q = Object.prototype.hasOwnProperty.call(QUALITY_CHAIN, quality) ? quality : 'high'`), no longer overridden by `host.setting('quality')`.
     - Map the actual matched Kugou `q` code in `songUrl` back to our declared quality ID (`'128'`→`'standard'`, `'320'`→`'high'`, `'flac'`→`'lossless'`, `'high'`→`'hires'`, and identity for `super`, `viper_*`, `dolby`, `multitrack`, magic tiers) and set `AudioStream.quality` to that exact ID.
   - Update `locales/` translations if present.

#### B. `ypm-plugin-netease` (fork of `lymzzyh/ypm-plugin-netease` → `AleHeinesen/ypm-plugin-netease`)
1. **Repository setup**:
   - Fork `lymzzyh/ypm-plugin-netease` to `AleHeinesen/ypm-plugin-netease` using `/Users/heinesenale/Desktop/github token`.
   - Clone to `/Users/heinesenale/VscodeProjects/ypm-plugin-netease` with `upstream` pointing to `lymzzyh/ypm-plugin-netease`.
2. **`plugin.json`**:
   - Add `qualities` array:
     - `standard` (`标准`, short `标准`, `128 kbps`)
     - `high` (`极高`, short `极高`, `320 kbps`, `default: true`)
     - `lossless` (`无损`, short `无损`, `FLAC`)
     - `hires` (`Hi-Res`, short `Hi-Res`, `24-bit 高解析度无损`)
     - `jyeffect` (`高清臻音`, short `臻音`, `空间环绕`)
     - `sky` (`沉浸环绕声`, short `环绕声`, `杜比/沉浸声场`)
     - `jymaster` (`超清母带`, short `母带`, `24-bit / 192 kHz`)
   - Remove redundant `quality` entry from `settings` (keep `hideLyricTranslation`).
   - Bump `version` (e.g. `1.5.0`).
3. **`index.js`**:
   - Add `export async function qualities({ id: value })`:
     - Call `/api/song/music/detail/get` (`{ songId }`) and `/api/v3/song/detail` (`{ c: JSON.stringify([{ id: songId }]) }`) in parallel (tolerating failure of either).
     - Map NetEase detail fields (`l`→`standard`, `h`→`high`, `sq`→`lossless`, `hr`→`hires`, `je`→`jyeffect`, `sk`→`sky`, `jm`→`jymaster`) to exact `bitRate`, `size`, `sampleRate`, `format`.
     - Use `privileges[0]` (`plLevel`, `maxBrLevel`, `chargeInfoList`, `fee`) to determine availability and `reason` (e.g., if song does not have a tier → `available: false, reason: "暂无"`; if song has it but account `plLevel` is lower or `chargeInfoList` marks it VIP/SVIP → `available: false, reason: "VIP"` / `"SVIP"`).
     - If both APIs fail, fall back to static list.
   - Update `stream({ id: value, quality = "high" })`:
     - Support full descending fallback chain: `jymaster` → `sky` → `jyeffect` → `hires` → `lossless` → `high` (`exhigh`) → `standard`.
     - Honor passed `quality` directly (not overridden by `host.setting("quality")`).
     - Normalize returned `s.level` to declared ID (`exhigh` / `higher` → `"high"`, `standard` → `"standard"`, `lossless` → `"lossless"`, `hires` → `"hires"`, `jyeffect` → `"jyeffect"`, `sky` → `"sky"`, `jymaster` → `"jymaster"`).
   - Add/update tests in `test/`.

## 6. What's Left to the Builder
- Exact SVG/badge typography sizing, animation timings, and spacing details within the stated pixel bounds (`barHeight = 72`, `segmentHeight = 64`, `menuWidth = 300`).
- Exact helper function decomposition and file layout within `mygo/internal/ui/widget`, `mygo/internal/app/playback`, and `mygo/internal/app/online`.
- Exact Kugou `/v1/get_res_privilege` vs `/v2/get_res_privilege/lite` payload probing against live Kugou Lite gateway (verifying response field names in practice while implementing the plugin, with clean static fallback).
- Exact unit/integration test cases covering cache key isolation, `CacheAudioMatches`, seamless mid-track reload (playing & paused & error & rapid double-switch), manifest/dynamic quality merging, l10n checks, and plugin unit tests.

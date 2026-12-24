# Audio Quality Switcher & Plugin Quality Protocol Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add first-class audio quality switching to YesPlayMusic's Now Playing page, bottom player bar, and General Settings backed by an extended two-layer plugin quality protocol (`plugin.json` `qualities` + optional per-track `qualities({ id })` op + arbitrary `stream({ id, quality })` IDs), and update both `ypm-plugin-kugoulite` and a fork of `lymzzyh/ypm-plugin-netease` to implement it.

**Architecture:** Extend `internal/model` and `internal/plugin` with `QualityOption` manifest declarations and `OpQualities`, scope audio cache keys and prefetching by per-source quality in `internal/app/online`, add `player.EventOpened` and rollback-safe mid-track reloading in `internal/app/playback`, and mount a shared quality popover widget in `nowplaying`, `shell`, and `pages/general`. Respect strict layer boundaries (`model` → `backend` → `app` → `ui`; no sibling imports inside `app/*`, wired in `main.go`). Finally, adopt the protocol in `ypm-plugin-kugoulite` and forked `AleHeinesen/ypm-plugin-netease`.

**Tech Stack:** Go 1.27.3+, MyGo UI (`github.com/egoist/mygo`), QuickJS plugin host, libmpv, Node.js (plugin tests), GitHub REST API.

**Spec:** [docs/superpowers/specs/2026-12-24-audio-quality-switcher-design.md](../specs/2026-12-24-audio-quality-switcher-design.md)

## Global Constraints

- Verify in `mygo/`: `go vet ./...`, `go test -race ./...`, `go test ./internal/ui/l10n`, and 6-target cross-compilation (`CGO_ENABLED=0 GOOS=darwin|linux|windows GOARCH=amd64|arm64 go build .`). Run `gofmt -w` on touched Go files.
- Keep `appVersion` in `mygo/system.go` at `3.2.0`; keep plugin `minAppVersion` at `3.0.0` (`ypm-plugin-kugoulite`) and `3.2.0` (`ypm-plugin-netease`).
- Respect package layering enforced by `mygo/architecture_test.go`: `ui/*` must not import `player`, `cache`, `platform`, `os`, or `net/http`; `app/*` packages must not import sibling `app/*` packages.
- No hardcoded UI strings: add every key to `mygo/internal/ui/l10n/arb/app_zh.arb` (with `@description`), `app_zh_Hant.arb` (Taiwan/Hong Kong wording), all other 15 `.arb` files (17 total), and `mygo/internal/ui/l10n/keys.go`. Format sizes/bitrates/sample rates with `l10n/format.go` helpers.
- Linear git history (no merge commits); English commit messages following Conventional Commits (`type(scope): summary`, <= 72 chars) and English code comments in `YesPlayMusic`.
- Never print, log, or commit the GitHub token at `/Users/heinesenale/Desktop/github token`.
- Push `ypm-plugin-kugoulite` updates to `origin feat/netease-fill` and forked `AleHeinesen/ypm-plugin-netease` updates to `origin main` (no GitHub Releases/tags).

## Review Focus

1. Switching to a quality whose format/codec fails to open in libmpv after `stream()` returns a URL must roll back to the previous working stream at the current position without skipping tracks or committing the broken quality → pinned in Task 4 (`TestSwitchQualityRollsBackOnEngineFailure`).
2. Rapidly switching qualities twice in a row, or skipping to another track while a switch is resolving, must discard stale in-flight resolutions so they never overwrite the newer selection → pinned in Task 4 (`TestSwitchQualityIgnoresStaleSwitchAndTrackChange`).
3. Malformed plugin quality IDs (empty, containing `/`, control chars, >64 chars, or duplicates) must be filtered out during manifest/op parsing so audio cache keys cannot collide or escape, and omitted dynamic labels/groups must inherit from manifest defaults → pinned in Task 1 (`TestParseManifestQualitiesValidation`) & Task 3 (`TestTrackQualitiesMergesManifestDefaults`).
4. `host.cache.invalidate("stream/<trackId>")` must invalidate every cached quality variant of `<trackId>` (and legacy unqualified keys) while leaving other tracks intact → pinned in Task 1 (`TestCacheAudioMatchesQualifiedKeys`).
5. Playing a local track must hide the quality button; switching online sources must keep per-source quality preferences independent; dynamic `qualities({ id })` failures must fall back cleanly to static manifest options → pinned in Task 2 (`TestStreamQualityIsolatedPerSource`) & Task 6 (`TestQualityButtonHiddenForLocalAndFallbackOnError`).

---

## File Structure Map

### YesPlayMusic (`mygo/` + `docs/`)
- **Modify** `mygo/internal/model/source.go` — add `QualityOption`, `ValidQualityID`, `SourceInfo.Qualities`.
- **Modify** `mygo/internal/plugin/manifest.go` — parse & validate `qualities` in `plugin.json`.
- **Modify** `mygo/internal/plugin/source.go` — add `OpQualities`, `KnownOps`, `(s *Source) Qualities(id string)`.
- **Modify** `mygo/internal/plugin/cachepaths.go` — add `"qualities"` to `CacheRoots`, update `CacheAudioMatches` for `<source>@<account>/<quality>/<id>`.
- **Modify** `docs/plugins.md`, `docs/plugins.zh-CN.md` — document manifest `qualities`, `qualities({ id })`, and extended `stream({ id, quality })`.
- **Modify** `mygo/internal/platform/prefs.go` — add `StreamQualities map[string]string`.
- **Modify** `mygo/internal/app/settings/choices.go`, `live.go` — per-source `StreamQuality` / `SetStreamQuality` + `ResolveQuality`.
- **Modify** `mygo/internal/app/online/streams.go`, `data.go`, `content.go` — quality-scoped `Streams.Key` / `KeyFor` / `ResolveQuality`, `PolicyQualities`, `Content.SourceQualities` & `Content.TrackQualities`.
- **Modify** `mygo/internal/player/events.go` — add `EventOpened` emitted in `Player.opened`.
- **Create** `mygo/internal/app/playback/quality.go` — `StreamInfo`, `QualityStreams`, `SwitchQuality`, rollback handling.
- **Modify** `mygo/internal/app/playback/playback.go`, `gapless.go`, `recovery.go` — track `StreamInfo` & active `player.File`, wire `EventOpened` and rollback on `EventFailed`.
- **Modify** `mygo/internal/ui/l10n/format.go`, `keys.go`, `arb/*.arb` — `BitRate`, `SampleRate`, and all quality l10n strings across all 14 locales.
- **Create** `mygo/internal/ui/widget/quality.go` — shared `QualityLook`, `QualityState`, `QualityButton`, scrollable `QualityMenu` with header, groups, metadata subtitles, disabled/reason badges, and check/fallback indicators.
- **Create** `mygo/internal/ui/shell/quality.go` — controller wiring `Playback`, `Settings`, `Content`, `Ahead`, and `Toast` into `widget.QualityButton` + legacy `settings.quality` migration helper.
- **Modify** `mygo/internal/ui/nowplaying/nowplaying.go`, `bar.go` — embed quality switcher between Volume and More.
- **Modify** `mygo/internal/ui/shell/playerbar.go`, `shell.go` — embed quality switcher between Volume and Queue, pass controller to `nowplaying.Page` and `pages.Pages`.
- **Modify** `mygo/internal/ui/pages/pages.go`, `general.go` — add synced quality selector row in General Settings → Playback for active online source.
- **Modify** `mygo/main.go` — wire `streams.Quality`, legacy `settings.quality` migration, and quality-change prefetch refresh.

### Plugins
- **Modify** `/Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite/{plugin.json,index.js,locales/*}`
- **Fork & Modify** `/Users/heinesenale/VscodeProjects/ypm-plugin-netease/{plugin.json,index.js,test/*}`

---

### Task 1: Model & Plugin Quality Protocol

**Files:**
- Modify: `mygo/internal/model/source.go`
- Modify: `mygo/internal/plugin/manifest.go`
- Modify: `mygo/internal/plugin/source.go`
- Modify: `mygo/internal/plugin/cachepaths.go`
- Modify: `docs/plugins.md`, `docs/plugins.zh-CN.md`
- Test: `mygo/internal/plugin/manifest_test.go`, `mygo/internal/plugin/source_test.go`, `mygo/internal/plugin/cachepaths_test.go`

**Interfaces:**
- Produces:
  - `model.QualityOption` struct (`ID, Label, ShortLabel, Description, Group string; Default bool; BitRate int; Size int64; SampleRate, BitDepth int; Format string; Unavailable bool; Reason string`)
  - `model.ValidQualityID(id string) bool`
  - `model.SourceInfo.Qualities []model.QualityOption`
  - `plugin.OpQualities Op = "qualities"` (in `KnownOps`)
  - `(s *plugin.Source) Qualities(id string) ([]model.QualityOption, error)`
  - `"qualities"` in `plugin.CacheRoots`
  - `plugin.CacheAudioMatches(source, path string, all bool, key string) bool` supporting both `<source>@<account>/<id>` and `<source>@<account>/<quality>/<id>`

- [ ] **Step 1: Write failing tests in `manifest_test.go`, `source_test.go`, and `cachepaths_test.go`**

Add:
- `TestParseManifestQualitiesValidation` in `mygo/internal/plugin/manifest_test.go`: parses a manifest containing valid entries (with `default: true`, omitted `shortLabel`, `group`), an empty `id`, an `id` with `/`, an `id` > 64 chars, and a duplicate `id`; asserts only valid unique entries survive, `ShortLabel` defaults to `Label`, and `Label` defaults to `ID`.
- `TestSourceQualitiesOp` in `mygo/internal/plugin/source_test.go`: runs a minimal JS fixture exporting `qualities({ id })` returning both an array and `{ qualities: [...] }` including `available: false`, `bitRate`, `size`, `sampleRate`, `bitDepth`, `format`, `reason`; asserts `s.Can(OpQualities)` is true and `s.Qualities("t1")` decodes every field accurately (omitted `available` → `Unavailable: false`, `available: false` → `Unavailable: true`, invalid IDs dropped).
- `TestCacheAudioMatchesQualifiedKeys` in `mygo/internal/plugin/cachepaths_test.go`: asserts `CacheAudioMatches("kugou", "stream/abc", false, ...)` returns `true` for `"kugou@u1/abc"` (legacy), `"kugou@u1/lossless/abc"`, `"kugou@u1/viper_tape/abc"`, and `"kugou@u1/high/dir/abc"` (when `path == "stream/dir/abc"`), and `false` for `"kugou@u1/high/other"` or `"other@u1/high/abc"`; asserts `"qualities"` and `"qualities/abc"` are valid cache paths in `NormalizeCachePaths`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd mygo && go test ./internal/plugin -run "TestParseManifestQualitiesValidation|TestSourceQualitiesOp|TestCacheAudioMatchesQualifiedKeys" -v`
Expected: FAIL (compile error / undefined symbols).

- [ ] **Step 3: Implement `QualityOption`, manifest parsing, `OpQualities`, and `CacheAudioMatches`**

1. In `mygo/internal/model/source.go`: define `QualityOption`, `ValidQualityID(id string) bool` (non-empty, `len <= 64`, no `/`, no whitespace or ASCII control chars `< 0x20` or `0x7f`), and add `Qualities []QualityOption` to `SourceInfo`.
2. In `mygo/internal/plugin/manifest.go`: in `SourceInfoOf(j)`, parse `j["qualities"]` via a shared helper `parseQualityOptions(v any, allowDynamic bool) []model.QualityOption` deduplicating by `ID` and validating via `model.ValidQualityID`.
3. In `mygo/internal/plugin/source.go`:
   - Add `OpQualities Op = "qualities"` and include it in `KnownOps`.
   - Implement `(s *Source) Qualities(id string) ([]model.QualityOption, error)` calling `s.call(OpQualities, map[string]any{"id": id})`, accepting either `[]any` or `map[string]any{"qualities": []any}` (matching `SavedAlbums` flexibility), parsing `id`, `label`, `shortLabel`, `description`, `group`, `bitRate`, `size` (int64), `sampleRate`, `bitDepth`, `format`, `available` (`v == false` → `Unavailable: true`), `reason`. Note: do NOT default empty `Label`/`ShortLabel` when `allowDynamic` is true so Task 3 can inherit them from manifest defaults (only fall back after merge).
4. In `mygo/internal/plugin/cachepaths.go`:
   - Add `"qualities"` to `CacheRoots`.
   - Update `CacheAudioMatches`: after `first := strings.IndexByte(key, '/')`, set `rest := key[first+1:]`; return `true` if `rest == id` OR if `_, afterQ, hasQ := strings.Cut(rest, "/"); hasQ && afterQ == id`.
5. Update `docs/plugins.md` and `docs/plugins.zh-CN.md`: document manifest `qualities`, `qualities({ id })`, `QualityOption` TypeScript type, extended `stream({ id, quality })`, and `"qualities"` cache invalidation root.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd mygo && go test -race ./internal/model ./internal/plugin`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add mygo/internal/model/source.go mygo/internal/plugin/manifest.go mygo/internal/plugin/manifest_test.go mygo/internal/plugin/source.go mygo/internal/plugin/source_test.go mygo/internal/plugin/cachepaths.go mygo/internal/plugin/cachepaths_test.go docs/plugins.md docs/plugins.zh-CN.md
git commit -m "feat(plugin): add manifest and per-track audio quality protocol"
```

---

### Task 2: Per-Source Quality Preferences & Resolution

**Files:**
- Modify: `mygo/internal/platform/prefs.go`
- Modify: `mygo/internal/app/settings/choices.go`
- Modify: `mygo/internal/app/settings/live.go`
- Test: `mygo/internal/app/settings/settings_test.go`

**Interfaces:**
- Consumes: `model.QualityOption` (Task 1)
- Produces:
  - `platform.Prefs.StreamQualities map[string]string` (`json:"streamQualities,omitempty"`)
  - `(s *settings.Settings) StreamQuality(source string) string`
  - `(s *settings.Settings) SetStreamQuality(source, quality string)`
  - `(l *settings.Live) StreamQuality(source string) string`
  - `(l *settings.Live) SetStreamQuality(source, quality string)`
  - `settings.ResolveQuality(saved string, declared []model.QualityOption) string`

- [ ] **Step 1: Write failing tests in `mygo/internal/app/settings/settings_test.go`**

Add:
- `TestStreamQualityIsolatedPerSource`: saves `"viper_tape"` for `"kugou-lite"` and `"jymaster"` for `"netease"`, flushes and reloads from `PrefsFile`, asserts each source reads its own value independently, empty string deletes the entry, and mutating map clones does not race.
- `TestResolveQuality`: verifies priority order:
  1. Non-empty `saved` returned for declared sources (and for standard 3 tiers `standard`/`high`/`lossless` when `declared` is empty; unknown `saved` with empty `declared` falls back to `"high"`).
  2. When `saved == ""`: returns entry with `Default: true` if present; else `"high"` if in `declared` or `declared` is empty; else `declared[0].ID`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd mygo && go test ./internal/app/settings -run "TestStreamQualityIsolatedPerSource|TestResolveQuality" -v`
Expected: FAIL (undefined methods).

- [ ] **Step 3: Implement `StreamQualities` in `prefs.go`, `choices.go`, and `live.go`**

1. In `mygo/internal/platform/prefs.go`: add `StreamQualities map[string]string` with tag `` `json:"streamQualities,omitempty"` ``.
2. In `mygo/internal/app/settings/choices.go`:
   - `StreamQuality(source string) string` reads `p.StreamQualities[source]`.
   - `SetStreamQuality(source, quality string)` clones `p.StreamQualities` (matching `SetAccountID`), sets or deletes `source`, skips write if unchanged.
   - `ResolveQuality(saved string, declared []model.QualityOption) string` implements the exact 4-step rule from Spec §5.2.
3. In `mygo/internal/app/settings/live.go`: add reactive `StreamQuality(source string) string` (calls `l.changes.Get()`) and `SetStreamQuality(source, quality string)` (calls `l.Settings.SetStreamQuality` + `l.bump()`).

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd mygo && go test -race ./internal/platform ./internal/app/settings`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add mygo/internal/platform/prefs.go mygo/internal/app/settings/choices.go mygo/internal/app/settings/live.go mygo/internal/app/settings/settings_test.go
git commit -m "feat(settings): persist preferred audio quality per plugin source"
```

---

### Task 3: Quality-Scoped Streams, Cache Keys, Prefetch & Per-Track Quality Cache

**Files:**
- Modify: `mygo/internal/app/online/streams.go`
- Modify: `mygo/internal/app/online/data.go`
- Modify: `mygo/internal/app/online/content.go`
- Test: `mygo/internal/app/online/streams_test.go`, `mygo/internal/app/online/prefetch_test.go`, `mygo/internal/app/online/content_test.go`

**Interfaces:**
- Consumes: `model.QualityOption`, `model.ValidQualityID`, `plugin.OpQualities`, `(s *plugin.Source) Qualities` (Task 1)
- Produces:
  - `online.Streams.Quality func(source string) string` (optional; defaults to `"high"`)
  - `(s *online.Streams) QualityOf(source string) string`
  - `(s *online.Streams) KeyFor(t *model.Track, quality string) string` → `<space>/<quality>/<trackId>`
  - `(s *online.Streams) ResolveQuality(t *model.Track, quality string) (*model.AudioStream, error)`
  - `online.PolicyQualities = Policy{Fresh: 10 * time.Minute, MaxAge: time.Hour, Memory: true}`
  - `(c *online.Content) SourceQualities(source string) []model.QualityOption`
  - `(c *online.Content) TrackQualities(t *model.Track, done func([]model.QualityOption, error))`

- [ ] **Step 1: Write failing tests in `streams_test.go`, `prefetch_test.go`, and `content_test.go`**

Add:
- `TestStreamsCacheIsolatedByQuality` in `mygo/internal/app/online/streams_test.go`: resolves the same track with `Quality` returning `"high"` (caches file A), switches `Quality` to `"lossless"` and resolves again (calls `Stream` with `"lossless"`, caches file B separately), switches back to `"high"` (hits cache A without calling `Stream`); also tests `ResolveQuality(t, "hires")` caches under `<space>/hires/<id>`.
- `TestPrefetchFollowsQualityChange` in `mygo/internal/app/online/prefetch_test.go`: prefetches next track at `"high"`, changes `Streams.Quality` to `"lossless"`, calls `Follow(...)` again; asserts old preloaded entry is forgotten and new prefetch fetches `"lossless"`.
- `TestTrackQualitiesMergesManifestDefaults` and `TestTrackQualitiesFallsBackOnError` in `mygo/internal/app/online/content_test.go`:
  - Dynamic `qualities({ id })` returning `[{ id: "lossless", size: 30000000, bitRate: 960000 }, { id: "hires", available: false, reason: "VIP" }]` merges `Label`, `ShortLabel`, `Description`, `Group` from localized manifest `qualities`, caches the result (second call doesn't re-invoke plugin), and defaults `ShortLabel` to `Label` and `Label` to `ID` when absent in both.
  - When `qualities({ id })` throws an error, `TrackQualities` returns the error alongside/or UI falls back cleanly to `SourceQualities`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd mygo && go test ./internal/app/online -run "TestStreamsCacheIsolatedByQuality|TestPrefetchFollowsQualityChange|TestTrackQualities" -v`
Expected: FAIL

- [ ] **Step 3: Implement quality-scoped `Streams` and `Content.TrackQualities`**

1. In `mygo/internal/app/online/streams.go`:
   - Add `Quality func(source string) string` to `Streams`.
   - Implement `QualityOf(source string) string`: calls `s.Quality(source)` if non-nil; validates with `model.ValidQualityID`; falls back to `"high"`.
   - Implement `KeyFor(t *model.Track, quality string) string` returning `space + "/" + q + "/" + t.ID` (normalizing `q` with `ValidQualityID` → `"high"`). Have `Key(t)` delegate to `KeyFor(t, s.QualityOf(t.Source))`.
   - Implement `freshFor(t *model.Track, quality string)` and `ResolveQuality(t *model.Track, quality string) (*model.AudioStream, error)` sharing the caching logic with `Resolve(t)` (which delegates to `ResolveQuality(t, s.QualityOf(t.Source))`).
   - Update `Reopen(t)` to use `s.Key(t)` and `s.freshFor(t, s.QualityOf(t.Source))`.
   - Update any existing test in `streams_test.go` that asserted the exact old key string `source@account/id` (if any) to match `source@account/high/id`.
2. In `mygo/internal/app/online/data.go`: add `PolicyQualities = Policy{Fresh: 10 * time.Minute, MaxAge: time.Hour, Memory: true}`.
3. In `mygo/internal/app/online/content.go`:
   - Implement `SourceQualities(source string) []model.QualityOption`: looks up `s := c.Plugin(source)`; translates `Label`, `ShortLabel`, `Description`, `Group` via `s.Translate(lang, ...)`; returns nil if plugin is nil or declares none.
   - Implement `TrackQualities(t *model.Track, done func([]model.QualityOption, error))`:
     - If `t == nil || !t.FromPlugin()`: posts `done(nil, nil)`.
     - If `!c.SourceCan(t.Source, plugin.OpQualities)`: posts `done(c.SourceQualities(t.Source), nil)`.
     - Otherwise runs `Get(c.Data, c.key(t.Source, "qualities/"+url.PathEscape(t.ID)), PolicyQualities, ...)` in a goroutine, merges each dynamic option with `SourceQualities(t.Source)` by `ID` (filling empty `Label`, `ShortLabel`, `Description`, `Group`, then ensuring `Label != ""` → `ID` and `ShortLabel != ""` → `Label`, translating dynamic `Label`/`ShortLabel`/`Description`/`Group`/`Reason`), and posts `done(merged, err)`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd mygo && go test -race ./internal/app/online`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add mygo/internal/app/online/streams.go mygo/internal/app/online/streams_test.go mygo/internal/app/online/prefetch_test.go mygo/internal/app/online/data.go mygo/internal/app/online/content.go mygo/internal/app/online/content_test.go
git commit -m "feat(online): scope audio streams by quality and cache per-track qualities"
```

---

### Task 4: Engine `EventOpened` & Seamless Mid-Track Quality Switching with Rollback

**Files:**
- Modify: `mygo/internal/player/events.go`
- Create: `mygo/internal/app/playback/quality.go`
- Modify: `mygo/internal/app/playback/playback.go`
- Modify: `mygo/internal/app/playback/gapless.go`
- Modify: `mygo/internal/app/playback/recovery.go`
- Test: `mygo/internal/player/events_test.go`, `mygo/internal/app/playback/quality_test.go`

**Interfaces:**
- Consumes: `online.Streams.ResolveQuality` & `QualityOf` (via `playback.QualityStreams` optional interface, satisfied by `*online.Streams`)
- Produces:
  - `player.EventOpened` (`EventKind`)
  - `playback.StreamInfo` struct (`TrackKey, Requested, Quality, Type string; BitRate int; Size int64; Switching bool`)
  - `playback.QualityStreams` optional interface (`ResolveQuality(t *model.Track, quality string) (*model.AudioStream, error)` and `QualityOf(source string) string`)
  - `(p *playback.Playback) Stream() ui.Reader[StreamInfo]`
  - `(p *playback.Playback) SwitchQuality(source, quality string, commit func(), onResult func(StreamInfo, error))`

- [ ] **Step 1: Write failing tests in `mygo/internal/app/playback/quality_test.go`**

Test cases (using a mock engine that can emit `EventOpened`, `EventPosition`, `EventFailed`, `EventAdvanced` and a mock `QualityStreams`):
1. `TestStreamInfoUpdatedOnLoadAndGaplessAdvance`: asserts `pb.Stream().Peek()` reflects `Quality`, `Requested`, `Type`, `BitRate`, `Size` on initial load, updates immediately on gapless `EventAdvanced`, and clears on local track / empty queue.
2. `TestSwitchQualityPlayingSeamless`: starts playing online track at `"high"`, advances to `42s`, calls `SwitchQuality("test.src", "lossless", commit, onResult)`:
   - While resolving: `Stream().Peek().Switching == true`, `engine.Stop()` was NOT called, `commit` was NOT called yet.
   - After resolve: `engine.Load` called with `Resume: false`, `start: 45s` (live position after 3s elapsed during resolve), `paused: false`; `listening` NOT restarted (no duplicate `Started`/`Ended` report).
   - After `EventOpened`: `commit` called once, `Stream().Peek()` has `Quality: "lossless", Switching: false`, `onResult` gets `nil` err.
3. `TestSwitchQualityPausedStaysPaused`: pauses at `30s`, switches to `"lossless"`, asserts `engine.Load` called with `start: 30s, paused: true`, commits on `EventOpened`, remains paused.
4. `TestSwitchQualityResolveFailureKeepsPlaying`: `ResolveQuality` returns an error; asserts `engine` is untouched, `commit` NOT called, `Switching` resets to `false`, `onResult` receives the error.
5. `TestSwitchQualityRollsBackOnEngineFailure`: `ResolveQuality` succeeds with a broken URL, `engine.Load` is called, then engine emits `EventFailed` before `EventOpened`; asserts `commit` NOT called, playback does NOT skip to next track or call `p.fail`, engine reloads the previous working `player.File` at `resumeAt` with original `paused` state, `Stream()` restores `prevStream` (`Switching: false`), and `onResult` receives the error.
6. `TestSwitchQualityIgnoresStaleSwitchAndTrackChange`:
   - Subtest A: starts switch to `"lossless"`, before it resolves starts switch to `"hires"`; `"hires"` finishes and opens, then stale `"lossless"` finishes late and is ignored.
   - Subtest B: starts switch to `"lossless"`, user calls `Next()` before it resolves; late `"lossless"` resolution is discarded.
7. `TestSwitchQualityWhenUnloadedOrOtherSourceCommitsImmediately`: when paused/unloaded or playing a local track or another source, `SwitchQuality` calls `commit()` immediately without touching `engine`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd mygo && go test ./internal/app/playback -run "TestStreamInfo|TestSwitchQuality" -v`
Expected: FAIL

- [ ] **Step 3: Emit `EventOpened` in `player` and implement `StreamInfo` + `SwitchQuality` in `playback`**

1. In `mygo/internal/player/events.go`:
   - Add `EventOpened` to `EventKind`.
   - In `Player.opened(m)`, emit `p.onEvent(Event{Kind: EventOpened, ID: id})` right after releasing `p.fileMu` (before or alongside `EventDuration`).
2. In `mygo/internal/app/playback/quality.go`:
   - Define `StreamInfo`, `QualityStreams`, `pendingSwitch` struct (holding `fileID uint64`, `prevFile player.File`, `prevStream StreamInfo`, `resumeAt time.Duration`, `paused bool`, `nextFile player.File`, `nextStream StreamInfo`, `commit func()`, `onResult func(StreamInfo, error)`).
   - Implement `Stream() ui.Reader[StreamInfo]`, `streamInfoOf(t *model.Track, requested string, st *model.AudioStream) StreamInfo`, `requestedQuality(source string) string`, and `SwitchQuality(source, quality string, commit func(), onResult func(StreamInfo, error))` following Spec §5.4 exactly.
   - Implement `handleOpened(fileID uint64)` and `handleSwitchFailed(fileID uint64, err error) bool`.
3. In `mygo/internal/app/playback/playback.go`, `gapless.go`, `recovery.go`:
   - Add fields on `Playback`: `stream *ui.Signal[StreamInfo]`, `activeFile player.File`, `switchGen uint64`, `switching *pendingSwitch`.
   - Initialize `stream: ui.NewSignal(StreamInfo{})` in `New`.
   - Update `newFile` to return `(player.File, StreamInfo, bool)` and store `stream` + `file` on `armed` and `activeFile` when loaded (`load`, `advanced`, `recoverStream`).
   - Clear `switching = nil`, bump `switchGen++` on `start`, `halt`, `show`, `load` so a track change cleanly invalidates any in-flight switch.
   - In `Playback.Handle(e)`:
     - On `player.EventOpened`: call `p.handleOpened(e.ID)`.
     - On `player.EventFailed`: if `p.handleSwitchFailed(e.ID, e.Err)` returns true, return without falling into `recoverStream`/`p.fail`.
   - In `Playback.Close()`: clear `p.switching = nil`, bump `p.switchGen++`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd mygo && go test -race ./internal/player ./internal/app/playback`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add mygo/internal/player/events.go mygo/internal/app/playback/quality.go mygo/internal/app/playback/quality_test.go mygo/internal/app/playback/playback.go mygo/internal/app/playback/gapless.go mygo/internal/app/playback/recovery.go
git commit -m "feat(playback): add seamless mid-track quality switching with rollback"
```

---

### Task 5: Localization & Audio Spec Formatting (`internal/ui/l10n`)

**Files:**
- Modify: `mygo/internal/ui/l10n/format.go`
- Modify: `mygo/internal/ui/l10n/keys.go`
- Modify: all 17 files in `mygo/internal/ui/l10n/arb/app_*.arb`
- Test: `mygo/internal/ui/l10n/l10n_test.go`

**Interfaces:**
- Produces:
  - `l10n.BitRate(bps int) string` (e.g. `320000` → `"320 kbps"`, `1411000` → `"1411 kbps"` / locale-safe; `<= 0` → `""`)
  - `l10n.SampleRate(hz int) string` (e.g. `96000` → `"96 kHz"`, `44100` → `"44.1 kHz"` / `"44,1 kHz"` using `decimal()`; `<= 0` → `""`)
  - `l10n.AudioQuality() string`
  - `l10n.AudioQualityCurrent(spec string) string`
  - `l10n.AudioQualityFallback(quality string) string`
  - `l10n.AudioQualityLoading() string`
  - `l10n.AudioQualitySwitchFailed() string`
  - `l10n.QualityStandard() string`, `QualityStandardShort() string`, `QualityStandardDesc() string`
  - `l10n.QualityHigh() string`, `QualityHighShort() string`, `QualityHighDesc() string`
  - `l10n.QualityLossless() string`, `QualityLosslessShort() string`, `QualityLosslessDesc() string`

- [ ] **Step 1: Write failing test in `mygo/internal/ui/l10n/l10n_test.go`**

Add `TestAudioQualityFormatting` verifying `BitRate(320000) == "320 kbps"`, `BitRate(0) == ""`, `SampleRate(44100)` uses `.` in `en`/`zh` and `,` in `de`/`fr`, `SampleRate(96000) == "96 kHz"`, and that `AudioQuality()` / `AudioQualityFallback("FLAC")` return expected strings in `zh`, `zh_Hant`, and `en`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd mygo && go test ./internal/ui/l10n -run TestAudioQualityFormatting -v`
Expected: FAIL (undefined functions).

- [ ] **Step 3: Add formatting helpers, `keys.go` accessors, and all 17 `.arb` entries**

1. Add `BitRate(bps int) string` and `SampleRate(hz int) string` to `mygo/internal/ui/l10n/format.go` using `decimal(...)`.
2. Add the 14 keys (with `@description` metadata in `app_zh.arb` and proper TW/HK wording in `app_zh_Hant.arb`: `音質`, `無損`, `極高`, `標準`, `已降級至 {quality}`, `無法切換音質`, etc., and idiomatic translations in all other 15 `.arb` files: `en`, `ja`, `ko`, `de`, `fr`, `es`, `ru`, `pt`, `id`, `it`, `tr`, `vi`, `th`, `pl`, `nl`).
3. Add matching accessors to `mygo/internal/ui/l10n/keys.go`.

- [ ] **Step 4: Run tests to verify all locales pass**

Run: `cd mygo && go test -race ./internal/ui/l10n`
Expected: PASS (both `TestEveryLanguageHasEveryKey` and `TestEveryKeyTheAppAsksForExists` pass).

- [ ] **Step 5: Commit**

```bash
git add mygo/internal/ui/l10n/
git commit -m "feat(l10n): add audio quality labels and bitrate/sample-rate formatters"
```

---

### Task 6: Quality Switcher UI (Now Playing, Player Bar, General Settings) & App Wiring

**Files:**
- Create: `mygo/internal/ui/widget/quality.go`
- Create: `mygo/internal/ui/shell/quality.go`
- Modify: `mygo/internal/ui/nowplaying/nowplaying.go`
- Modify: `mygo/internal/ui/nowplaying/bar.go`
- Modify: `mygo/internal/ui/shell/playerbar.go`
- Modify: `mygo/internal/ui/shell/shell.go`
- Modify: `mygo/internal/ui/pages/pages.go`
- Modify: `mygo/internal/ui/pages/general.go`
- Modify: `mygo/main.go`
- Test: `mygo/internal/ui/shell/quality_test.go`

**Interfaces:**
- Consumes: `model.QualityOption`, `settings.Live` (`StreamQuality`, `SetStreamQuality`, `ResolveQuality`), `online.Content` (`SourceQualities`, `TrackQualities`), `online.Streams.Quality`, `playback.Playback` (`Stream`, `SwitchQuality`), `l10n` formatters & strings (Tasks 1–5)
- Produces:
  - `widget.QualityLook` struct (styling for button across Now Playing vs Player Bar)
  - `widget.QualityMenuState` struct (`Preferred, Actual, Requested, Spec string; FallbackLabel string; Loading, Switching bool; Options []model.QualityOption`)
  - `widget.QualityButton(look QualityLook, state func() QualityMenuState, onOpen func(), onSelect func(id string)) ui.Element`
  - `shell.QualityController` (shared between `playerBar`, `nowplaying.Page`, and `pages.Pages`)
  - Legacy `settings.json["quality"]` one-time migration wired in `main.go` when resolving a source's preferred quality

- [ ] **Step 1: Write failing UI tests in `mygo/internal/ui/shell/quality_test.go`**

Test cases (following existing `shell_test` harness patterns):
1. `TestQualityButtonHiddenForLocalAndFallbackOnError`:
   - Plays a local song → asserts no quality switcher button exists in player bar or Now Playing.
   - Plays an online song from a plugin with manifest `qualities` whose `qualities({ id })` op returns an error → asserts quality button appears in both player bar and Now Playing with short label, clicking opens menu showing the static manifest options cleanly without crashing.
2. `TestQualityMenuShowsDynamicOptionsGroupsAndSwitchesSeamlessly`:
   - Plays an online song from a plugin exporting `qualities({ id })` with grouped tiers (`"音质"` / `"魔法音乐"`), sizes, bitrates, and an unavailable `"VIP"` tier.
   - Opens quality menu in Now Playing (and player bar), verifies header shows active stream spec, group headers appear, unavailable tier is disabled, clicking an available tier calls `SwitchQuality`, updates button short label after `EventOpened`, and persists preference in `Settings`.
3. `TestGeneralSettingsShowsActiveOnlineSourceQuality`:
   - Navigates to Settings → General when an online plugin is active; asserts quality picker row appears and reflects changes made from the player bar (and vice versa).

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd mygo && go test ./internal/ui/shell -run "TestQuality|TestGeneralSettingsShowsActiveOnlineSourceQuality" -v`
Expected: FAIL

- [ ] **Step 3: Implement `widget/quality.go`, `shell/quality.go`, bar integrations, settings row, and `main.go` wiring**

1. In `mygo/internal/ui/widget/quality.go`:
   - `QualityLook`: `MinWidth, MaxWidth, Height, Radius, PadX float32; Box s.Attr; Rest, Hover, Text, Accent s.Color`.
   - `QualityButton`: renders a pill `BarTip(ui.ButtonBase(), tooltip)` showing `ShortLabel` (truncated cleanly with ellipsis when long, dimmed/subtle indicator while `Switching`), attached to `MenuBase` with `ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8, EdgeMargin: 8}` calling `onOpen()` on open.
   - Menu panel (`width: 300`, scrollable `MenuPanel`):
     - Header: title `l10n.AudioQuality()`, right-aligned loading text while `Loading`, subtitle line with `Spec` and `FallbackLabel` when present.
     - Divider + options list: renders section divider + group label whenever `opt.Group` changes; each row shows `opt.Label`, optional compact `opt.Reason` pill, optional muted metadata subtitle (`Description`, `BitDepth`-bit / `SampleRate`, `BitRate`, `Bytes(Size)`), right checkmark on `opt.ID == Preferred` (and subtle dot on `opt.ID == Actual && Actual != Preferred`), disabled when `opt.Unavailable`.
2. In `mygo/internal/ui/shell/quality.go`:
   - `QualityController` holding reactive per-track `options` / `loading` signals, auto-fetching `Content.TrackQualities(track, ...)` when current track changes or menu opens (guarded against stale track callbacks), falling back to localized manifest `SourceQualities` or built-in standard 3 tiers (`standard`, `high`, `lossless`).
   - `Select(source, id string)`: calls `Playback.SwitchQuality(source, id, commit, onResult)` where `commit` persists `Settings.SetStreamQuality(source, id)` and refreshes `Ahead(current, upcoming, playing)`, and `onResult` shows an error toast on failure via `l10n.Why(err, l10n.AudioQualitySwitchFailed())`.
   - `SourceOptions(source string) []model.QualityOption` and `Preferred(source string) string` shared with `pages/general.go`.
3. Wire into `nowplaying/bar.go` (between `widget.Volume` and `n.more`, only when `pb.Current().Get().FromPlugin()`), `shell/playerbar.go` (between `volumeSegment` and `queueSegment`, only when `pb.Current().Get().FromPlugin()`), `pages/general.go` (`playbackChoices`, when active source != `"local"`), and `shell/shell.go`.
4. In `mygo/main.go`:
   - Wire `streams.Quality`: reads `prefs.StreamQuality(src)`; if empty, checks legacy `s := source(src)` → `s.Setting("quality")` (or `plugin.SavedSettings`), migrates once into `prefs.SetStreamQuality(src, legacy)` if non-empty and valid for `s.Info().Qualities`, then resolves via `settings.ResolveQuality(saved, declared)`.

- [ ] **Step 4: Run full host verification suite**

Run:
```bash
cd mygo && gofmt -w . && go vet ./... && go test -race ./... && \
for os in darwin linux windows; do
  for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build . || exit 1
  done
done
```
Expected: ALL PASS (including `architecture_test.go`, `l10n`, `playback`, `online`, `shell`, and all 6 platform builds).

- [ ] **Step 5: Commit**

```bash
git add mygo/
git commit -m "feat(ui): add audio quality switcher to player bars and settings"
```

---

### Task 7: Update `ypm-plugin-kugoulite`

**Files:**
- Modify: `/Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite/plugin.json`
- Modify: `/Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite/index.js`
- Modify: `/Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite/locales/en.json` (if present)
- Test: verify JS syntax & unit test helper in `ypm-plugin-kugoulite` (plus optional live check if node/dev harness exists)

**Interfaces:**
- Implements host protocol from Task 1 (`plugin.json` `qualities`, `export async function qualities({ id })`, `export async function stream({ id, quality })`).

- [ ] **Step 1: Inspect existing tests/locales in `ypm-plugin-kugoulite`**

Run: `ls -la /Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite/dev /Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite/locales`

- [ ] **Step 2: Update `plugin.json` and `locales/`**

- Add `qualities` array (17 tiers, grouped `"音质"` and `"魔法音乐"`, with `shortLabel`, `description`, `"default": true` on `high`).
- Remove redundant `quality` object from `settings` (keep `autoCheckin`, `neteaseFallback`).
- Bump `version` to `"1.4.0"`. Keep `minAppVersion: "3.0.0"`.
- Add English translations for new quality labels/descriptions/reasons in `locales/` if present.

- [ ] **Step 3: Implement `qualities({ id })` and update `stream({ id, quality })` in `index.js`**

- Define `KUGOU_QUALITIES` metadata table + bidirectional map between declared IDs (`standard`, `high`, `lossless`, `hires`, `super`, `viper_*`, `dolby`, `multitrack`, magic tiers) and Kugou API `quality` codes (`128`, `320`, `flac`, `high`, ...).
- Implement `export async function qualities({ id })`:
  - Parse ID via `parseId(id)`.
  - If NetEase fallback track (`neteaseFallbackForHash(t.hash) && neteaseFallbackOn()`): return `standard` & `high` marked available (noting NetEase fallback).
  - Query Kugou resource privilege endpoint (`/v1/get_res_privilege` on `media.store.kugou.com` via `api()` with `relate: 1, resource: [{ type: 'audio', page_id: 0, hash: t.hash, album_id: Number(t.albumId) || 0 }]`), parse `relate_goods` for `filesize`, `bitrate`, `extname`, `privilege`/`level` per tier; mark tiers present in `relate_goods` with exact `size`/`bitRate`/`format` (and `available: false, reason: 'VIP'` if account lacks privilege and isn't VIP, or `available: false, reason: '此歌曲暂无'` for `"音质"` tiers missing from a non-empty `relate_goods`); append `"魔法音乐"` tiers as available.
  - Fall back to returning the static list (all available) on any API/network error or empty `relate_goods`.
- Update `stream({ id, quality })`:
  - Honor passed `quality` directly (stop overriding with `host.setting('quality')`).
  - In `songUrl` / `streamOf`, pass the actual Kugou code `q` that succeeded and map it back to the declared ID (`'128'` → `'standard'`, `'320'` → `'high'`, `'flac'` → `'lossless'`, `'high'` → `'hires'`, others identical) so `AudioStream.quality` reports the exact delivered tier ID.

- [ ] **Step 4: Verify `ypm-plugin-kugoulite` & test against QuickJS host test / node**

Run:
- `node --check /Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite/index.js`
- Verify `plugin.json` parses cleanly with `ParseManifest` (and add a quick node unit test for `qualities` mapping + `stream` quality ID mapping).

- [ ] **Step 5: Commit & push to `origin feat/netease-fill`**

```bash
git -C /Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite add plugin.json index.js locales/
git -C /Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite commit -m "feat: add first-class quality list and per-track qualities query"
git -C /Users/heinesenale/VscodeProjects/ypm-plugin-kugoulite push origin feat/netease-fill
```
(Use the token from `/Users/heinesenale/Desktop/github token` via transient `GIT_ASKPASS` or header without ever printing or storing it in `.git/config`.)

---

### Task 8: Fork & Update `ypm-plugin-netease` (`lymzzyh/ypm-plugin-netease` → `AleHeinesen/ypm-plugin-netease`)

**Files:**
- Clone to: `/Users/heinesenale/VscodeProjects/ypm-plugin-netease`
- Modify: `plugin.json`, `index.js`, `locales/` (if applicable), `test/*`

**Interfaces:**
- Implements host protocol from Task 1 (`plugin.json` `qualities`, `export async function qualities({ id })`, `export async function stream({ id, quality })`).

- [ ] **Step 1: Fork `lymzzyh/ypm-plugin-netease` to `AleHeinesen/ypm-plugin-netease` and clone locally**

- Call GitHub API `POST /repos/lymzzyh/ypm-plugin-netease/forks` using `/Users/heinesenale/Desktop/github token` (without printing the token).
- Clone `https://github.com/AleHeinesen/ypm-plugin-netease.git` into `/Users/heinesenale/VscodeProjects/ypm-plugin-netease` and add `upstream` remote `https://github.com/lymzzyh/ypm-plugin-netease.git`.
- Run existing test suite (`node --test test/*.test.js` or `npm test`) to confirm green baseline.

- [ ] **Step 2: Write failing unit tests for `qualities({ id })` and extended `stream({ id, quality })` in `test/`**

Test cases:
- `qualities({ id })` combines `/api/song/music/detail/get` (`l`, `h`, `sq`, `hr`, `je`, `sk`, `jm`) with `/api/v3/song/detail` `privileges[0]` (`plLevel`, `maxBrLevel`, `fee`, `chargeInfoList`), populating exact `bitRate`, `size`, `sampleRate`, marking missing tiers `available: false` (`reason: "暂无"`) and VIP/SVIP-gated tiers above `plLevel` `available: false` (`reason: "VIP"` / `"SVIP"`).
- `qualities({ id })` falls back to static tiers when API fails.
- `stream({ id, quality })` honors passed `quality` (`jymaster` → `sky` → `jyeffect` → `hires` → `lossless` → `high`/`exhigh` → `standard`) without being overridden by stale `host.setting("quality")`, and normalizes returned `s.level` (`exhigh`/`higher` → `"high"`, etc.).

- [ ] **Step 3: Update `plugin.json` and `index.js`**

- In `plugin.json`:
  - Add `qualities` array (`standard`, `high` (`default: true`), `lossless`, `hires`, `jyeffect`, `sky`, `jymaster`) with localized labels/shortLabels/descriptions.
  - Remove redundant `quality` entry from `settings` (keep `hideLyricTranslation`).
  - Bump `version` to `"1.5.0"`. Keep `minAppVersion: "3.2.0"`.
- In `index.js`:
  - Export `async function qualities({ id: value })` querying `/api/song/music/detail/get` and `/api/v3/song/detail` in parallel with graceful fallback.
  - Update `stream({ id: value, quality = "high" })` with full 7-tier descending fallback chain and normalized `AudioStream.quality`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/heinesenale/VscodeProjects/ypm-plugin-netease && npm test` (or `node --test`)
Expected: PASS

- [ ] **Step 5: Commit & push to `AleHeinesen/ypm-plugin-netease` `main`**

```bash
git -C /Users/heinesenale/VscodeProjects/ypm-plugin-netease add plugin.json index.js locales/ test/
git -C /Users/heinesenale/VscodeProjects/ypm-plugin-netease commit -m "feat: add full NetEase quality tiers and per-track qualities query"
git -C /Users/heinesenale/VscodeProjects/ypm-plugin-netease push origin main
```
(Again using transient token auth, never storing token in `.git/config` or printing it.)

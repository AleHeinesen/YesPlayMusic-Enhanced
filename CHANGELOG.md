# 更新日志

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

## [3.2.27] - 2027-01-01

- 修复原平台无法播放且专辑曲目为空时，播放器可能错过其他平台原唱的问题。自动切源会核对目标专辑中的歌手、版本和时长，遇到多个可能的录音时不会自动选择。 / Fixed a missed fallback when a track was unavailable and its original album listed no songs. The player checks the artist, version and duration against the other service’s album and skips ambiguous matches.
- 修复其他平台仅提供不支持的音质时，播放器仍可能尝试默认音质的问题。 / Fixed an issue where the player could try the default quality when another service offered only unsupported audio options.

## [3.2.26] - 2027-01-01

- 跨平台匹配会核对整张专辑的曲序、歌手和时长，减少工作室署名、日文副标题和不可用重复条目导致的误判。添加到歌单时仍会独立核验。 / Cross-service matching checks track order, artists and durations across albums to reduce false approximate matches caused by studio credits, Japanese subtitles and unavailable duplicates. Playlist edits still require separate verification.
- 原文先显示，缺失的译文可从已确认的同一录音补齐。逐行核对原文和时间，保留已有译文与逐字时间，切歌时取消补全。 / Original lyrics appear immediately. Missing translations can be filled from a verified copy of the same recording when text and timing agree. Existing translations and word timing are preserved, and switching tracks cancels the lookup.

## [3.2.25] - 2026-12-31

- 跨平台查找同一录音时，会结合整张专辑的曲目核对发行日期、分碟编号和歌手署名差异，减少误报的近似匹配。自动添加到歌单时仍会单独核验版本。 / Matching now checks the album track list to account for differences in release dates, disc numbering and artist credits across services. This reduces unnecessary approximate matches while keeping separate checks for playlist additions.
- 修复搜索结果缺少有效专辑信息时可能选错评论区的问题。核验暂时失败时可在评论区重试，重新打开音质菜单也会刷新结果，无需切歌。 / Fixed cases where missing album details could lead to the wrong comment thread. If verification fails temporarily, retry in comments or reopen the quality menu to refresh the result without changing tracks.

## [3.2.24] - 2026-12-31

- 自动最高音质遇到音源降级时，会在有限次数内继续比较同一录音的其他音源，保留实际音质更好的结果。手动选择不变。 / When a service returns lower quality than requested, automatic selection checks more sources for the same recording within a retry limit and keeps the best result. Manual choices stay fixed.
- 修复跨平台匹配暂时失败后需要切歌才能恢复的问题，并区分近似匹配和已确认的录音。 / Cross-service matches can recover from temporary failures without skipping tracks. Approximate matches remain distinct from confirmed recordings.
- 修复切换歌曲、专辑、平台或评论排序时可能显示其他评论的问题。 / Fixed stale comments when switching tracks, albums, services or sort order.

## [3.2.23] - 2026-12-30

- 修复跨平台查找音源时，双语歌名和分开填写的译名无法对应的问题。会结合专辑曲序、时长等信息核对录音，减少不同版本误配。 / Fixed missing sources when one service combines a title and its translation and another lists them separately. Matching checks album order, duration and other details to distinguish recordings.

## [3.2.22] - 2026-12-30

- 修复同一张原声带在不同平台使用不同语言的专辑名时漏掉音源的问题。核对发行日期和其他曲目后，可识别歌名中的重音符号差异和重复出现的中文译注。 / Fixed missing sources when services list the same soundtrack under different languages. Matching now checks release dates and other tracks to account for accents and recurring Chinese translations in song titles.
- 修复酷狗歌单中部分跨平台导入歌曲未被标记为已存在的问题。专辑缓存不完整时会重新获取缺失的页面并核验版本。 / Fixed duplicate detection for imported tracks in Kugou playlists. Missing album pages are fetched again to verify the edition when the cache is incomplete.

## [3.2.21] - 2026-12-30

- 自动选择最高音质或切换备用音源时，某一档取流失败后会尝试其他已匹配的可用选项，保留手动选择和近似匹配限制。 / Automatic quality selection and source fallback now try other eligible options for the same recording when a stream fails. Manual selections stay fixed and approximate matches still require confirmation.
- 预加载和断线重连会复用选源结果，成功后按实际选中的平台和音质读取缓存。 / Preloading and reconnection reuse the selected route and read cached audio for the successful service and quality.

## [3.2.20] - 2026-12-30

- 播放页评论按钮和列表同步显示当前平台的评论总数，切换排序或返回歌曲时复用近期确认的数字。 / The playback comment button and list share the selected service’s total and reuse recent counts when changing sort order or returning to a song.
- 修复楼中楼回复被计入一级评论、旧请求覆盖新数字的问题。 / Fixed replies increasing the top-level count and late responses overwriting newer totals.

## [3.2.19] - 2026-12-30

- 跨平台查找歌曲时，结合发行日期、曲序和同专辑其他曲目核对版本，减少误选片段版、演唱会版和同名原声曲目。 / Cross-service matching now checks release dates, track order and neighboring tracks to avoid confusing excerpts, concert versions and identically named soundtrack cues.
- 最高音质播放会避开无法确认的版本，切换音源后保留近似匹配提示，并复用已核验的匹配结果。 / Automatic quality selection avoids uncertain versions. Approximate matches stay labeled when switching sources, and verified matches are reused.
- 添加到歌单时区分歌曲已存在、无法确认版本和平台需要验证，减少重复查询。 / Playlist menus distinguish duplicates, uncertain versions and service verification requests while reducing repeated lookups.

## [3.2.18] - 2026-12-29

- 设置中可以一次检查并更新所有插件。 / Check for and install updates for all plugins from Settings.
- 酷狗缺少专辑信息时，尝试从匹配的其他平台歌曲补全专辑和封面，并保留专辑入口。 / When Kugou lacks album details, matching tracks on other services can supply artwork, album names and links.
- 改进艺人页面跳转和跨平台匹配缓存，减少重复查找音源。 / Improved artist links and cross-platform match caching to reduce repeated source searches.
- 添加到歌单时更准确地区分同名歌曲的不同版本，重新核验写入结果，并按平台分组显示歌单。 / The playlist menu groups destinations by service, distinguishes releases with identical track titles more reliably and checks that additions were saved.
- 改进网易云歌单加载失败后的重试和 macOS Dock 图标刷新。 / Improved retries for failed NetEase playlist loads and icon refreshes in the macOS Dock.

## [3.2.17] - 2026-12-28

- 跨平台匹配会核对歌名词序、合作歌手、专辑和录音版本。音质菜单会标出近似匹配及原因。 / Cross-platform matching checks title order, featured artists, albums and recording versions. The quality menu explains approximate matches.
- 自动换源时，首选歌曲不可播会继续查找，超时后停止补搜。修复最高音质标记落在不可用选项上的问题。 / Automatic source selection keeps looking when the first match is unavailable and stops searching at the deadline. The highest-quality marker now stays on an available option.
- 音质菜单区分实测文件大小与平台估算值，同档可播音源优先比较实测大小。 / The quality menu distinguishes measured file sizes from catalog estimates. Playback compares measured sizes when playable tiers tie.
- 已含该歌曲的歌单会保留在列表中并置灰，包括歌曲所在的原歌单。添加后会重新读取目标歌单，无法确认时会提示。 / Playlists that already contain a track stay visible but disabled, including the original playlist. After adding a track, the app reads the destination playlist again and warns if it cannot confirm the change.
- 改进应用和插件的缓存与日志清理，保护账号设置及跨平台歌曲关联。 / Improved cleanup of app and plugin caches and logs while preserving account settings and cross-platform track references.

## [3.2.16] - 2026-12-28

- 调整歌单顺序弹窗支持拖动边缘或四角改变大小：列表区随高度伸缩，窗口缩小时自动收回窗口内，再次打开沿用上次的大小，也可用方向键调整。 / The Reorder Playlists dialog can be resized by dragging its edges or corners: the list follows its height, the dialog stays within the window, reopens at the last size, and also resizes with the arrow keys.

## [3.2.15] - 2026-12-28

- 新增跨设备外源歌单占位曲目自动恢复：在一台电脑强行加入酷狗云歌单的其他平台歌曲，换到另一台缺少本地 `externalTracks` 映射的电脑（如 Mac → Windows 或 Windows → Mac）打开时，自动识别云端占位符并通过 `md5(source + ":" + trackId)` 精确哈希校验（及高置信度通用指纹兜底）恢复完整的 `Fallback`、原平台专辑（含 ID）、原平台歌手（含 ID）与封面，并缓存 30 天，彻底解决跨设备歌单信息缺失、歌手不可点及专辑跳转错位的问题。 / Added automatic cross-device recovery for force-added external playlist placeholders: when a cross-source track added on one computer is opened on another machine without local `externalTracks` mappings (e.g. macOS ↔ Windows), the app automatically detects `<md5>|0|0|<sec>` cloud placeholders, verifies exact matches via `md5(source + ":" + trackId)` (with high-confidence fingerprint fallback), restores full `Fallback`, album/artist IDs, and cover art, and caches the result for 30 days.

## [3.2.14] - 2026-12-27

- 修复强行加入其他平台歌单的跨源曲目（带 `Fallback`）专辑与歌手跳转错误及歌手不可点的问题：
  - 统一歌单列表、正在播放页、右下角 `⋯` 菜单与右键菜单的路由源判定（`Links.TrackSource`），专辑与歌手跳转一律走 `Fallback.Source`，目标插件未启用时不再回落到当前歌单音源导致跨平台 ID 撞号。
  - 强行加歌（`AddExternalToPlaylist`）新增传递完整 `artistItems`（含歌手 ID），配合酷狗插件 `v1.4.8` 持久化并强制覆盖占位符元数据。
  - 对歌单和旧播放队列中已存在的历史外源曲目，自动从原平台专辑缓存补全缺失的歌手 ID，无需删歌重加即可恢复歌单歌手可点击与 `⋯`「查看歌手」。
  / Fixed album/artist navigation and unclickable artists for cross-source tracks force-added to another platform's playlist: unified `Links.TrackSource` across playlist rows, Now Playing, and track `⋯` / context menus so album and artist links always route to `Fallback.Source` (never colliding IDs on the host playlist's source); passed `artistItems` (including artist IDs) in `AddExternalToPlaylist` for Kugou plugin `v1.4.8`; and automatically backfilled missing artist IDs for existing playlist and restored queue entries from the fallback source's cached album detail.

## [3.2.13] - 2026-12-27

- 优化网络智能传输（SmartTransport）切源速度：将直连/代理探测超时由 1800ms 降至 800ms，并在遇到 TLS/x509 证书错误时立即快速失败，避免在直连与代理之间重复空等。 / Accelerated SmartTransport source switching by reducing direct/proxy probe timeout from 1800ms to 800ms and failing fast on TLS/x509 certificate validation errors without redundant proxy-vs-direct retries.
- 升级日志与插件缓存统一管理体系：
  - 主程序与插件日志均改为**按日归档、默认保留 3 天、不设单次运行上限**，全部计入应用统一缓存上限（默认 5 GB），并在「设置 → 存储」中新增「插件缓存与日志」「应用日志」的占用统计与独立清理勾选。
  - 新增插件统一缓存目录（`plugin-data/<id>/cache/`）与 `host.cache.{write,read,readText,remove,clear,appendLog}` 接口，将插件临时缓存与日志与账号/设置/导入脚本彻底物理隔离。
  - 每个插件卡片的「设置」弹窗内新增「数据与缓存」区块（不放进 `⋯` 快捷菜单防误触），支持按插件配置缓存上限（默认 200 MB，可随总上限）、一键「清理缓存」（保留登录态与设置）以及带二次确认的「清理用户数据」（重置插件至初始状态）。
  / Unified 3-day daily logging and plugin cache management: removed per-session log caps in favor of daily archiving with 3-day retention counted toward the unified 5 GB cache limit; added `plugin-data/<id>/cache/` and `host.cache.*` APIs separating plugin caches/logs from user credentials and settings; added Storage breakdown/clear checkboxes for Plugin Cache and App Logs, plus a dedicated Data & Cache section inside each plugin's Settings dialog (per-plugin cache limit defaulting to 200 MB, Clear Cache, and Clear User Data with confirmation).

## [3.2.12] - 2026-12-27

- 新增歌单列表云端排序与置顶：在音乐库「创建的歌单」和「收藏的歌单」分组标题栏新增排序按钮，并支持歌单右键「置顶歌单」与「调整歌单顺序」拖拽弹窗，直接同步平台云端顺序（配合酷狗、网易云、林爱乐新版插件生效；酷狗与网易云支持自建与收藏歌单，QQ 音乐支持自建歌单，不支持的分组自动隐藏入口）。 / Added cloud playlist-list reordering and Pin to Top: reorder controls in Library's Created and Collected playlist headers plus right-click "Pin to top" and drag-and-drop reorder dialog that sync directly to each platform's cloud order (with updated Kugou, NetEase, and Multisource plugins; supports both created and collected on Kugou/NetEase and created playlists on QQ Music, hiding the entry where unsupported).
- 升级跨平台曲目匹配引擎（通用歌曲指纹 + 三阶段召回漏斗）：综合歌名核心公共文本块重叠、歌手、专辑、时长与版本标签（原唱 / Inst / Cover / Live 等）计算匹配度，并按「直接搜索 → 专辑曲目表兜底 → 跨语种/边缘短语回退」三级提前终止，显著提升跨平台双语标题与副标题歌曲的无损匹配成功率。 / Upgraded cross-platform track matching with universal track fingerprints and a 3-stage early-stopping recall funnel (direct search → album tracklist lookup → cross-script/edge-phrase fallback) scoring core-title overlap, artist, album, duration, and version qualifiers (Original/Inst/Cover/Live).
- 优化播放队列与曲目定位交互：播放队列右侧新增精简垂直滚动条，并将队列、歌单、专辑、歌手与音乐库歌曲页的「定位当前播放歌曲」按钮统一收进顶部工具栏，不再遮挡右侧歌曲时长。 / Refined playback queue and track-locate UX: added a slim vertical scrollbar to the playback queue and moved all "Locate current track" buttons inline into list headers and toolbars so they no longer overlap track durations.
- 修复插件并发网络请求互相阻塞的问题：将插件外部 HTTP 并发上限提升至 16，并为本机回环地址（`127.0.0.1` / `localhost` / `::1`）拆分独立并发池，避免慢速或卡死的第三方音源饿死插件本地控制台心跳导致误报断连。 / Fixed plugin network starvation by raising the external fetch concurrency cap to 16 and isolating loopback requests (`127.0.0.1` / `localhost` / `::1`) into a dedicated pool so stalled third-party endpoints can no longer starve local plugin consoles.
- 修复 Windows 静默更新与全平台更新后点击「立即重启」关闭但未自动拉起的问题：改用原生 `mygo.App.Relaunch` 并补齐 Windows 静默安装器 `/RELAUNCH=1` 重启路径与诊断日志。 / Fixed Windows silent updates and in-app "Restart Now" closing without relaunching by switching to native `mygo.App.Relaunch` and adding the `/RELAUNCH=1` relaunch path and diagnostic logging to the Windows installer.

## [3.2.11] - 2026-12-27

- 修复正在播放页顶部「喜欢数」与「评论数」在当前平台有音源时仍显示其他平台最高数据的问题：当开启自动择优音质（AutoBest）切换到其他平台更高音质音频流时，不再误判为当前平台无音源，依然优先展示当前平台的喜欢数与评论数；仅在当前平台确实无音源（无版权、强行加入跨平台歌曲、播放时回落到其他平台，或本地歌曲）时才触发全平台择优排序。 / Fixed Now Playing likes and comments stats showing another platform's counts when the current platform actually has audio: switching audio streams to another platform for higher quality via AutoBest is no longer misclassified as a missing source, so the track's own platform stats stay preferred and cross-platform ranking only runs for unavailable, force-added fallback, runtime-fallback, or local tracks.

## [3.2.10] - 2026-12-27

- 优化正在播放页顶部「喜欢数」与「评论数」跨平台展示策略：当当前平台没有音源（如无版权、跨平台补源或当前平台返回 0）时，自动并行查询所有已启用平台，并按「评论数最多 → 点赞/喜欢数最多 → 默认插件排序」择优显示同一平台的统计数字；全平台均为 0 时自动隐藏不显示。 / Improved Now Playing track likes and comments stats fallback: when the current platform has no playable source (unavailable, cross-source fallback, or zero stats), all enabled platforms supporting `trackStats` are queried in parallel and ranked by highest comments, then highest likes, then default plugin order (hiding counts when every platform reports 0).

## [3.2.9] - 2026-12-27

- 评论区全面支持图片与表情显示：歌曲评论、专辑评论以及楼中楼回复均支持展示评论配图（含纯图无文字评论与引用 `[图片]` 占位），单击任意评论缩略图可直接弹出原图比例大图灯箱并支持一键保存。 / Added full comment image and sticker rendering across song comments, album comments, and floor replies (including image-only comments and localized `[Image]` placeholders in quotes), with one-click full-resolution lightbox preview and save.
- 升级插件登录弹窗为多方式交互弹窗：支持平台分组切换、登录方式标签切换、账号/密码/短信验证码表单（含 60 秒自动倒计时与密码显隐）以及自适应桌面宽度的内置官方网页登录窗口（最高 `1080×760`），同时为 `host.crypto` 补齐 `aesCbcEncrypt`、`aesCbcDecrypt` 与 `rsaEncrypt`（配合酷狗、网易云、林爱乐新版插件即支持全部官方登录方式）。 / Upgraded the plugin sign-in dialog to an interactive multi-method modal supporting platform groups, method tabs, form inputs (password visibility toggle + 60s SMS cooldown), and a responsive desktop-width embedded WebView sign-in sheet (up to `1080×760`), plus `aesCbcEncrypt`, `aesCbcDecrypt`, and `rsaEncrypt` on `host.crypto` for full official login parity across Kugou, NetEase, and Multisource plugins.
- 副歌进度条 UI 重设计为「底部极细胶囊光轨」：去掉锯齿竖条，平时以柔和低透明胶囊细轨融入进度条，悬停提亮，磁吸到起点或终点时在对应端亮起柔光圆点。 / Redesigned the chorus timeline indicator as a minimal bottom pill rail: blends softly at rest, brightens on hover, and blooms an adaptive soft-glow dot at the snapped start or end boundary.

## [3.2.8] - 2026-12-26

- 正在播放页顶部栏布局优化：将「喜欢（爱心 + 数量）」从底栏移至顶部评论左侧，「评论」按钮精简为气泡图标 + 数量（去掉文字标签），整体更清爽紧凑。 / Refined the Now Playing top pill bar: moved the Like heart button (+ count) from the bottom bar to the left of Comments, and simplified the Comments tab pill to a speech-bubble icon + count without a text label.
- 移除正在播放队列顶部的搜索框，保持队列界面简洁。 / Removed the inline search input from the Now Playing playback queue to keep the queue header clean.
- 优化 GitHub Actions macOS 打包速度：为 `libmpv` / `ffmpeg` 编译产物增加 `actions/cache@v6` 缓存（按 `mygo/packaging/macos/mpv/**` 哈希自动失效），并将 `macos-arm64` 发版切换至苹果芯片 `macos-15` runner。 / Accelerated GitHub Actions macOS packaging by caching compiled `libmpv` artifacts with `actions/cache@v6` (keyed on `mygo/packaging/macos/mpv/**`) and running `macos-arm64` releases on the Apple Silicon `macos-15` runner.

## [3.2.7] - 2026-12-26

- 正在播放页新增「全屏沉浸模式」：顶部标签栏「播放队列」右侧新增全屏沉浸按钮，点击后自动切回歌词视图、进入系统全屏并立即隐藏上下控制栏，仅保留封面与歌曲/歌词信息；仅当鼠标触碰顶部或底部边缘时同步平滑唤出上下控制栏（屏幕中间移动零误触），离开边缘约 1.2 秒后自动隐藏；按 `ESC` 优先退出全屏（停留在正在播放页），亦可点击顶部退出全屏按钮或按 `F11` 退出。 / Added Immersive Full-Screen mode to Now Playing: a dedicated toggle button to the right of the Queue tab switches to Lyrics, enters OS full screen, and immediately hides top tabs and bottom controls so only the cover and song/lyrics remain; moving in the center never wakes the UI, while touching the top or bottom edge smoothly reveals both bars together (auto-hiding 1.2s after leaving); pressing `ESC` exits full screen first without closing Now Playing.
- 修复 Windows、macOS 与 Linux 更新后点击「立即重启」关闭但未自动拉起的问题：启动时锁定规范可执行路径，重启时由脱离进程组的后台助手（Windows 隐藏 PowerShell / `cmd.exe`，macOS / Linux `Setsid`）等待旧进程彻底退出后再带 `--relaunch` 启动新版，并在新进程单实例锁加入 10 秒重试兜底。 / Fixed an issue on Windows, macOS, and Linux where clicking "Restart Now" after an in-app update closed the app without relaunching: capture the canonical executable path at startup, wait for the exiting PID in a detached helper before launching with `--relaunch`, and retry `RequestSingleInstanceLock` for up to 10s on relaunch.

## [3.2.6] - 2026-12-26

- 进度条交互全面升级：鼠标悬停时间轴预览对应位置的歌词（前奏、间奏或纯音乐自动回退显示时间），鼠标按下/拖动时切换为当前时间戳；往前与往后悬停均提供自适应反色预览区与光标线，点击/拖动改为自然自适应高亮手柄。 / Upgraded timeline interaction: hovering previews the lyric line at that position (falling back to timestamps during intros, interludes, or untimed tracks) while pressing/dragging switches to the scrubbed timestamp; both forward and backward hovers render inverse-contrast preview zones and pointer hairlines, with an adaptive highlight drag handle.
- 副歌时间轴升级为贴底零缝隙微波形 + 起止双端圆点标记，支持副歌起点与终点双端磁吸（悬停高亮放大、点击/拖动精准吸附）。 / Upgraded chorus timeline markers to a flush-bottom micro-waveform framed by start/end anchor dots with dual-end magnetic snapping and adaptive hover/snap highlights.
- 为全应用全部音乐列表页补齐统一列表内搜索（支持歌名/歌手/专辑及中文全拼/拼音首字母、实时命中数与一键清空）：音乐库歌曲、专辑曲目、歌手全部歌曲、个人主页听歌排行与正在播放队列（保留真实队列序号并在筛选时自动禁用误拖拽）。 / Added unified in-list song search (title/artist/album + full Pinyin and initials, live match count, and clear button) across Library Songs, Album Tracks, Artist All Songs, Profile Top Songs, and Now Playing Queue (preserving true queue indices and disabling drag-reorder while filtered).
- 恢复 libmpv 默认 `audio-buffer`（0.2s），修复 Linux 音频电平频谱同步偏移与 `TestLevelsFollowTheSound` 失败，同时保留 64MiB / 30s 流式缓存配置。 / Restored libmpv's default 0.2s `audio-buffer` to keep the audio level meter synchronized on Linux (fixing `TestLevelsFollowTheSound`) while retaining the 64MiB / 30s streaming demuxer cache.

## [3.2.5] - 2026-12-26

- 修复开启系统代理时 GitHub 下载域名（`github.com`、`*.github.com`、`*.githubusercontent.com`）误走直连导致 Windows / macOS 更新与插件下载极慢的问题：有系统代理时优先走代理并在代理不可用时自动回落直连，国内音乐接口继续保持直连优先。 / Fixed slow app updates and plugin downloads when a system proxy is active by preferring the proxy for GitHub hosts (`github.com`, `*.github.com`, `*.githubusercontent.com`) with automatic direct fallback, while keeping domestic music APIs direct-first.
- 主程序「设置 → 关于」更新以及插件安装/更新弹窗新增实时下载进度与网速显示（`正在下载 XX MB / XX MB · X.X MB/s`）。 / Added live download progress and throughput speed display to both the app updater (Settings → About) and the plugin install/update dialog.
- 补齐网络路由、系统代理切换、更新下载、插件安装与自动更新、播放取流回落、歌单编辑/换封面、数据目录迁移及歌单备份等高频场景的诊断日志（脱敏写入 `logs/app.log`）。 / Added structured diagnostic logging (without sensitive tokens) across proxy routing, app/plugin updates, playback stream fallbacks, playlist edits/cover uploads, data directory migration, and playlist backups.

## [3.2.4] - 2026-12-26

- 修复空封面歌单与跨平台强行加歌封面显示问题，支持磁盘缓存首帧直出、歌单打开即后台预拉封面及 250ms 渐进高画质替换。 / Fixed missing playlist covers and accelerated cross-source track cover loading with synchronous disk-cache hydration, playlist prefetching, and progressive 250ms high-resolution upgrades.
- 歌单内搜索支持中文全拼与拼音首字母匹配并显示实时命中数；排序新增「歌手 A-Z / Z-A」与「加入时间」。 / Enhanced in-playlist search with full Pinyin, Pinyin initials, and live match counts; added Artist and Added Time sorting.
- 歌单列表新增网页风格垂直滚动条，支持滑块拖拽、轨道跳转及上下箭头单击/长按滚动。 / Added a web-style interactive vertical scrollbar with draggable thumb, track jumping, and clickable/holdable up/down arrows to playlist track lists.
- 新增歌单新建（空歌单）与统一「编辑歌单」弹窗，支持修改名称、简介、标签及云端上传封面（网易云、酷狗与小林网易云账号）。 / Added empty playlist creation and a unified Edit Playlist dialog supporting name, description, tags, and cloud cover upload (NetEase, Kugou, and Multisource NetEase).
- 歌曲菜单新增「分享」4 渠道：复制歌曲链接、复制分享文案、扫码二维码弹窗、保存高清分享卡片 PNG。 / Added 4-channel track sharing: copy song link, copy share text, scannable QR code dialog, and high-res PNG share card export.
- 新增歌单轻量化自动备份（`歌名 - 歌手 - 专辑`）：每次变更（含删除歌单前完整快照）即时记录，并按可配置间隔定时全量备份，变更与全量备份共用总容量上限自动淘汰最旧文件。 / Added lightweight playlist backups (`Title - Artist - Album`) triggered on every mutation (including full pre-delete snapshots) plus configurable periodic full backups under a shared byte-size cap.
- 统一单一数据与插件目录（配置、插件、插件数据、备份、缓存、日志集中保存），macOS 与 Windows 均支持查看/校验权限后迁移目录；Windows 默认安装至用户可写目录并支持卸载零残留；插件子进程临时目录严格隔离在各自插件数据目录内。 / Consolidated all app data (settings, plugins, plugin data, backups, cache, logs) under a single transparent root with user-configurable migration and write-permission validation on macOS and Windows; Windows installer defaults to a user-writable folder with clean uninstall; plugin subprocesses are strictly contained inside their plugin-data directory.

## [3.2.0] - 未发布 / Unreleased

- 桌面应用从 Flutter 迁移到 Go，使用原生界面工具包 [MyGo](https://github.com/egoist/mygo)。首次启动从 3.0 / 3.1 自动导入设置（含音量和静音）、播放队列、搜索记录、插件及其登录状态，已缓存的歌曲在后台导入。 / The desktop app moves from Flutter to Go using the [MyGo](https://github.com/egoist/mygo) native UI toolkit. On first launch it imports settings (including volume and mute), the play queue, search history, plugins and their sign-ins from 3.0 or 3.1, then imports cached songs in the background.
- 官方 macOS、Windows 版沿用安装包命名和安装位置，可用内置更新器从 3.0 / 3.1 升级；Linux 仍在「设置 → 关于」提示新版本。 / Official macOS and Windows builds keep the package names and install locations and support upgrades from 3.0 and 3.1 through the built-in updaters. Linux continues to show updates in Settings → About.
- macOS 最低要求为 macOS 13，支持 Apple Silicon 和 Intel；macOS 12 上的 3.1 不会收到这次更新。Windows 继续支持 Windows 10 / 11（x64、ARM64）。Linux（x64、ARM64）需要 `libmpv.so.2`（Ubuntu 包名为 `libmpv2`）和 GTK 4.14 或更新版本（Ubuntu 24.04 起），插件网页登录另需 WebKitGTK 6.0。 / macOS now requires version 13 or later on Apple Silicon and Intel. The updater will skip 3.1 installations on macOS 12. Windows 10 and 11 remain supported on x64 and ARM64. Linux builds for x64 and ARM64 require `libmpv.so.2` (`libmpv2` on Ubuntu) and GTK 4.14 or later (Ubuntu 24.04 onward). Plugin web sign-in also requires WebKitGTK 6.0.
- macOS 安装包改用从锁定的上游源码构建的 libmpv 0.42.0，支持 CoreAudio 和 HTTPS。应用附带第三方许可声明，发布资产增加对应的 libmpv 源码归档（含依赖源码和构建脚本）。 / macOS packages now bundle libmpv 0.42.0 built from pinned upstream sources, with CoreAudio and HTTPS support. The app includes third-party notices, and the release assets include a matching libmpv source archive with dependency sources and build scripts. (#2706)
- 音乐库「艺人」改为圆形头像卡片，去除重复艺人并按需加载头像。本地音乐库显示全部歌曲的艺人；插件音乐源只显示已关注的艺人。 / The Library Artists tab uses cards with round portraits, deduplicates artists and loads artwork on demand. It lists artists from all local tracks in the local library and followed artists for plugin sources.
- 插件兼容性：音乐源需提供 `followedArtists` 才会显示「艺人」页签，关注按钮还需 `followArtist`。`library({kind: "artists"})` 已停止使用。 / Plugin compatibility: music sources need `followedArtists` to show the Artists tab and `followArtist` as well for follow buttons. The app no longer calls `library({kind: "artists"})`.
- 本地音乐库可在「设置 → 外观」开启「文件夹」页签，按一级文件夹浏览、播放或随机播放。 / Enable the Folders tab in Settings → Appearance to browse, play or shuffle top-level folders in the local library.
- 「设置 → 歌词」可选择主歌词字体并预览，也可选择独立的歌词插件。歌词插件可通过 `lookupLyrics` 提供 TTML、YRC、QRC、LRC / ELRC 或纯文本。 / Settings → Lyrics offers a main lyric font picker with a preview and a choice of independent lyrics provider. Providers can return TTML, YRC, QRC, LRC / ELRC or plain text through `lookupLyrics`.
- 「设置 → 通用 → 歌词」可选择仅原文、原文与译文（默认）或仅译文，适用于「正在播放」和底部播放栏。仅译文模式下，某行没有译文时显示该行原文。 / Settings → General → Lyrics lets you show the original only, original and translation (default), or translation only in Now Playing and the player bar. In translation-only mode, a line without a translation shows the original. (#2707)
- 歌曲和专辑可根据音乐源提供的内容分级显示 E 标记；「正在播放」的「更多」菜单加入歌曲操作。 / Tracks and albums can show an E badge based on the source's content rating. The Now Playing More menu now includes track actions.
- 不可播放的歌曲会置灰，新建播放队列时会过滤，播放过程中遇到也会跳过。只读音乐源的收藏按钮会提示操作不可用，收藏状态保持原样。 / Unavailable tracks are dimmed, filtered out when building queues and skipped during playback. Like buttons for read-only music sources explain that the action is unavailable and preserve the current state.
- 已开始播放的 HTTP(S) 音频渐进下载若确认响应体被截短并导致提前结束，应用可额外重开一次，从原位置恢复并保留队列及暂停或拖动进度的操作。再次失败会报告错误并停留在该曲目。 / If progressive HTTP(S) audio has started playing and ends early because the response body was confirmed to be truncated, the app can reopen it once, resume from the saved position, and preserve the queue and any pause or seek action. If recovery fails, it reports the error and stays on that track. (#2708)
- 音乐源插件可用 `expiresAt`（Unix 毫秒时间戳）声明 HTTP(S) 播放地址的过期时间。切歌时才打开带期限的地址。开播或跳转前如果地址已过期，应用可使用同一次恢复机会向插件获取新地址和请求头，并从原位置继续。HTTP 状态码本身不会触发续签，已打开的连接和完整缓存可继续播放。 / Source plugins can declare HTTP(S) stream URL expiry using `expiresAt` (Unix time in milliseconds). Time-limited URLs open at track handoff. If a URL has expired before opening or seeking, the app can use the same single recovery attempt to fetch a fresh URL and headers and resume from the saved position. HTTP status codes alone do not trigger renewal. Already-open connections and complete cached files can keep playing. (#2710)
- 音量滚轮每个滚动事件固定调整 5%，触控板仍可连续调节。插件可通过 `playEnded` 获取每次播放结束时的实际收听时长，拖动进度不会计入。 / Volume changes by five percentage points per mouse-wheel event, while touchpad adjustments remain continuous. Plugins can use `playEnded` to receive the final listening time for each play, excluding seeks.
- 新增「显示主窗口」全局快捷键，可在设置中分配；macOS 灵动岛可选择跟随主显示器或优先显示在刘海屏上。 / A global Show Main Window shortcut can be assigned in Settings. On macOS, the Dynamic Island can follow the primary display or prefer a notched display.
- macOS 的 ⌘W 和 Windows / Linux 的 Ctrl+W 与窗口关闭按钮行为一致，遵循后台运行设置；macOS 优先关闭最前方的登录窗口。主窗口会调整到屏幕工作区内，避免标题栏移出屏幕。 / The close shortcut (⌘W on macOS, Ctrl+W on Windows and Linux) behaves like the window close button and honors the background-running setting. On macOS it closes a frontmost sign-in window first. The main window fits the display's work area so the title bar stays reachable.
- Linux 支持系统托盘菜单，可显示窗口和控制播放。Windows 重复启动会唤回已有窗口，安装更新或卸载时会退出安装目录中的应用实例。 / Linux supports a system tray menu for restoring the window and controlling playback. On Windows, a second launch brings back the existing window, and the installer or uninstaller stops the copy running from the installation folder.
- 插件安装菜单整理了本地安装入口，诊断日志以可复制的纯文本显示；应用会按显示大小选用插件提供的封面规格。 / The plugin install menu groups local install options, diagnostics appear as copyable plain text, and the app picks from plugin-provided artwork sizes to suit the display size.
- 插件可请求播放控制权限。经插件声明并由用户单独授权后，插件只能播放或暂停当前曲目。授权默认关闭，撤销后先前排队的请求会失效。 / Plugins can request playback control. A plugin must declare the permission and receive a separate user grant to play or pause the current track. The grant is off by default, and revoking it invalidates queued requests. (#2709)
- 官网补齐 7 种语言，并在下载区提供可复制的 Homebrew、WinGet 和 Flatpak 安装命令。 / The website adds seven languages and provides copyable Homebrew, WinGet and Flatpak commands in the download section.

## [3.1.1] - 2026-12-01

- macOS 播放时 Dock 图标显示当前封面，裁成和应用图标一致的圆角形状；暂停或没有封面时恢复应用图标，可在设置里关闭。 / macOS: the Dock icon shows the current cover while playing, cut into the app-icon shape; pausing or missing artwork restores the app icon, and it can be turned off in Settings.
- 界面和官网新增 8 种语言：印尼语、意大利语、荷兰语、波兰语、葡萄牙语、泰语、土耳其语、越南语。 / 8 new interface and website languages: Indonesian, Italian, Dutch, Polish, Portuguese, Thai, Turkish and Vietnamese.
- 新增 Windows ARM64 安装包和便携包，提供独立自动更新通道。 / New Windows ARM64 installer and portable package with its own update channel.
- 预载扩大到队列后面 3 首的完整音频（正在播放的优先），并为之后 5 首提前准备歌词和封面取色，连续切歌更快。 / Prefetching expanded to full audio for the next 3 queue tracks (the playing track first), plus lyrics and cover colors for the next 5, so rapid skipping is faster.
- 「关闭窗口后继续在后台运行」改为默认开启；之前手动关过的设置保持不变。 / "Keep running after closing window" is now on by default; existing users who turned it off keep it off.
- macOS 用 macOS SDK 27 构建，采用新版系统窗口样式。 / macOS builds now link against macOS SDK 27 and use the new system window appearance.
- 侧边栏图标改为半透明，在专辑页能透出底下的封面颜色。 / Sidebar navigation icons are translucent and pick up the cover color underneath on album pages.
- 评论区收窄到 570，评论数在拥挤时省略，「写评论」按钮始终对齐内容右缘。 / Comments narrow to 570; the count ellipsizes when tight and the Write Comment button always aligns with the content's right edge.
- 修复菜单里用真实鼠标点击条目没有反应的问题。 / Fixed menu rows not responding to real mouse clicks.
- 修复换歌时系统「正在播放」短暂保留上一张封面的问题。 / Fixed Now Playing briefly keeping the previous cover after a track change.
- 修复本地艺人名里不带空格的斜杠被错误拆分的问题。 / Fixed slashes without spaces in local artist names being split incorrectly.
- 修复非中文官网使用中文字体和标题间距的问题。 / Fixed non-Chinese landing pages falling back to Chinese fonts and heading spacing.

## [3.1.0] - 2026-12-01

- 无缝播放：本地或已缓存到本地的歌曲在结尾前提前接上下一首，换曲不再有间隙。 / Gapless playback: local or fully cached tracks hand off to the next one before they end.
- 音量均衡（ReplayGain）：关闭 / 按单曲 / 按专辑 / 智能四档，需要文件里的 ReplayGain 标签或插件提供的响度信息。 / Volume normalization (ReplayGain): Off, Per Track, Per Album or Smart, using file tags or plugin-provided loudness info.
- 睡眠定时：正在播放页「更多」菜单里设置时长或「播完当前这首」，结束前 20 秒淡出。 / Sleep timer in the Now Playing "more" menu, with "after current track" and a 20-second fade out.
- 均衡器：设置里的 10 段均衡器，带预设，实时生效。 / 10-band equalizer in Settings with presets, applied live.
- 单曲循环：循环按钮按 关闭 → 列表循环 → 单曲循环 切换。 / Repeat-one: the repeat button cycles Off → All → One.
- 灵动岛（macOS）：刘海处显示正在播放和实时频谱，悬停展开控制，可在设置里关闭；播放条改为跟随音乐跳动的六段实时频谱。 / Dynamic Island (macOS): shows what's playing around the notch with a live spectrum, hover to expand; playing bars are now a real six-band live spectrum.
- 自定义快捷键：应用内和全局快捷键都可以重映射，带冲突检测，三个平台都支持全局快捷键。 / Customizable in-app and global shortcuts with conflict detection; global shortcuts work on all three platforms.
- 换歌时发送系统通知（带封面、歌名、艺人），默认开启，可在设置里关闭。 / System notification with artwork on track change, on by default, can be disabled in Settings.
- 歌单管理：重命名、删除可编辑歌单，拖拽调整歌单内顺序；歌单、艺人、专辑卡片新增右键菜单；插件歌单可以收藏 / 取消收藏。 / Playlist management: rename and delete editable playlists, drag to reorder, context menus on playlist/artist/album cards, and saving/unsaving plugin playlists.
- 搜索框输入时显示搜索建议；不支持的搜索分类不再显示；音乐库歌曲可按添加时间、标题、艺人、专辑排序及倒序，中文按拼音排列；返回时恢复滚动位置；音乐库默认页面可在设置里选择。 / Search suggestions as you type; unsupported categories hidden; library songs sort by added time, title, artist or album in both directions with pinyin ordering; scroll positions restored on navigation; configurable default library page.
- 缓存管理：设置缓存上限（或不限）、按类别清理（图片 / 音频 / API / 封面取色），Windows 可更换缓存文件夹。 / Cache management: cache limit (or unlimited), per-category clearing (images / audio / API / cover colors), custom cache folder on Windows.
- 记住窗口位置和大小，完全退出后重新打开也会恢复（最大化、全屏、最小化时不会覆盖）。上次所在的显示器拔掉了、分辨率变小或者窗口跑到屏幕外时，自动挪回主屏并缩到放得下。 / Remember the window's position and size across restarts (maximized, full-screen and minimized states don't overwrite it). If its monitor is gone, the resolution shrank or the window ended up off-screen, it moves back onto the primary monitor and shrinks to fit.
- 支持 Intel Mac，提供独立安装包和自动更新。 / Support Intel Macs with a separate installer and automatic updates.
- 新增 Linux ARM64 安装包。 / New Linux ARM64 package.
- Windows：系统媒体控制（SMTC）和媒体键、任务栏缩略图播放按钮、托盘图标菜单、自定义标题栏；「关闭窗口后继续在后台运行」修复并覆盖三个平台（macOS 从 Dock 唤回，Windows 收进托盘，Linux 最小化）。 / Windows: system media controls (SMTC) and media keys, taskbar thumbnail buttons, tray icon menu, custom title bar; "keep running after closing window" fixed on all three platforms.
- Linux：MPRIS 媒体会话（元数据、封面、进度、控制）。 / Linux: MPRIS media session with metadata, artwork, position and controls.
- 听歌上报：插件可以导出 `nowPlaying` 和 `scrobble`，接入 ListenBrainz、Last.fm 这类听歌记录服务。不管歌来自本地还是哪个插件都会上报，规则沿用 Last.fm（听够一半或 4 分钟）。见 [插件开发指南](https://github.com/qier222/YesPlayMusic/blob/main/docs/plugins.md#听歌上报)。 / Scrobbling: plugins can export `nowPlaying` and `scrobble` for any track, following Last.fm's rule (half the track or 4 minutes).
- 官方插件新增 Last.fm（API key 需要 Last.fm Pro 订阅）、ListenBrainz（免费，支持 Koito、Maloja 等自建服务）、Discord（在个人资料上显示正在听的歌）和 WebDAV（播放 NAS、Nextcloud、OpenList / AList 上的音乐）。 / New official plugins: Last.fm (API key requires Last.fm Pro), ListenBrainz (free, supports self-hosted Koito/Maloja), Discord (Rich Presence) and WebDAV (NAS, Nextcloud, OpenList / AList).
- 插件：网页登录支持 Windows（WebView2）和 Linux（WebKitGTK）；每个插件可单独开关自动更新、手动检查更新；支持从本地 .zip 安装和从源目录重新同步；设置弹窗新增「测试连接」（插件导出 `testConnection` 时显示）。 / Plugins: web sign-in on Windows (WebView2) and Linux (WebKitGTK); per-plugin auto-update toggle and manual update check; install from local .zip and re-sync from source folder; Test Connection button in plugin settings.
- 插件 API：导出 `playback` 接收播放状态；新增 `host.ipc`、`host.pid`、`host.files`（存文件并用 `file://` 地址作封面或播放地址）、`host.ui.toast` / `host.ui.dialog`、`host.cache.invalidate()`、只读的播放和歌词桥接 API，以及每个插件的诊断日志。 / Plugin APIs: `playback` events, `host.ipc`, `host.pid`, `host.files`, `host.ui.toast` / `host.ui.dialog`, `host.cache.invalidate()`, read-only player/lyrics bridge APIs, and per-plugin diagnostics logs.
- 修复插件的 `played` 从来没被调用的问题：现在一首歌听够了（同上的规则）会告诉它所属的插件，Jellyfin 等插件的播放记录上报开始生效。 / Fixed plugin `played` never being called: playback-reporting plugins like Jellyfin now work.
- 修复 Linux 在 NVIDIA 等无法使用 glBlitFramebuffer 的驱动上把窗口内容画到左下角的问题，以及 Wayland 多显示器缩放比例不同时在屏幕间拖动窗口后界面异常放大或缩小的问题；并规避 libmpv 在 Lua 线程里的偶发崩溃（上游修复前的临时措施）。 / Fix Linux rendering toward the lower-left on NVIDIA drivers and Wayland multi-monitor scaling glitches; work around occasional libmpv crashes in Lua threads until the upstream fix lands.
- 歌词修复一批：UTF-16 / 大写 .LRC 文件、时间戳解析、`[offset:]` 标签、逐字歌词行首文字、翻译对位、重扫后即时刷新；同名 .lrc 不再被当成字幕加载。 / Lyrics fixes: UTF-16 / uppercase .LRC files, timestamp parsing, `[offset:]` tags, enhanced LRC line starts, translation matching, refresh after rescan; same-name .lrc no longer loaded as subtitles.
- 本地音乐修复一批：无专辑标签的歌曲不再消失、分碟文件夹正确归组、MP3 艺人归属和时长、换封面后缓存更新；本地扫描显示进度、可取消，卡住的网络盘超时跳过。 / Local music fixes: tracks without album tags, disc subfolder grouping, MP3 artist credits and durations, artwork cache refresh; scanning shows progress, can be cancelled, and skips hung network drives.
- 播放修复一批：重启后恢复随机播放前的原始队列、暂停时按「上一首」恢复播放、均衡器滚轮不再连带滚动设置页、Windows 媒体控制正确同步单曲循环。 / Playback fixes: original queue order restored after relaunch, Previous while paused resumes, equalizer wheel no longer scrolls the page, Windows media controls sync repeat-one.
- 其他细节修复若干：快速导航不再出现重复页面、封面颜色加载前不再闪红、长翻译文字不再溢出、窄窗口下设置项不再被挤没、插件更新后图标立即刷新。 / Many smaller fixes: no duplicate pages on rapid navigation, no red flash before cover colors load, no overflowing translations, settings fit narrow windows, plugin icons refresh after updates.
- 性能：大曲库滚动流畅（卡片按需构建、封面按显示尺寸解码）；本地曲库索引持久化、启动即用、增量重扫；长歌词虚拟化；艺人云布局提速数百倍；播放时后台开销降低（频谱共享计算、状态异步落盘、遮住的内容停止绘制）。 / Performance: large libraries scroll smoothly (on-demand cards, display-size decoding); persistent local library index with instant startup and incremental rescans; virtualized long lyrics; artist cloud layout hundreds of times faster; less background overhead while playing.
- 界面改进：正在播放封面改为卡牌式切换动画、背景平滑渐变；列表边缘动态渐隐；主题色和迷你播放器歌词设置重启后保留；启动时不再先闪本地曲库；macOS 中文粗体修正；数字和存储大小按界面语言格式化；繁体中文改用台湾惯用说法。 / UI improvements: card-deck cover transitions with smooth background fades, dynamic scroll edge fades, accent color and mini-player lyric settings persist, no local-library flash on startup, corrected macOS CJK font weights, locale-formatted numbers, Taiwan wording in Traditional Chinese.

## [3.0.0] - 2026-11-24

YesPlayMusic 用 Flutter 重写的第一个版本。

- 支持 macOS（Apple Silicon）、Windows 和 Linux。
- 本地音乐：扫描音乐文件夹，读取标签、封面和歌词。
- 插件：在线音乐源由插件提供，插件在沙箱里运行，能访问哪些网站、能不能启动本机程序都要事先声明。见 [插件开发指南](https://github.com/qier222/YesPlayMusic/blob/main/docs/plugins.md)。
- 插件安装：设置 → 插件 里一键安装官方插件（Jellyfin、Emby、Plex、Subsonic），也可以粘贴 GitHub 仓库、Release 或 .zip 链接安装，或者从本地文件夹安装。
- 插件出错停掉时自动重启一次，还不行就在设置页显示原因。
- 首页、发现页、搜索、专辑、歌手、歌单、评论，由当前音乐源提供。
- 个人主页：账号资料、听歌排行、最常听的艺人和自己创建的歌单（需要插件支持）。
- 音乐库：歌曲、专辑（唱片架）、歌单、艺人（气泡），以及 Coverflow 浏览（专辑、艺人、歌曲）。
- 正在播放：逐行歌词和翻译、播放队列、相似歌曲。
- 预载下一首的播放地址和歌词；听过的在线歌曲缓存到本地，再听不用重新下载。
- 界面语言：简体中文、繁体中文、English、日本語、한국어、Deutsch、Français、Español、Русский。
- 系统「正在播放」和媒体键（macOS），跟随系统代理。
- 键盘快捷键。
- 无障碍：屏幕阅读器能读出按钮、开关和选中状态。
- 自动更新：macOS 和 Windows 自动检查更新、一键安装，Linux 在设置里提示新版本。
- AI 助手（MCP）：让 Claude、Cursor 等 AI Agent 帮你搜歌、播放、管理队列和歌单，在 设置 → MCP 里开启。
- 日志写进本地文件，设置 → 关于 里可以打开。
- 匿名使用统计，可以在 设置 → 关于 里关闭。

[Unreleased]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.27...HEAD
[3.2.27]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.26...v3.2.27
[3.2.26]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.25...v3.2.26
[3.2.25]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.24...v3.2.25
[3.2.24]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.23...v3.2.24
[3.2.23]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.22...v3.2.23
[3.2.22]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.21...v3.2.22
[3.2.21]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.20...v3.2.21
[3.2.20]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.19...v3.2.20
[3.2.19]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.18...v3.2.19
[3.2.18]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.17...v3.2.18
[3.2.17]: https://github.com/AleHeinesen/YesPlayMusic-Enhanced/compare/v3.2.16...v3.2.17
[3.2.0]: https://github.com/qier222/YesPlayMusic/compare/v3.1.1...v3.2.0
[3.1.1]: https://github.com/qier222/YesPlayMusic/compare/v3.1.0...v3.1.1
[3.1.0]: https://github.com/qier222/YesPlayMusic/compare/v3.0.0...v3.1.0
[3.0.0]: https://github.com/qier222/YesPlayMusic/releases/tag/v3.0.0

<div align="center">

# YesPlayMusic Enhanced

**基于 [YesPlayMusic](https://github.com/qier222/YesPlayMusic) 深度增强的社区桌面音乐播放器**

支持 macOS、Windows 与 Linux · 跨源自动最高音质 · 多平台评论与简介 · 副歌波形进度条 · 每日自动同步上游更新

[![Release](https://img.shields.io/github/v/release/AleHeinesen/YesPlayMusic-Enhanced?style=flat-square&color=D6B0FA)](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest)
[![Sync](https://img.shields.io/github/actions/workflow/status/AleHeinesen/YesPlayMusic-Enhanced/upstream-sync.yml?branch=main&style=flat-square&label=Upstream%20Sync)](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/actions/workflows/upstream-sync.yml)
[![License](https://img.shields.io/badge/license-GPL--3.0-8FE3C0?style=flat-square)](./LICENSE)

[English](README.md) | 简体中文

[增强功能](#相对原版新增与优化) · [下载安装](#下载与安装) · [配套增强插件](#配套增强插件强烈推荐) · [自动更新机制](#自动更新与上游同步) · [从源码构建](#从源码构建) · [反馈与致谢](#反馈与开源致谢)

</div>

> **项目说明**：本项目是基于 [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic)（Go / [MyGo](https://github.com/egoist/mygo) 3.2+ 架构，GPL-3.0 协议）持续演进的个人增强衍生版。保留了原版克制美观的界面与数据目录兼容性（原版用户可直接安装覆盖并继承本地配置），同时针对多音源日常听歌体验做了大量深度优化。

---

## 相对原版新增与优化

### 1. 跨平台音质与高码率流畅播放
- **播放栏一键音质切换**：在底栏与正在播放页新增音质按钮与弹出面板，展示所有已启用音源的可用原始音质档位、格式、码率与文件大小。
- **跨平台自动最高音质**：开启「自动最高音质」后，自动汇总所有已启用插件的原始无损/高解析度档位（过滤平台 AI 修复与魔法音效档位），优先选择非近似匹配源的最高音质，同档按文件体积与当前源优先择优。
- **无感热切音质与回滚**：播放中途切换音质自动无缝续播，失败时安全回滚到原音质不中断。
- **高码率流畅缓冲**：内置单连接 / 多段并发缓存代理与优化后的 `libmpv` 缓冲参数，显著改善无损 FLAC / Hi-Res 卡顿问题。

### 2. 多源聚合搜索与无版权兜底
- **全音源聚合搜索**：搜歌时自动汇总全部已启用音源结果并清晰标注来源平台，包含无版权/灰显占位曲目，方便直接浏览或收藏。
- **无版权歌曲自动换源播放**：灰显曲目不再锁死不可点，只要任一其他已启用音源有可播资源，点击即自动跨源匹配播放。
- **跨源加入歌单**：右键「添加到歌单」按音乐源分组归类，支持跨源向已声明兼容的歌单占位加歌，并自动保留原源封面与播放委托。
- **智能跨源匹配算法**：集成歌名清洗、词块集合匹配、假名罗马音转换、版本限定词守卫（如 Live / Inst / Remix 隔离）与 Top-3 回退，并在低置信度匹配时提供醒目提示。

### 3. 评论区、简介与曲库信息增强
- **多平台评论聚合**：歌曲与专辑评论均支持在不同音乐源间自由切换（固定显示全部平台标签，无内容时明确提示）；支持推荐/热门/最新排序、精彩评论分区与楼中楼回复展示。
- **专辑与歌手跨平台简介**：专辑页与歌手页新增简介入口，支持切换查看不同平台来源的介绍文本。
- **可复制曲目信息与统计**：歌曲标题、歌手名、专辑名均支持选中复制；正在播放页展示歌曲点赞数、评论数与可点击跳转的专辑链接。
- **歌手主页增强**：支持展开完整专辑网格，并提供独立的「全部歌曲」分页视图（支持按热度 / 最新时间排序）。

### 4. 播放页与界面交互打磨
- **副歌波形进度条与悬停歌词预览**：进度条贴底展示副歌微波形与起止双端圆点并支持双端磁吸；鼠标悬停预览对应位置歌词、按下/拖动切换时间戳，前后悬停均具备自适应反色预览区与光标线。
- **全屏沉浸模式**：点击正在播放页顶部「播放队列」右侧的全屏按钮，自动切回歌词并进入系统全屏、立即隐藏上下控制栏，仅保留封面与歌曲/歌词信息；仅鼠标触碰顶部或底部边缘时同步唤出上下 UI，按 `ESC` 优先退出全屏。
- **封面排版与原图保存**：正在播放页支持在「经典倾斜 / 完整展示」两种封面排版间切换；长按封面可打开高清原图灯箱并一键保存到本地。
- **统一播放模式弹出菜单**：将随机与循环按钮合并为单一播放模式按钮，点击直选「列表循环 / 单曲循环 / 随机播放」。
- **完整带编号播放队列**：队列面板展示包含已播放曲目在内的完整上下文队列并标注序号；按「上一首」直接切回上一曲。
- **导航记忆与正在播放定位**：侧边栏 4 个主分区各自记住上次浏览位置（不把独立歌手/专辑页混入分区记忆）；进入正在播放的歌单/专辑自动滚动到当前曲目，并附带悬浮定位按钮。
- **全列表内搜索、排序、滚动条与完整歌单编辑**：歌单、文件夹、音乐库歌曲、专辑曲目、歌手全部歌曲、个人主页听歌排行与正在播放队列均支持按曲名/歌手/专辑及中文全拼/拼音首字母搜索并显示实时命中数；歌单支持默认 / 标题 / 歌手 / 专辑 / 加入时间排序，配备网页风格可拖拽垂直滚动条（带上下步进/长按箭头），支持新建空歌单及修改名称、简介、标签与云端上传封面。
- **歌曲 4 渠道分享**：歌曲菜单支持复制官方直链、复制分享文案、弹出扫码二维码、生成并保存高清分享卡片 PNG。
- **封面高清化与极速跨源补图**：多平台 CDN 封面自动按清晰度升级，补齐空封面歌单与跨平台强行加歌封面，并支持磁盘缓存首帧直出、歌单打开即后台预拉与 250ms 渐进高画质替换。

### 5. 歌单轻量化备份、单一数据目录、隐私与内置更新
- **歌单轻量化自动备份**：以纯文本 `歌名 - 歌手 - 专辑` 格式记录每次歌单变更（删除歌单前自动先抓取完整曲目快照），并支持按可配置间隔定时全量歌单备份；变更记录与定时快照共用总容量上限，超出自动淘汰最旧文件。
- **透明单一数据目录与插件严格隔离**：配置、插件、插件数据、歌单备份、缓存与日志统一收敛在同一个可见目录下，macOS 与 Windows 均可在设置中查看、打开或经写权限校验后迁移目录；Windows 默认安装至用户可写路径并支持卸载零残留；插件子进程工作/临时目录严格限制在各自插件数据目录内。
- **播放上报开关**：配合增强插件可自由关闭播放记录上报，避免第三方听歌干扰官方客户端推荐算法。
- **零依赖内置更新器与智能代理路由**：无需安装 `git` 或 `go`，应用内更新与插件安装/更新均支持实时下载进度与网速显示；检测到系统代理时自动对 GitHub 下载域名优先走代理（代理失效自动回落直连），国内音乐平台继续保持直连优先；支持 GitHub API 限流 302 兜底与高频关键环节诊断日志（写入 `logs/app.log`）。

---

## 下载与安装

前往 [Releases](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest) 下载对应平台安装包：

| 平台 | 文件 | 说明 |
| :--- | :--- | :--- |
| **macOS 13+（Apple Silicon）** | `YesPlayMusic-<版本>-macos.dmg` | M 系列芯片；未签名版本首次打开若提示已损坏，请见下方命令 |
| **macOS 13+（Intel）** | `YesPlayMusic-<版本>-macos-x64.dmg` | Intel 芯片专用安装包 |
| **Windows 10/11 (x64)** | `-windows-x64-setup.exe` 或 `-portable.zip` | 无商业代码签名，SmartScreen 提示时点「更多信息 → 仍要运行」 |
| **Windows 10/11 (ARM64)** | `-windows-arm64-setup.exe` 或 `-portable.zip` | Windows on ARM 架构 |
| **Linux (x64 / ARM64)** | `-linux-x64.tar.gz` / `-linux-arm64.tar.gz` | 需系统安装 `libmpv2` 与 GTK 4.14+（网页登录另需 `libwebkitgtk-6.0-4`） |

### macOS 首次打开提示「已损坏 / 无法验证开发者」
社区版没有购买苹果开发者付费签名，拖入「应用程序」后在终端执行一次即可正常打开：
```zsh
xattr -cr /Applications/YesPlayMusic.app
```

---

## 配套增强插件（强烈推荐）

主程序本身**不内置任何在线音乐服务**，所有在线能力均由插件在沙箱内提供。为了让**多源音质切换、副歌波形、多平台评论/楼中楼、专辑/歌手简介、无版权跨源加歌、播放上报开关、高清封面**等全部增强能力完整生效，强烈建议配套安装以下 3 个同步增强版插件：

打开应用 → **设置 → 插件 → 安装插件**，直接粘贴对应仓库地址即可一键安装（支持应用内自动检查更新）：

| 插件 | 安装地址（直接粘贴） | 基于上游与增强亮点 |
| :--- | :--- | :--- |
| **酷狗音乐 Lite（增强版）** | `github.com/AleHeinesen/ypm-plugin-kugoulite-enhanced` | 基于 `lanyi233/ypm-plugin-kugoulite`；补齐原始四档音质、`appid=1005` 版权复核、副歌高潮点、楼中楼评论与专辑评论、专辑/歌手简介、高清原图与空封面歌单补图、歌单信息编辑与云端上传封面、跨源占位加歌、上报开关（无版权曲目统一由主程序全平台自动补源） |
| **网易云音乐（增强版）** | `github.com/AleHeinesen/ypm-plugin-netease-enhanced` | 基于 `lymzzyh/ypm-plugin-netease`；补齐原始四档音质查询、副歌点、v2 精彩评论/楼中楼/专辑评论、歌曲点赞与评论数、专辑/歌手简介、歌手全部歌曲分页与排序、歌单信息编辑与 NOS 云端上传封面、跨源加歌、上报开关 |
| **小林的音源扩展（增强版）** | `github.com/AleHeinesen/ypm-plugin-lingaiyuelx-enhanced` | 基于 `Linmord/ypm-plugin-lingaiyuelx`；双平台（QQ + 网易云）+ 洛雪回落，补齐完整四档原始音质展示与洛雪 Hi-Res 保留、副歌点、歌单编辑与网易云云端上传封面、控制台目录严格隔离、跨源加歌、评论/简介/歌手全部歌曲与上报开关对齐 |

> 同样完全兼容原版官方插件（Emby / Jellyfin / Plex / Subsonic / WebDAV / Last.fm / ListenBrainz / Discord）以及 GitHub [`yesplaymusic-plugin`](https://github.com/topics/yesplaymusic-plugin) 生态中的其他插件。

---

## 自动更新与上游同步

- **云端自动同步**：本项目通过 GitHub Actions 每天定时将上游 `qier222/YesPlayMusic` 的新提交自动 rebase 并校验测试；无冲突时自动构建全平台安装包并发布新 Release，有冲突则中止发版并自动建 Issue 人工处理。
- **客户端一键更新**：打开应用内「设置 → 关于」可随时检查并一键安装新版，普通用户电脑无需安装任何开发工具（支持 macOS / Windows / Linux，且自带 GitHub API 限流兜底）。

---

## 从源码构建

需要 Go 1.27.3+ 以及运行时 `libmpv`（macOS：`brew install mpv`；Linux：`libmpv2`；Windows：将 `libmpv-2.dll` 置于可执行文件同目录）：

```sh
git clone https://github.com/AleHeinesen/YesPlayMusic-Enhanced.git
cd YesPlayMusic-Enhanced/mygo
go run .
go test -race ./...
```

更多开发与架构说明见 [mygo/README.md](mygo/README.md) 与 [插件开发指南](docs/plugins.zh-CN.md)。

---

## 反馈与开源致谢

- **Bug 反馈与功能建议**：欢迎直接提交 [Issue](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/issues/new/choose)（如果是某个音源插件自身接口问题，也可到对应插件仓库提 Issue）。
- **开源协议**：遵循原项目 **[GPL-3.0](LICENSE)** 协议开源。第三方组件声明见 [THIRD_PARTY_NOTICES.zh-CN.md](THIRD_PARTY_NOTICES.zh-CN.md)。
- **特别致谢**：衷心感谢 [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic) 打造的优秀开源播放器，以及 [lanyi233](https://github.com/lanyi233/ypm-plugin-kugoulite)、[lymzzyh](https://github.com/lymzzyh/ypm-plugin-netease)、[Linmord](https://github.com/Linmord/ypm-plugin-lingaiyuelx) 等社区插件作者的贡献。

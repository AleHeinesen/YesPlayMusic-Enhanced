<div align="center">

# YesPlayMusic Enhanced

**基于 [YesPlayMusic](https://github.com/qier222/YesPlayMusic) 打造的跨平台多源桌面音乐播放器**

macOS / Windows / Linux · 跨平台自动最高音质 · 无版权自动跨源播放 · 跨平台评论互通 · 沉浸式播放体验

[![Release](https://img.shields.io/github/v/release/AleHeinesen/YesPlayMusic-Enhanced?style=flat-square&color=D6B0FA)](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest)
[![License](https://img.shields.io/badge/license-GPL--3.0-8FE3C0?style=flat-square)](./LICENSE)

[English](README.md) | 简体中文

[核心增强](#核心增强) · [下载与安装](#下载与安装) · [配套增强插件](#配套增强插件) · [反馈与致谢](#反馈与致谢)

</div>

> **说明**：基于 [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic)（GPL-3.0）持续演进的社区增强版，保留原版克制美观的界面并无缝继承本地配置，专注解决多平台听歌的音质、版权割裂与歌单管理痛点。

---

## 核心增强

- **跨平台自动最高音质**：自动汇总所有已装音源的原始无损与 Hi-Res 档位（过滤平台 AI 修复与魔法音效），跨平台择优播放最高音质，且支持播放中途无缝热切音质。
- **全平台聚合搜索 & 无版权自动跨源代播**：一次搜全所有已装音乐源；灰显/无版权曲目点击即自动从其他有版权平台无缝接管播放，并支持跨平台将歌曲收入同一个自建歌单（自动隔离 Live / Remix / 伴奏等版本，避免串歌）。
- **跨平台评论与资料互通**：播放任意平台的无损音源时，均可一键切换查看其他平台的歌曲与专辑评论（含楼中楼与评论配图），以及跨平台专辑与歌手简介。
- **沉浸式播放体验**：全屏沉浸模式仅留封面与歌词，鼠标触碰屏幕上下边缘平滑唤出控制栏；进度条底部以极细胶囊光轨标出副歌区间，支持悬停预览歌词与副歌起止磁吸。
- **歌单自动防丢备份**：歌单每次变动（含删除前完整留档）自动生成纯文本轻量备份，并支持定时全量备份与容量上限自动清理，跨平台维护歌单不怕丢失。
- **单一数据目录 & 隐私可控**：配置、插件、缓存与备份全部收敛在同一可见目录，支持随时迁移且卸载零残留；配合插件可关闭播放记录上报，不干扰官方推荐算法。

---

## 下载与安装

前往 [Releases](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest) 下载对应安装包：

| 平台 | 文件 | 说明 |
| :--- | :--- | :--- |
| **macOS 13+（Apple Silicon）** | `YesPlayMusic-<版本>-macos.dmg` | M 系列芯片；首次打开若提示已损坏见下方命令 |
| **macOS 13+（Intel）** | `YesPlayMusic-<版本>-macos-x64.dmg` | Intel 芯片 |
| **Windows 10/11 (x64)** | `-windows-x64-setup.exe` 或 `-portable.zip` | SmartScreen 提示时点「更多信息 → 仍要运行」 |
| **Windows 10/11 (ARM64)** | `-windows-arm64-setup.exe` 或 `-portable.zip` | Windows on ARM |
| **Linux (x64 / ARM64)** | `-linux-x64.tar.gz` / `-linux-arm64.tar.gz` | 需系统安装 `libmpv2` 与 GTK 4.14+（网页登录另需 `libwebkitgtk-6.0-4`） |

### macOS 首次打开提示「已损坏 / 无法验证开发者」
拖入「应用程序」后在终端执行一次即可正常打开：
```zsh
xattr -cr /Applications/YesPlayMusic.app
```

---

## 配套增强插件

主程序本身**不内置任何在线音乐服务**。打开应用 → **设置 → 插件 → 安装插件**，粘贴下方仓库地址即可一键安装：

| 插件 | 安装地址（直接粘贴） | 核心增强 |
| :--- | :--- | :--- |
| **酷狗音乐 Lite（增强版）** | `github.com/AleHeinesen/ypm-plugin-kugoulite-enhanced` | 原始四档无损/Hi-Res 音质探测（过滤魔法/AI 音效、恢复概念版误判曲目）、跨平台加入酷狗歌单、副歌与评论/简介补全、播放上报开关 |
| **网易云音乐（增强版）** | `github.com/AleHeinesen/ypm-plugin-netease-enhanced` | 原始四档无损/Hi-Res 音质探测（过滤 AI 修复音效）、跨平台加歌、副歌与完整评论/简介数据补全、播放上报开关 |
| **小林的音源扩展（增强版）** | `github.com/AleHeinesen/ypm-plugin-lingaiyuelx-enhanced` | 网易云 + QQ 双平台融合与洛雪 Hi-Res 无损回落、统一原始四档音质探测、跨平台加歌、双平台副歌与评论/简介补全、播放上报开关 |

> 同样兼容原版官方插件（Emby / Jellyfin / Plex / Subsonic / WebDAV / Last.fm / ListenBrainz / Discord）及 GitHub [`yesplaymusic-plugin`](https://github.com/topics/yesplaymusic-plugin) 生态插件。

---

## 反馈与致谢

- **问题反馈与建议**：欢迎提交 [Issue](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/issues/new/choose)。
- **从源码运行**：需 Go 1.27.3+ 与 `libmpv`，克隆后在 `mygo/` 执行 `go run .`，详见 [mygo/README.md](mygo/README.md)。
- **开源协议**：遵循 **[GPL-3.0](LICENSE)** 协议。第三方声明见 [THIRD_PARTY_NOTICES.zh-CN.md](THIRD_PARTY_NOTICES.zh-CN.md)。
- **致谢**：感谢 [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic) 原作者，以及 [lanyi233](https://github.com/lanyi233/ypm-plugin-kugoulite)、[lymzzyh](https://github.com/lymzzyh/ypm-plugin-netease)、[Linmord](https://github.com/Linmord/ypm-plugin-lingaiyuelx) 等社区插件作者。

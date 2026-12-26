<div align="center">

# YesPlayMusic Enhanced

**基于 [YesPlayMusic](https://github.com/qier222/YesPlayMusic) 持续优化的桌面音乐播放器**

支持 macOS、Windows 与 Linux · 跨平台最高音质 · 多平台评论与配图 · 全屏沉浸与副歌光轨 · 全方式官方登录

[![Release](https://img.shields.io/github/v/release/AleHeinesen/YesPlayMusic-Enhanced?style=flat-square&color=D6B0FA)](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest)
[![License](https://img.shields.io/badge/license-GPL--3.0-8FE3C0?style=flat-square)](./LICENSE)

[English](README.md) | 简体中文

[核心增强功能](#相对原版新增与优化) · [下载与安装](#下载与安装) · [配套增强插件](#配套增强插件强烈推荐) · [反馈与致谢](#反馈与致谢)

</div>

> **说明**：本项目是基于 [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic)（GPL-3.0）持续优化的社区增强版，保留原版克制美观的界面并无缝继承本地配置，专注提升日常多平台听歌体验，并保持跟进原版最新改进。

---

## 相对原版新增与优化

### 1. 音质与流畅播放
- **播放栏一键切换音质**：在底栏和正在播放页随时切换所有已装音源的原始音质（标准 / 320k / 无损 / Hi-Res，过滤平台 AI 修复与音效档位），清晰展示格式、码率与文件大小。
- **跨平台自动最高音质**：开启后自动在所有已启用平台中优先挑选最高原始音质播放；播放中途切音质无缝续播不中断，高码率无损与 Hi-Res 播放更流畅。

### 2. 找歌与跨平台听歌
- **全平台聚合搜索**：搜歌同时汇总所有已装音源结果并标注来源，保留无版权/灰显歌曲方便查看与收藏。
- **无版权歌曲自动换源播放**：灰显歌曲不再无法点击，只要其他已装平台有可播版本，点播即自动切换播放。
- **跨平台加入歌单**：右键「添加到歌单」按来源清晰分组，支持把其他平台的歌曲直接加入兼容的自建歌单，并保留封面与自动跨源播放。
- **更精准的跨源匹配**：自动区分原版与 Live / Remix / 伴奏等版本，显著减少跨平台播放串歌，低置信度匹配时提供轻量提示。

### 3. 播放页与界面交互
- **副歌胶囊光轨与悬停预览歌词**：进度条底部以极细胶囊光轨标出副歌区间，支持起止双端磁吸并亮起柔光圆点；鼠标悬停直接预览对应位置的歌词，按下拖动时切换为精准时间戳。
- **全屏沉浸模式**：点击正在播放页顶部的全屏按钮，自动切回歌词并进入全屏、隐藏上下控制栏，仅留封面与歌词；鼠标移到屏幕顶部或底部边缘时平滑唤出控制栏，按 `ESC` 优先退出全屏。
- **封面展示与原图保存**：支持「经典倾斜 / 完整展示」两种封面风格；长按封面可打开高清原图灯箱并一键保存。
- **更顺手的播放控制与浏览**：整合随机与循环为单一播放模式菜单；播放队列展示含已播曲目在内的完整序号列表，点「上一首」直切上一曲；侧边栏各分区独立记住浏览位置；进入正在播放的歌单或专辑自动定位当前歌曲并附带悬浮回位按钮。

### 4. 评论、曲库资料与歌单管理
- **多平台评论与配图预览**：歌曲与专辑评论均可在所有已装平台间自由切换，支持推荐/热门/最新排序、精彩评论、楼中楼回复以及**评论图片与表情展示**（点击缩略图可看原图大图并保存）。
- **喜欢数与评论数智能展示**：正在播放页顶部直观展示点赞与评论数；本平台有音源时优先显示本平台数据，本平台无音源时自动展示评论/点赞最热门平台的数据，全平台为 0 时自动隐藏。
- **专辑与歌手资料补全**：支持跨平台查看专辑与歌手简介；歌手页可展开完整专辑网格，并提供按热度/最新排序的「全部歌曲」列表；歌名、歌手、专辑均支持选中复制与点击跳转。
- **全列表拼音搜索、排序与网页风格滚动条**：歌单、文件夹、音乐库歌曲、专辑、歌手全部歌曲及听歌排行均支持按歌名/歌手/专辑及中文全拼、首字母实时搜索；歌单支持按默认 / 标题 / 歌手 / 专辑 / 加入时间排序，配备带上下箭头的网页风格滚动条。
- **完整歌单编辑与 4 渠道分享**：支持新建空歌单，修改歌单名称、简介、标签与云端更换封面；任意歌曲支持复制链接、复制分享文案、弹出扫码二维码、生成保存高清分享卡片 PNG；自动补齐空歌单与跨平台歌曲的高画质封面。

### 5. 多方式登录、备份与省心体验
- **全方式官方登录**：配合增强插件，直接在应用弹窗内支持各平台全部官方登录方式（扫码、短信验证码、账号密码、内置宽屏网页登录与 Cookie），无需反复切设置页。
- **歌单轻量化自动备份**：每次歌单增删改（含删歌单前自动保留完整曲目）自动生成纯文本备份（`歌名 - 歌手 - 专辑`），并支持定时全量歌单备份；变更与全量备份共用容量上限，超限自动清理最旧记录。
- **统一单一数据目录**：配置、插件、歌单备份与缓存全部集中在同一可见目录下，macOS 与 Windows 均可在设置中查看或迁移目录；Windows 默认装在用户目录，卸载干净无残留。
- **隐私与内置一键更新**：配合插件可关闭播放记录上报，避免干扰官方推荐；在「设置 → 关于」即可一键检查并安装新版（支持显示实时下载进度与网速，并自动适配系统代理）。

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

## 配套增强插件（强烈推荐）

主程序本身**不内置任何在线音乐服务**。打开应用 → **设置 → 插件 → 安装插件**，粘贴下方仓库地址即可一键安装（支持应用内自动更新）：

| 插件 | 安装地址（直接粘贴） | 增强亮点 |
| :--- | :--- | :--- |
| **酷狗音乐 Lite（增强版）** | `github.com/AleHeinesen/ypm-plugin-kugoulite-enhanced` | 基于 `lanyi233/ypm-plugin-kugoulite`；完整四档原始音质、支持酷狗扫码/微信扫码/短信/密码登录、副歌标记、歌曲/专辑评论及配图与楼中楼、专辑与歌手简介、高清封面与空歌单补图、歌单信息编辑与换封面、跨平台加歌与播放上报开关 |
| **网易云音乐（增强版）** | `github.com/AleHeinesen/ypm-plugin-netease-enhanced` | 基于 `lymzzyh/ypm-plugin-netease`；完整四档原始音质、支持扫码/短信/密码/网页/Cookie 全方式登录、副歌标记、歌曲/专辑评论及配图与楼中楼、喜欢与评论统计、专辑与歌手简介、歌手全部歌曲排序、歌单编辑与换封面、跨平台加歌与播放上报开关 |
| **小林的音源扩展（增强版）** | `github.com/AleHeinesen/ypm-plugin-lingaiyuelx-enhanced` | 基于 `Linmord/ypm-plugin-lingaiyuelx`；网易云 + QQ 双平台与洛雪回落、弹窗内直接切换双平台及全方式登录、四档原始音质与洛雪 Hi-Res 保留、副歌标记、双平台评论配图与专辑评论、简介与歌手全部歌曲、歌单编辑与网易云换封面、跨平台加歌与播放上报开关 |

> 同样兼容原版官方插件（Emby / Jellyfin / Plex / Subsonic / WebDAV / Last.fm / ListenBrainz / Discord）及 GitHub [`yesplaymusic-plugin`](https://github.com/topics/yesplaymusic-plugin) 生态插件。

---

## 反馈与致谢

- **问题反馈与建议**：欢迎提交 [Issue](https://github.com/AleHeinesen/YesPlayMusic-Enhanced/issues/new/choose)。
- **从源码运行**：需 Go 1.27.3+ 与 `libmpv`，克隆后在 `mygo/` 目录执行 `go run .`，详见 [mygo/README.md](mygo/README.md)。
- **开源协议**：遵循 **[GPL-3.0](LICENSE)** 协议。第三方声明见 [THIRD_PARTY_NOTICES.zh-CN.md](THIRD_PARTY_NOTICES.zh-CN.md)。
- **致谢**：感谢 [qier222/YesPlayMusic](https://github.com/qier222/YesPlayMusic) 原作者，以及 [lanyi233](https://github.com/lanyi233/ypm-plugin-kugoulite)、[lymzzyh](https://github.com/lymzzyh/ypm-plugin-netease)、[Linmord](https://github.com/Linmord/ypm-plugin-lingaiyuelx) 等社区插件作者。

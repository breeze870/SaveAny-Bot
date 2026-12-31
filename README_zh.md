<div align="center">

# <img src="docs/static/logo.svg" width="45" align="center"> Save Any Bot

[English](./README.md) | **简体中文**

> **把 Telegram 上的文件转存到多种存储端**

[![Release Date](https://img.shields.io/github/release-date/krau/saveany-bot?label=release)](https://github.com/krau/saveany-bot/releases)
[![tag](https://img.shields.io/github/v/tag/krau/saveany-bot.svg)](https://github.com/krau/saveany-bot/releases)
[![Build Status](https://img.shields.io/github/actions/workflow/status/krau/saveany-bot/build-release.yml)](https://github.com/krau/saveany-bot/actions/workflows/build-release.yml)
[![Stars](https://img.shields.io/github/stars/krau/saveany-bot?style=flat)](https://github.com/krau/saveany-bot/stargazers)
[![Downloads](https://img.shields.io/github/downloads/krau/saveany-bot/total)](https://github.com/krau/saveany-bot/releases)
[![Issues](https://img.shields.io/github/issues/krau/saveany-bot)](https://github.com/krau/saveany-bot/issues)
[![Pull Requests](https://img.shields.io/github/issues-pr/krau/saveany-bot?label=pr)](https://github.com/krau/saveany-bot/pulls)
[![License](https://img.shields.io/github/license/krau/saveany-bot)](./LICENSE)

</div>

## 飞牛自用版（`custom`）

本分支基于 [krau/SaveAny-Bot 官方 v1.2.0](https://github.com/krau/SaveAny-Bot/releases/tag/v1.2.0)，保留官方功能。这个仓库的 `main` 只同步最新官方稳定版，定制修改维护在 `custom`；自用版镜像发布至 GitHub Container Registry（GHCR）；下文的官方镜像示例不包含定制功能。

### 相比官方版新增与修复

| 功能 | 行为与范围 |
| --- | --- |
| Telegram 文件名模板 | 可用 `{{.fileid}}` 写入 Telegram 媒体 ID，例如 `{{.fileid}}_{{.origname}}`。支持为缺后缀的媒体按类型补后缀，并识别同位置的旧命名文件。 |
| 下载去重 | 采用「始终跳过」时，同存储、目录和媒体 ID 的待处理下载不会重复排队。可在「用户 → 编辑 → 重名策略 → 始终跳过」开启「已下载过的文件不再下载」（默认关）；开启后，命中成功历史，即使文件已移走也会跳过。任务列表和成功历史分开，删任务记录不删去重历史。 |
| 单次重新下载 | Bot 手动转发命中历史时，可选择「仅本次重下」，不用关全局开关或清历史。频道监听命中时静默跳过。下载失败或取消不会生成成功历史；旧版未记历史的任务不会自动补录。Telegram 聊天作为目标存储不支持持久历史去重。 |
| 「正在获取文件信息」可取消 | 单个 Telegram 文件转发或回复 `/save` 的准备阶段可以取消，60 秒未完成则超时；取消或超时不会创建下载任务。入队后，排队、下载和完成状态接管原消息；Telegram 拒绝编辑时会另发一条并尝试清除旧的准备提示。相册、连续转发合批（启用时）、链接和网页解析不使用这项准备阶段取消。 |
| Web 诊断日志 | 「系统 → 查看日志」仅管理员可用，可查看准备阶段、结果、原因类别和耗时。保留最近 24 小时、最多 256 条，重启清空；不展示文件名、链接、凭据或原始错误。 |
| 批次总览和逐文件明细 | 一组转发消息仍是一条批次任务。桌面和手机浏览器都可展开查看每个文件的名称、大小、状态和可用进度，不拆分队列，也不改变下载顺序。 |
| Telegram 视频缩略图 | 单视频任务和批次明细优先显示 Telegram 的原生静态缩略图，不下载整段视频。源消息不可访问、没有受支持的缩略图或加载失败时，显示占位图。 |
| 失败重试只显示新任务 | 只重下失败或未完成的文件。新任务入队后，全失败的旧记录会被清理；部分完成的原批次只从列表隐藏，保留已成功文件的明细。若重试未入队，旧记录保持可见。不删除落盘文件或去重历史。 |
| 下载记录（只读） | Web 后台可分页查看任务记录及文件关联的 Telegram 聊天 ID、消息 ID，也可以独立查看下载历史。历史只展示已有的保存路径与去重标识，不补造时间或来源，不提供修改或删除。 |
| 清空已完成下载 | 任务页按钮需确认后才清理已完成的下载记录，不受当前筛选条件限制。保留排队中、运行中、失败、部分完成、已取消、上传和转存任务，以及已下载文件和去重历史。 |

当前定制版为 `1.2.0+custom.1`，同步官方 1.1.3 的广播频道消息过滤修复和 1.2.0 的 Telegram 进度刷新间隔设置（设置 → Telegram，1–60 秒，默认 1 秒，实时生效），保留此前所有定制功能。今后通过自有 Docker 镜像发布，不再单独构建或上传定制二进制。定制 Docker 版不能通过 Web 更新器替换成官方版。

**升级提示：** 官方 1.1.0 首次启动会将数据库 schema 升至 2，即使关闭连续转发合批也会迁移。升级前从干净停止的旧实例备份数据库、配置及缓存。回退到 1.0.0 定制版时必须一并恢复升级前的数据库备份，不能仅换二进制。从 custom.1 升级时保持 schema 2。首次启动会为已开启合批的用户保留自动建子目录的行为。新用户默认不自动建目录。跨目录去重默认关闭。

### 飞牛 Docker 部署与升级

镜像固定版本：`ghcr.io/breeze870/saveany-bot:1.2.0-custom.1`，最新定制版为 `:latest`。Docker tag 不使用加号，程序内版本仍为 `1.2.0+custom.1`。支持 Linux amd64 和 arm64。GHCR 若为私有包，拉取前须使用有 read:packages 权限的账户登录。

**现有安装：** 等待下载任务结束，干净停止容器后备份 data、downloads、cache、配置及原 Compose 文件。只修改原 Compose 的 image，保留现有端口、网络、环境变量和数据/下载/缓存挂载；若之前把自制二进制绑定到 `/app/saveany-bot`，必须取消该文件挂载，否则旧二进制会覆盖镜像的新程序。不要使用 `docker compose down -v`。拉取镜像后重建容器并核对 Web 版本、任务、去重历史及存储路径。首次从 schema 1 升级需要数据库迁移，回退时恢复升级前备份。

```yaml
image: ghcr.io/breeze870/saveany-bot:1.2.0-custom.1
```

本分支的 `docker-compose.yml` 默认使用固定版本。新版本维护时更新 `.github/custom-image-version` 与 Compose 的固定 tag，推送到 custom 后由 CI 验证、构建镜像并发布 GHCR；main 始终保持官方稳定代码。

### 合批与跨目录去重（1.1.0+custom.2）

在 Web「用户 → 编辑」中按用户设置，也可在 Bot 的 `/config` 中设置。

- **连续转发合批 → 合批自动建子目录**（`merge_create_dir`）。关闭后，连续发送多个文件仍合为一条任务，沿用选定或默认目录。开启后，未指定目录的多文件组以首个文件名去掉扩展名建目录。明确的固定路径和 `NEW-FOR-ALBUM` 规则仍优先。单文件与原生相册的独立处理不变。
- **重名策略 → 始终跳过 → 已下载过的文件不再下载 → 同一存储跨目录去重**（`history_across_dirs`）。开启后，同一存储 ID、名称、媒体类型和 Telegram 媒体 ID 的成功记录或活跃任务可跨目录命中。关闭后恢复按目录判断。不同存储、重新上传产生的新 ID 互不影响。启用前的成功记录可复用，历史缺失的文件不会自动补录。
- **示例**。已保存 `收件箱/A.mp4`，之后合批目标为 `收件箱/B/A.mp4`。开启跨目录去重时跳过 A，B 正常下载。选择「仅本次重下」会写入本次目标目录，原目录中的同一媒体不会被当成本次目标的重名冲突。频道监听命中时静默跳过。

## 官方版功能

- 支持文档、视频、图片、贴纸及 [Telegraph](https://telegra.ph/) 图集
- 支持转存受限频道中禁止转发与保存的内容
- 批量下载
- 流式传输
- 多用户支持
- 基于规则自动分类整理
- 监听指定聊天并按过滤器自动转存
- 从 Web 控制台上传本地文件到任意已配置存储
- 存储端之间互相传输文件
- 集成 yt-dlp，下载视频并转存
- 集成 Aria2，支持直链与磁力链接转存
- 支持编写 JavaScript 解析器插件扩展站点
- 存储端支持:
  - Alist
  - S3
  - WebDAV
  - 本地磁盘
  - Rclone
  - Telegram (重传回指定聊天)

## 官方版快速开始

SaveAny-Bot 通过 Web 控制台配置。启动时挂载数据、下载和缓存目录：

```bash
docker run -d --name saveany-bot \
    -p 28080:28080 \
    -e SAVEANY_LISTEN=0.0.0.0:28080 \
    -v ./data:/app/data \
    -v ./downloads:/app/downloads \
    -v ./cache:/app/cache \
    ghcr.io/krau/saveany-bot:latest
```

Web 界面默认监听 `127.0.0.1:28080`。启动日志会输出带访问 Token 的直达地址：

```bash
docker logs saveany-bot | grep -E "Web UI available at|Generated web admin password"
```

通过 Docker 端口映射访问时，日志中的 `127.0.0.1` 指宿主机；如果 Docker 运行在另一台机器上，请将 `127.0.0.1` 替换为那台机器的 IP。

`latest` 指向最新稳定版；需要可复现部署时，请改用具体的版本 tag（如 `1.1.0`）。

直接运行二进制文件时，可通过命令行指定监听地址：

```bash
./saveany-bot --listen 0.0.0.0:28080
```

访问该地址即可登录。首次启动日志同时包含初始管理员密码，登录后可在侧栏修改。若未在“设置 → Web”中指定 Token，每次启动均会重新生成。初次登录可根据指南页面完成配置：

1. 连接 Telegram Bot。
2. 添加存储位置。
3. 授权 Telegram 账号。

完成后向 Bot 发送文件或消息链接，即可在任务页查看转存进度。

若使用预编译二进制文件，解压后直接运行，程序将自动创建 `data/` 目录并输出访问地址：

```bash
./saveany-bot
```

更多存储配置与使用方法请参阅[官方文档](https://sabot.unv.app/)。

## 赞助

如果这个项目对你有帮助, 你可以考虑通过以下方式赞助我:

- [爱发电](https://afdian.com/a/unvapp)
- TRON: `TDyuEkV6qChgFbMRtveLiLcGWrF5hEYLap`
- EVM: `0xAB77832Ed3E17A5967A8bA3618A7c9bD022f548c`

## 鸣谢

- [gotd](https://github.com/gotd/td)
- [TG-FileStreamBot](https://github.com/EverythingSuckz/TG-FileStreamBot)
- [gotgproto](https://github.com/celestix/gotgproto)
- [tdl](https://github.com/iyear/tdl)
- All the dependencies, contributors, sponsors and users.

## 社区和关于作者

- [![通知群组](https://img.shields.io/badge/ProjectSaveAny-Group-blue)](https://t.me/ProjectSaveAny)
- [![讨论区](https://img.shields.io/badge/Github-Discussion-white)](https://github.com/krau/saveany-bot/discussions)
- [![个人频道](https://img.shields.io/badge/Krau-PersonalChannel-cyan)](https://t.me/acherkrau)

# Auto Media Dashboard (Port 3000)

> **分开部署**　云端负责搜索、下载和上传，家里的 Jellyfin 独立读网盘。请按 [Oracle 部署说明](deploy/oracle/README.md) 操作。下文为上游一体化配置。

一个面向 **Prowlarr + Radarr + Sonarr + qBittorrent + Aria2 + Rclone (Google Drive) + Jellyfin** 的 **高性能全链路影音自动化控制台**。

相比原版静态 Homepage 面板，2.0 版本以 **Go 1.24 零依赖原生后端 + React/Vite 极速单页控制台** 重构，实现 **亚毫秒级接口响应** 与 **一屏可操作控制中心**。

## 性能与体验升级

| 维度 | 原版 (Homepage + Python) | 2.0 重构版 (Go + SSE + 内嵌 SPA) |
| :--- | :--- | :--- |
| 接口响应 | 每次请求串行阻塞请求各服务与 FUSE（1~10+ 秒） | **内存锁自由快照 + 预压缩 Gzip（< 0.2 ms）** |
| 实时刷新 | 浏览器高频轮询多个 Next.js 代理接口 | **SSE 单连接实时推送 + 分层并发后台采集** |
| 内存占用 | ~400 MB+（Next.js + Python 双容器） | **~15–25 MB（单一 15MB Alpine 静态二进制容器）** |
| 云盘防卡死 | `os.listdir` / `statvfs` 遇 Rclone 卡顿易拖垮整个服务 | **1.2 秒 FUSE 熔断超时保护 + `Readdirnames(16)` 轻量探测** |
| 交互能力 | 仅展示数字，操作需切换 6 个独立后台网页 | **全网追剧搜片一键入库、Prowlarr 搜磁力推下载、下载控流、容器重启与日志** |

## 架构概览

```mermaid
flowchart LR
    B["浏览器 (:3000 SPA + SSE)"] <--> D["Auto Media Dashboard (Go :3000 / :9999)"]
    D -->|"并行连接池"| P["Prowlarr (:9696)"]
    D -->|"并行连接池"| R["Radarr (:7878)"]
    D -->|"并行连接池"| S["Sonarr (:8989)"]
    D -->|"Session Keep-Alive"| Q["qBittorrent (:8090)"]
    D -->|"system.multicall 单次批量"| A["Aria2 (:6800)"]
    D -->|"Public + Sessions"| J["Jellyfin (:8096)"]
    D -->|"Unix Socket 单次枚举"| DK["/var/run/docker.sock"]
    D -->|"1.2s 超时熔断探测"| G["/mnt/gdrive (Rclone)"]
```

## 核心功能

- **全局超级搜索 (`⌘K` / `/`)**：
  - **追剧 / 搜片一键入库**：同时检索 Radarr & Sonarr 元数据库，一键添加并自动触发搜种。
  - **Prowlarr 聚合搜磁力**：实时搜索所有健康索引器，支持一键推送磁力/种子到 qBittorrent 或 Aria2。
  - **本地媒体库瞬时过滤**：0ms 前端瞬时检索已追踪电影与剧集。
- **统一实时下载中心 (`qBittorrent + Aria2 + *arr 队列`)**：
  - 实时总下载/上传速率曲线（2 秒级 SSE 推送）。
  - 支持直接新建磁力/HTTP 下载任务，以及单任务/全量暂停、恢复、强制校验、删除及 Radarr/Sonarr 队列拉黑重搜。
- **全链路健康诊断与容器运维**：
  - 直观呈现容器集群、Prowlarr 索引器健康明细（支持一键测试全部索引器）、系统告警正文与 Google Drive 挂载延迟。
  - 支持在控制台直接查看托管容器的实时日志与一键重启容器。
- **智能主机地址识别**：
  - `.env` 中 `HOMEPAGE_VAR_HOST_IP` 即使保留为 `127.0.0.1`，从局域网或 Tailscale IP（如 `http://100.x.x.x:3000/`）打开时也会自动识别当前访问主机 IP 用于服务跳转，也支持在右上角设置中自定义覆盖。
- **100% 向后兼容**：
  - 完全沿用现有 `.env` 中的 `HOMEPAGE_VAR_*`、`*_INTERNAL_URL`、`MONITOR_CONTAINERS`、`BIND_IP` 等环境变量，并同时在容器内部 `:9999` 与 `/api/health` 保留原 `media-health` JSON 接口。

## 快速升级与部署

### 1. 拉取代码并构建启动

```bash
git clone https://github.com/IVMYM/auto-media-dashboard.git
cd auto-media-dashboard
cp -n .env.example .env
docker compose up -d --build --remove-orphans
```

启动完成后访问 `http://<你的IP>:3000/`。

### 2. 可选增强配置

在 `.env` 中补充以下可选变量可解锁更多能力：

- `HOMEPAGE_VAR_JELLYFIN_KEY`：填入 Jellyfin API Key 后，可实时显示正在播放的会话、设备、播放方式及媒体库统计。
- `QB_INTERNAL_URL` / `ARIA2_INTERNAL_URL` / `JELLYFIN_INTERNAL_URL`：自定义各服务容器内部访问地址。
- `READ_ONLY_MODE=true`：开启只读模式，隐藏重启容器、删除下载等写操作按钮。

> 如需临时对比或回退原版 Homepage（映射在 `:3001`），可执行：`docker compose --profile legacy up -d homepage-legacy`。

## 目录结构

```text
.
├── Dockerfile               # Node 22 + Go 1.24 多阶段极简构建（~15MB 镜像）
├── docker-compose.yml       # 单容器高性能编排（兼容原 .env 与 media-health 别名）
├── .env.example             # 环境变量模板
├── backend/                 # Go 高性能并发采集、锁自由快照、SSE 与控制接口
├── frontend/                # Vite + React 19 + TypeScript 控制台界面
├── macos/                   # 原生 Swift macOS 控制台（WKWebView + DMG）
├── ios/                     # 原生 Swift iOS「家庭影院」客户端
├── config/                  # 原版 Homepage YAML 配置（legacy profile 兼容）
└── media-health/            # 独立版 Python 健康检测脚本（已同步并发与缓存优化）
```

## 原生 macOS / iOS 应用

控制台继续跑在服务器 `:3000`。桌面和手机用原生壳连接同一套服务，不需要再开浏览器。

### macOS 控制台

原生窗口加载完整控制台，支持菜单栏常驻、服务器地址设置和 DMG 安装包。

```bash
./macos/build.sh
open "macos/build/Auto Media Dashboard.app"
```

产物：`macos/dist/AutoMediaDashboard-2.0.0-<arch>.dmg`。默认连接 `http://127.0.0.1:3000`，可在应用菜单「服务器地址设置…」里修改为你的服务器或 Tailscale 地址。

### iOS 家庭影院

原生 iPhone / iPad 应用加载 `/watch`：片库、找片、下载进度。Jellyfin 播放链接会跳出到系统浏览器或播放器。点右上角「设置」，或摇一摇，可改服务器地址。

```bash
# 模拟器包
./ios/build.sh

# 安装并启动到可用 iPhone 模拟器
INSTALL_SIMULATOR=1 ./ios/build.sh

# 真机包（需本机已配置签名；脚本默认仍是 ad-hoc）
IOS_SDK=iphoneos ./ios/build.sh
```

产物：`ios/build/iphonesimulator/家庭影院.app` 与 `ios/dist/FamilyCinema-2.0.0-iphonesimulator.zip`。模拟器调试时可指定地址：

```bash
FAMILY_CINEMA_SERVER_URL=http://127.0.0.1:3000 INSTALL_SIMULATOR=1 ./ios/build.sh
```

真机安装需要用自己的 Apple 开发者证书重新签名后再装到设备。

## License

MIT

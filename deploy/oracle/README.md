# 云端下载与家庭播放分开部署

云端运行 Dashboard、Prowlarr、Radarr、Sonarr、qBittorrent、Aria2 和 OCI 流量采集器。宿主机用 rclone 挂载 Google Drive。面板设置 `JELLYFIN_ENABLED=false`，不访问家庭服务，不需要 Jellyfin 密钥。播放时由家里的媒体服务器直接读取 Google Drive。

## 数据和权限

- 面板手动下载的电影、剧集分别进入 `AutoMedia/Movies` 和 `AutoMedia/TV`。上传服务每分钟检查一次下载器，校验远端文件大小和 MD5 后才删除对应本地文件。qBittorrent 未分类的任务默认按电影处理。Aria2 已完成记录在重启后可能消失，异常重启后需检查本地下载目录。
- 逐集补剧使用独立的 `tv-serial` 分类。Radarr 和 Sonarr 原生任务仍各自管理 `radarr` 和 `tv-sonarr` 分类，使用挂载目录导入。rclone 异步写回云端，排查失败时保留 `state/cache`，查看挂载服务日志。大文件可能同时占用下载目录和写缓存。下载器限速不能限制云账户的每月总出站流量。
- 面板由 `DASHBOARD_PASSWORD_FILE` 启用表单登录，账号为 `media`，初始随机密码保存在 `secrets/media.password`。所有发布端口仅绑定回环。仅宿主机读取 Google OAuth 配置。面板只读挂载媒体目录，不接入 Docker 套接字。搜索和翻译功能会向相应第三方发送查询或片名。

## 入库记录

控制台合并 Radarr、Sonarr 中已有视频的作品和手动上传的普通影片。手动任务在文件大小与 MD5 全部核验通过后才登记到 `logs/manual-library.json`。该文件是持久化记录，备份和清理日志时请保留。私密目录、封面和字幕不计入普通片库。

上传服务通过本机 Radarr 或 Sonarr 识别片名、年份和海报，未识别时保留原文件名。登记不会开启自动追踪或重新下载。手动记录按 TMDB 或 TVDB 编号与现有片库去重，缺少编号时尝试匹配同名同年作品。直接通过 Google Drive 网页增删文件不会自动更新这份上传历史。

## 逐集补剧

Oracle 模板启用 `SONARR_EPISODE_QUEUE=true`，从控制台追剧时只登记监控，避免添加时一次搜索全剧。宿主机的 `auto-media-episodes.timer` 每轮结束 30 秒后检查队列。它按播出时间处理 Sonarr 已播、受监控的缺集，跳过特别篇。队列最多同时处理 4 集，每轮补一个空位，下载可以并行，上传、核验和清理按集串行。手动下载、直接在 Sonarr 抓取、原有索引器的 RSS 和电影任务独立运行。

- 本机使用 Prowlarr 的 Knaben 和 LimeTorrents。选择只启用交互搜索、至少 1 个做种的同步配置。Radarr 的同步分类另包含 LimeTorrents 的 Other 子分类 127246，用于无关键词的连接测试。qBittorrent 建立分类 `tv-serial`，保存路径设为 `/downloads/tv-serial`，仅供此队列使用。
- 队列先搜索单集，再按季搜索。只接受 Sonarr 匹配通过的磁力结果。收到元数据后先暂停，整季包只勾选能唯一识别集号的视频。下一集可重新加入同一整季包，重新选择文件。无法判断集号或存在歧义时跳过。
- 控制台追剧使用 Sonarr 默认提供的 `HD-1080p` 质量配置。逐集队列只选择 Sonarr 标为 1080p 的结果，按做种数与体积之比排序（小于 1 GiB 按 1 GiB 算）。索引站做种数仅供估计。没有 1080p 时跳过该集，6 小时后再试。
- 等待磁力元数据的时限为 3 分钟。进度不到一半，10 分钟平均和当前速度都低于 256 KiB/s 时，原任务继续下载，只对报告做种数超过当前已连接做种数的备选获取元数据。确认集号、可用空间且原任务仍慢才换源。换到的新版本不再因低速反复重下，完全停滞仍按下述规则处理。旧文件保留到新版本入库核验完成。
- 预留 15 GiB。新下载还会扣除 qBittorrent 运行中任务的剩余字节和本轮刚启动的剧集所需空间。空间不足时不新增任务，运行中的队列任务在检查时暂停，空间足够后继续。手动暂停的任务保持暂停。30 分钟无进展时暂存未完成文件并尝试其他来源，缺少音轨或视频轨也会换源。
- 上传复用 64 MiB 断点续传。先从 Google Drive 核验大小和 MD5，再要求 Sonarr 扫描对应剧集。确认入库路径、远端文件和本地版本后，只清理该集专用的下载任务与文件。上传失败或入库未确认时保留本地文件。字幕继续由字幕服务处理。

用 `journalctl -u auto-media-episodes.service` 查看队列，用 `tail logs/episodes.log` 查看上传进度。保留 `state/episodes/queue.json` 和 `secrets/drive-uploads/`。暂停调度可用 `sudo systemctl stop auto-media-episodes.timer`，已经开始的下载需要在 qBittorrent 中单独暂停。

## 自动补中文字幕

`auto-media-subtitles.timer` 每 15 分钟检查 `Movies` 和 `TV`，不扫描私密目录。已标注中文的外挂字幕或非强制内嵌中文字幕会跳过。用本机 Radarr、Sonarr 识别影片或单集。手动下载若缺少编号，仅在片名和年份能唯一匹配时使用查询结果。字幕查询通过 [Stremio 字幕接口](https://github.com/Stremio/stremio-addon-sdk/blob/master/docs/api/requests/defineSubtitlesHandler.md) 向 OpenSubtitles 插件发送 IMDb 编号及剧集的季、集号。不会发送视频、文件路径或服务密钥。

脚本通过挂载读取视频的四个片段，比对内嵌字幕的起始时间。须有至少 12 个样本，至少 65% 的时间差在 0.35 秒以内，并且至少三个片段各命中三条以上且命中率不低于 60%。同等匹配度优先简体，选中的文本经 OpenCC 转为简体，按 [Jellyfin 外挂字幕命名规则](https://jellyfin.org/docs/general/server/media/movies/#external-subtitles-and-audio-tracks) 在同目录新建同名 `.zh.srt`。字幕由挂载服务异步写回，原视频不变。电视端在 Jellyfin 扫库后可选择中文字幕。

没有可用时间轴、候选缺失或匹配度不足时，保留原状，24 小时后重试。可通过 `journalctl -u auto-media-subtitles.service` 查看结果。若需立即复查未匹配项，待服务结束后删除 `state/subtitles/retry.json` 并执行 `sudo systemctl start auto-media-subtitles.service`，这也会清除内嵌字幕检查缓存。

## 访问与流量统计

通过 HTTPS 反向代理到 `127.0.0.1:3000`，保留原始 Host，覆盖 `X-Real-IP` 为客户端地址，使用 `Referrer-Policy: same-origin`。写入请求须带同源 Origin。登录会话有效期最长为 12 小时，勾选保持登录后为 7 天，重启面板后失效。不要在代理上叠加 HTTP Basic 认证。

在 OCI 身份策略中用部署实例的 OCID 替换占位符。第一条策略允许该实例查询虚拟网络汇总指标。第二条允许该实例读取租户级费用和用量汇总，仅在需要出站额度与费用时添加。无需管理员密钥。

```text
Allow any-user to read metrics in tenancy where all {request.instance.id = '<instance-ocid>', target.metrics.namespace = 'oci_vcn', request.operation = 'SummarizeMetricsData'}
Allow any-user to read usage-report in tenancy where all {request.instance.id = '<instance-ocid>', request.operation = 'RequestSummarizedUsages'}
```

`traffic` 容器每 15 分钟用实例身份查询[主网卡指标](https://docs.oracle.com/en-us/iaas/Content/Network/Reference/vnicmetrics.htm)，汇总 UTC 月初以来的出站和入站字节。面板只读 `state/traffic/traffic.json`。数字涵盖该网卡所有服务，包括内网流量，与账单公网出站口径有差异。首个样本到达前隐藏，部分时段缺失或超过 35 分钟未更新时标记为近似值。用 `docker compose logs traffic` 查看采集故障。

出站可用比例按账号在[新加坡所属计费区的公网出站用量](https://apexapps.oracle.com/pls/apex/cetools/api/v1/products/?partNumber=B93455&currencyCode=SGD)计算。该区为亚太、日本和南美，SKU 为 `B93455`，每月免费 10,240 GB。费用为账号所有服务当月的已上报金额，币种由 OCI 返回。[成本分析](https://docs.oracle.com/en-us/iaas/Content/Billing/Concepts/costanalysisoverview.htm)可能延迟 48 小时。缺少用量时只展示本机流量，无法获取同一币种的费用时显示“暂无数据”。

## 初始化

以下模板适用于 Ubuntu、Python 3.11+、FUSE 3、Docker Compose v2 和用户 `ubuntu`。在该用户拥有的 `/srv/auto-media` 下放置源码目录 `app` 和已校验的可执行文件 `bin/rclone`。运行目录必须在仓库外。宿主机的 `drive` 所在挂载点须支持共享传播。

```sh
cd /srv/auto-media
cp app/deploy/oracle/compose.yaml .
python3 app/deploy/oracle/init.py
export RCLONE_CONFIG="$PWD/secrets/rclone.conf"
bin/rclone config
```

创建名为 `gdrive` 的 Google Drive 远端，选择 `drive.file` 并完成授权。该范围只允许访问授权应用创建或获准访问的文件。长期运行建议使用[自己的 OAuth 客户端](https://rclone.org/drive/#making-your-own-client-id)。

在 `secrets/rclone.conf` 的 `[gdrive]` 段设置 `chunk_size = 32M`。挂载服务每次写回一个文件，上传限速 20 MiB/s，每秒最多发起一个 HTTP 请求。已有待上传文件时保持远端名称和缓存路径不变。在 rclone 1.76.1 中，用命令行或环境变量覆盖 Drive 分块大小会给远端名称追加后缀，使挂载找不到原有写缓存。

### 两条上传路径

手动下载的 qBittorrent 和 Aria2 任务由 `auto-media-upload.service` 处理。小于 64 MiB 的文件通过 rclone 复制。较大的文件复用 rclone 的个人 OAuth 授权，按 [Google Drive 续传协议](https://developers.google.com/workspace/drive/api/guides/manage-uploads#resume-upload) 逐块上传，每块 64 MiB。计入面板进度的是 Google 已确认的字节数。rclone 的限速参数只作用于 rclone 进程。

服务将会话地址保存在 `secrets/drive-uploads/`。保留该目录及原文件，不要公开会话地址。若出现 [429 限流](https://developers.google.com/workspace/drive/api/guides/quotas) 或断线，服务先退避，再查询 Google 确认的偏移量。连续失败六次后交给下一轮调度。进程重启后也会查询原会话，若会话已过期才重新开始。云端已有同名文件时不会覆盖，大小或 MD5 不符则保留本地文件。用 `journalctl -u auto-media-upload.service` 查看退避记录。

Radarr 和 Sonarr 自动导入通过 rclone 挂载写回。遇到 429 时保留 `state/cache`，先用 `bin/rclone lsjson -R --files-only --hash gdrive:AutoMedia/Movies` 核对云端文件。挂载目录可能显示还未上传的文件。此路径的分块重试不保证在整次传输失败后保留进度。单独恢复前先避免原队列并发写回。

### 启动服务

```sh
bin/rclone mkdir gdrive:AutoMedia/Movies
bin/rclone mkdir gdrive:AutoMedia/TV
sudo install -m 644 app/deploy/oracle/auto-media-* /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now auto-media-drive.service
mountpoint drive/media && docker compose up -d --build qbittorrent aria2 prowlarr radarr sonarr
```

确认三个管理服务已完成启动且生成了各自的 `state/*/config.xml` 后运行以下命令。

```sh
python3 app/deploy/oracle/configure.py
docker compose up -d --build dashboard traffic
sudo systemctl enable --now auto-media-upload.timer
docker compose ps
docker compose exec -T dashboard wget -qO- http://127.0.0.1:9999/healthz
```

逐集补剧和自动补字幕都使用 ffprobe。设置好上述两个索引器和下载分类后运行以下命令。当前固定版本的 Radarr 镜像包含可在宿主机运行的 ffprobe。更换镜像后请重新确认兼容性。

```sh
sudo apt-get install --no-install-recommends opencc
mkdir -p -m 700 state/subtitles state/episodes
docker compose exec -T radarr cat /app/radarr/bin/ffprobe > bin/ffprobe
chmod 755 bin/ffprobe
bin/ffprobe -version
python3 -B -m unittest discover -s app/deploy/oracle -p 'test_*.py'
sudo systemctl enable --now auto-media-subtitles.timer auto-media-episodes.timer
```

## 通过控制台打开管理页

Oracle 模板开启 `DASHBOARD_SERVICE_PATHS=true`。在登录保护开启的可写模式下，服务卡片通过同一 HTTPS 域名访问 `/prowlarr/`、`/radarr/`、`/sonarr/` 和 `/qbittorrent/`。面板登录后仍需使用各服务的管理账号。Aria2 没有独立网页，`/aria2/` 打开下载中心，默认筛选 Aria2 并将新建下载设为 Aria2。无需暴露 JSON-RPC 端口。

首次配置时，将控制台域名加入 qBittorrent 的 Web UI 服务器域名列表，保留已有主机名与 CSRF 校验。三个 Arr 服务的 URL Base 由 Compose 环境变量设置，更新后运行 `python3 app/deploy/oracle/configure.py` 同步 Prowlarr 应用地址。控制台和宿主机脚本也要使用对应的路径。域名反代应保留 Host 和 Origin，支持 WebSocket，并将这些请求交给面板验证登录。

如需在本机直连后台，可通过 SSH 转发端口。将命令末尾的 `my-server` 替换为自己的 SSH 别名。首次需在 Prowlarr 添加并测试索引源。

```sh
ssh -N -L 127.0.0.1:3000:127.0.0.1:3000 -L 127.0.0.1:8090:127.0.0.1:8090 \
  -L 127.0.0.1:9696:127.0.0.1:9696 -L 127.0.0.1:7878:127.0.0.1:7878 \
  -L 127.0.0.1:8989:127.0.0.1:8989 my-server
```

隧道连接后可打开[面板](http://127.0.0.1:3000/)、[qBittorrent](http://127.0.0.1:8090/)、[Prowlarr](http://127.0.0.1:9696/prowlarr/)、[Radarr](http://127.0.0.1:7878/radarr/) 或 [Sonarr](http://127.0.0.1:8989/sonarr/)。后四项默认用户名为 `admin`。密码由宿主机随机生成，分别保存在 `secrets/dashboard.env` 和 `secrets/<服务名>.password`。不要公开 `secrets`、`state`、日志或展开后的 Compose 配置。

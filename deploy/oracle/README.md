# 云端下载与家庭播放分开部署

云端运行 Dashboard、Prowlarr、Radarr、Sonarr、qBittorrent、Aria2 和 OCI 流量采集器。宿主机用 rclone 挂载 Google Drive。面板设置 `JELLYFIN_ENABLED=false`，不访问家庭服务，不需要 Jellyfin 密钥。播放时由家里的媒体服务器直接读取 Google Drive。

## 数据和权限

- 面板手动下载的电影、剧集分别进入 `AutoMedia/Movies` 和 `AutoMedia/TV`。上传服务每分钟检查一次下载器，校验远端文件大小和 MD5 后才删除对应本地文件。qBittorrent 未分类的任务默认按电影处理。Aria2 已完成记录在重启后可能消失，异常重启后需检查本地下载目录。
- Radarr 和 Sonarr 自己管理 `radarr` 和 `tv-sonarr` 分类，使用挂载目录导入。rclone 异步写回云端，排查失败时保留 `state/cache`，查看挂载服务日志。大文件可能同时占用下载目录和写缓存。下载器限速不能限制云账户的每月总出站流量。
- 面板由 `DASHBOARD_PASSWORD_FILE` 启用表单登录，账号为 `media`，初始随机密码保存在 `secrets/media.password`。所有发布端口仅绑定回环。仅宿主机读取 Google OAuth 配置。面板只读挂载媒体目录，不接入 Docker 套接字。搜索和翻译功能会向相应第三方发送查询或片名。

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

遇到 429 时保留 `state/cache`，先用 `bin/rclone lsjson -R --files-only --hash gdrive:AutoMedia/Movies` 核对云端文件及校验值。挂载目录可能显示还未上传的文件。rclone 的分块重试不保证在整次传输失败后保留进度。如需单独恢复，先避免原队列并发写回，再按 [Google Drive 续传协议](https://developers.google.com/workspace/drive/api/guides/manage-uploads#resume-upload)保存会话并查询已接收范围。上传会话地址需要保密。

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

通过 SSH 端口转发访问。将命令末尾的 `my-server` 替换为自己的 SSH 别名。首次需在 Prowlarr 添加并测试索引源。

```sh
ssh -N -L 127.0.0.1:3000:127.0.0.1:3000 -L 127.0.0.1:8090:127.0.0.1:8090 \
  -L 127.0.0.1:9696:127.0.0.1:9696 -L 127.0.0.1:7878:127.0.0.1:7878 \
  -L 127.0.0.1:8989:127.0.0.1:8989 my-server
```

打开 [面板](http://127.0.0.1:3000/)。qBittorrent、Prowlarr、Radarr、Sonarr 默认用户名为 `admin`。密码由宿主机随机生成，分别保存在 `secrets/dashboard.env` 和 `secrets/<服务名>.password`。不要公开 `secrets`、`state`、日志或展开后的 Compose 配置。

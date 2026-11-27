# 本机 Docker 部署

使用 Docker Compose v2 或更新版本和 Linux 容器。翻译服务发布到本机 `127.0.0.1:60024`，Grafana 仪表盘发布到 `127.0.0.1:3000`，Prometheus 查询发布到 `127.0.0.1:9090`。保留 KISS 和 IDEA 入口，HTTP 鉴权可选。

## 启动

1. 已有本地 `config.yaml` 时直接使用，不要覆盖；首次使用先将 `config.example.yaml` 复制为 `config.yaml`，填写所选翻译服务的有效配置。
2. 启动 Docker Desktop 或 Docker Engine。在仓库根目录运行：

```sh
docker compose up -d --build
```

Compose 将 `config.yaml` 只读挂载到容器。该文件必须存在；缺失时部署失败，不会自动生成目录或加载示例配置。镜像只包含程序及 HTTPS 根证书，构建上下文仅包含 Go 构建输入，不包含本地配置、环境文件或报告。Linux 主机上的配置文件需允许容器用户 UID 65532 读取。

容器端口固定为 60024，由 Compose 的 `PORT` 覆盖 YAML 的 `port`。如本机端口被占用，只修改端口映射中间的宿主机端口，并同步修改客户端地址，保留 `127.0.0.1` 绑定。

## 客户端

- KISS：`http://127.0.0.1:60024/translate/batch`；聚合模式可按默认协议调用，单条模式见 [Hook 配置](KISS_TRANSLATOR_HOOKS.md)。
- IDEA Translation 3.9.3：Google 自定义服务器填写 `http://127.0.0.1:60024/idea`，见 [接入说明](IDEA_TRANSLATION.md)。
- 健康检查：浏览器打开 `http://127.0.0.1:60024/healthz`。
- Grafana 固定监控仪表盘：`http://127.0.0.1:3000`，默认进入中文面板，无需登录；直达地址：`http://127.0.0.1:3000/d/translation-overview`。
- Prometheus 临时查询：`http://127.0.0.1:9090`；抓取目标状态：`http://127.0.0.1:9090/targets`。

## 可选令牌

本机使用无需设置令牌；未设置 `ACCESS_TOKEN` 时不启用鉴权。若希望 KISS 携带令牌，可在仓库根目录创建被 Git 忽略的 `.env`，写入 `ACCESS_TOKEN=你的令牌`；Compose 会读取并注入容器。KISS 的 API Key 填相同值。IDEA 专用入口仍免鉴权。

宿主机进程环境中的 `ACCESS_TOKEN` 优先于 `.env`。修改令牌后重新执行 `docker compose up -d`，让 Compose 重建受影响的容器。直接运行 Go 程序时不会自动加载 `.env`。

## Redis 译文缓存

Compose 一起启动 Redis、翻译服务、Prometheus 和 Grafana，无需另行安装或手动启动 Redis。翻译服务等待 Redis 健康检查通过后启动；环境变量 `CACHE_ENABLED=true`、`CACHE_ADDR=redis:6379` 覆盖 YAML 中对应的缓存配置。本地 `config.yaml` 不会被修改，直接运行 Go 程序时仍按原配置加载。

Redis 固定使用 `redis:8.2.11-alpine`，只供 Compose 容器网络访问，不发布宿主机 6379 端口。本机方案未设置 Redis 密码，`config.yaml` 的 `cache.password` 应保持为空。缓存有效期沿用 YAML 的 `cache.ttl`，未配置或为 `0` 时默认 72 小时。

Redis 启用 AOF，每秒同步磁盘，并将 `/data` 保存到 `redis_data` 命名卷；关闭 RDB 定时快照以避免重复持久化。普通重启、重建容器和 `docker compose down` 保留卷内尚未过期的译文；停机期间 TTL 仍会经过。异常断电可能丢失最近约一秒的写入。`docker compose down -v` 会删除缓存和监控的数据卷。

缓存内存淘汰阈值为 128 MB，采用 `allkeys-lru` 在容量紧张时优先淘汰较少使用的键；该值不是 Redis 进程总内存的硬上限。现有并发请求合并、单条/批量缓存及月度探测绕过缓存的行为不变，额度熔断状态仍不持久化。

查看缓存状态，无需调用百度：

```sh
docker compose ps
docker compose exec -T redis redis-cli ping
docker compose exec -T redis redis-cli INFO persistence
docker compose exec -T redis redis-cli INFO keyspace
```

`ping` 应返回 `PONG`，持久化信息中 `aof_enabled:1` 表示 AOF 已启用。Grafana 的缓存状态面板可查看各翻译层是否启用缓存；命中量需要实际发生翻译请求后才出现。

## Prometheus

翻译容器已运行时，只启动新增监控服务即可，不必重启翻译服务：

```sh
docker compose up -d --no-deps prometheus
```

Prometheus 使用固定镜像版本 `prom/prometheus:v3.13.5`，通过 Compose 网络抓取 `http://translator:60024/metrics`，每 15 秒一次、超时 5 秒。浏览器页面只绑定宿主机回环地址，供本机访问。

打开页面后输入 `up{job="translate-services"}`，值为 `1` 表示抓取成功。输入 `translation_uptime_seconds` 可查看程序运行时长并切换图表显示。其他查询见 [统一监控](METRICS.md)。事件指标需要发生对应调用后才出现。

Prometheus 与翻译服务读取同一个可选 `ACCESS_TOKEN`。启动时由环境变量生成容器内 `/tmp/translate-access-token` 凭据文件，文件权限受限；仓库配置不写入实际令牌。令牌为空时翻译服务不启用鉴权。修改环境令牌后执行 `docker compose up -d`，让两个服务一起更新。

抓取配置位于 `monitoring/prometheus.yml`。修改后执行 `docker compose restart prometheus`。历史数据存入 `prometheus_data` 命名卷，配置保留时间为 7 天、保留大小为 512 MB。普通重启和 `docker compose down` 保留数据卷；翻译程序的运行时长和业务计数仍从新进程重新开始，Prometheus 历史不会随之清除。

## Grafana 固定仪表盘

Prometheus 已运行时，启动新增 Grafana：

```sh
docker compose up -d --no-deps grafana
```

打开 `http://127.0.0.1:3000` 即进入“翻译服务监控”，不需要手动添加数据源、导入 JSON 或输入 PromQL。也可以直接访问 `http://127.0.0.1:3000/d/translation-overview`。默认查看最近一小时，每 15 秒刷新；右上角可调整时间范围。

固定镜像为 `grafana/grafana:13.3.2`。以匿名 Viewer 只读展示，关闭登录表单、Basic 登录和注册；初始化管理员密码由容器随机生成。界面只发布到本机回环地址，不需要新增用户令牌。Grafana 经容器网络查询 Prometheus，不直接访问百度或翻译接口。

`monitoring/grafana/provisioning` 自动配置数据源与面板提供器；其中 `datasources/grafana-datasources.yml` 的 `apiVersion`、`datasources` 只由 Grafana 读取。Prometheus 自己读取的是 `monitoring/prometheus.yml`，使用 `global`、`scrape_configs`。两者不可互换，Grafana 文件不再命名为 `prometheus.yml`，避免编辑器按文件名误用 Prometheus schema。

`monitoring/grafana/dashboards/translation-overview.json` 定义 24 个查询面板，配置均只读挂载。修改面板 JSON 后约 30 秒自动加载；修改数据源配置后重启 Grafana。修改 Compose 环境项后执行 `docker compose up -d --no-deps grafana`。Grafana 自身数据保存到 `grafana_data` 命名卷。

指标分组、空数据和未启用状态的说明见 [图形仪表盘](METRICS.md#图形仪表盘)。

## 日常操作

```sh
docker compose logs --tail 100 -f
docker compose restart translator
docker compose down
```

修改 YAML 后重启容器即可，修改源码后执行 `docker compose up -d --build`。自动重启策略为 `unless-stopped`；电脑重启后还需要 Docker 引擎启动。日志每个文件最多 10 MB、最多保留 3 个文件。容器默认有 20 秒优雅停机窗口，若增大 `server.shutdown_timeout`，同步增大 `stop_grace_period`。

缓存以外的额度熔断和进行中请求状态都在内存中；重建或重启容器后会重置。此部署只供同一台电脑上的客户端访问。

`/metrics` 的运行时长、计数和探测状态同样随进程重启重置，指标定义见 [统一监控](METRICS.md)。配置非空令牌时，Prometheus 使用 Bearer 鉴权抓取。

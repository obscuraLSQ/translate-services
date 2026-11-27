# 统一监控指标

`GET /metrics` 导出 Prometheus 文本格式。设置 `ACCESS_TOKEN` 时，抓取请求也需要相同的 Bearer 令牌；未设置时可直接抓取。本机 Compose 附带 Prometheus 和 Grafana。**固定监控仪表盘为 `http://127.0.0.1:3000`**；Prometheus 临时查询为 `http://127.0.0.1:9090`，目标状态为 `http://127.0.0.1:9090/targets`。所有端口只发布到回环地址；部署见 [Docker 说明](DOCKER_LOCAL.md)。

## 图形仪表盘

Grafana 首页默认打开“翻译服务监控”，直达地址为 `http://127.0.0.1:3000/d/translation-overview`，无需登录或手动查询。面板按四组固定展示：

| 分组 | 内容 |
|---|---|
| 总览 | 服务在线、本次运行时长、当前进程 HTTP 请求与提交字符、近 5 分钟成功率/P95 |
| 请求与实际服务 | HTTP/各服务调用速率、上游错误率/P95、字符速率、各服务调用次数、距最近上游成功响应 |
| 缓存、共享与降级 | Redis 启用状态/命中率/hit-miss 速率、并发共享次数、各层降级次数和原因 |
| 额度、探测与校验 | text/nmt 熔断状态、正在探测、最早可探测时间、探测结果、结果结构校验失败 |

页面每 15 秒刷新，默认最近一小时。标注“本次进程”的计数随翻译进程重启清零；时序图和滚动窗口可能仍包含重启前历史。上游按实际 `service` 分组，多个层可能在同一时段被使用，不推测一个唯一的“当前厂商”。

无活动时成功率/P95 显示“无请求”。Redis 关闭时每个服务的命中率显示“未启用”，启用但无查询时显示“暂无查询”；不会补成 0% 或 100%。未启用月度降级时状态卡显示“未启用月度降级”，不会替最终 llm 制造正常熔断状态。界面查询使用的负数仅为展示状态标记，不写入原始指标。

未发生的降级、探测等事件图表可能显示 `No data`，这通常表示尚无事件；结合在线状态、Redis 配置和熔断卡判断，不能直接视为故障。服务离线时也不能依赖旧成功响应推断正常。数量校验通过不证明语义/顺序正确，字符统计不是官方计费或余额。

## 命名与依赖方向

所有业务指标固定使用中立前缀 `translation_`。实际服务放在 `service` 标签，不再把 HTTP 指标写死为 `deeplx_`，也不采用 `baidu_*` 指标名。

| `service` 值 | 含义 |
|---|---|
| `baidu_text` | 百度通用文本接口 |
| `baidu_nmt` | 百度模型接口，实际选择 `nmt` |
| `baidu_llm` | 百度模型接口，实际选择 `llm` |
| `baidu_model_default` | 未显式指定模型，使用上游默认值；不猜测实际模型 |
| `baidu_model_other` | 其他模型值归并为一个标签，不暴露请求里的模型字符串 |
| `deeplx` | DeepLX 接口 |

厂商负责解析模型和确定标签；缓存包装器转发同一身份，降级链按当前层标记。HTTP 请求可能调用多个服务，所以 HTTP 指标只有路由、方法、状态码标签，不能用启动配置替代实际调用服务。

```text
server / app / cache / provider
              ↓
       internal/metrics
              ↓
  标准库 + Prometheus client
```

`internal/metrics` 不导入项目业务包。它拥有进程级全局单例、独立 Registry 和抓取 Handler；业务包调用包函数，不各自注册指标，不使用 Prometheus 默认 Registry。可选结构能力 `MetricsService(model)` 用于透传服务身份，不改变核心翻译契约，也不创建循环依赖。

## 在线与重启口径

| 指标 | 含义 |
|---|---|
| `translation_service_online` | 当前进程能够提供指标时为 `1`，不是翻译厂商的健康探测 |
| `translation_uptime_seconds` | 从本进程监控初始化开始的秒数，与 `/healthz` 的 `uptime` 共用起点 |
| `translation_process_start_time_seconds` | 本进程监控初始化的 Unix 时间戳 |

**重启程序或容器后，运行时长从零重新计时，所有业务 Counter/Gauge 重新初始化。** 第一次抓取时已经经过少量启动时间，通常是略大于零。重复抓取、重复构造 HTTP Server 都不会重置计时或累计注册。

离线后程序无法继续返回 `0`，Prometheus 应使用自身的 `up` 判断目标是否可抓取。运行时长不从 Prometheus 历史数据或 Redis 恢复。Prometheus 已存储的历史不会因重启而删除，累计量趋势用 `rate`/`increase` 处理 Counter 重置。

## 请求、调用与结构校验

| 指标 | 标签 | 统计口径 |
|---|---|---|
| `translation_http_requests_total` | `route,method,code` | 完成的 HTTP 请求，包含 401、413、404 与恢复后的 500；排除 `/metrics`、`/healthz` |
| `translation_http_request_duration_seconds` | `route,method` | HTTP 完成耗时 Histogram，包含校验、排队、缓存和降级 |
| `translation_upstream_requests_total` | `service,outcome` | 完成的实际 HTTP 调用；`success/error` 包含上游业务/解析错误的判定 |
| `translation_upstream_request_duration_seconds` | `service` | 单次上游尝试至解析结束的耗时 Histogram，排除限流等待和重试退避 |
| `translation_upstream_characters_total` | `service` | 实际尝试发送的清洗后 Unicode 字符数；换行计字符；失败、降级、重试分别计数 |
| `translation_upstream_last_success_timestamp_seconds` | `service` | 最近上游成功响应的时间；还未包含调用方的节点数量校验 |
| `translation_invalid_results_total` | `service` | 百度批量结果被结构校验拒绝的次数，包括数量不符、空译文或无效结果 |

上游计数在发起 `client.Do` 后、调用完成时记录；提交字符数在 `client.Do` 前记录。发送前的输入校验失败、排队中取消、Redis 命中和共享进行中结果都不会增加上游调用量。网络错误时不保证百度已经收到请求，字符数只能表示**提交尝试规模**，不能当作官方计费字符数、余额或剩余额度。

一个 HTTP 批次可能命中缓存、访问多个降级层，或由不支持原生批量的服务逐条执行，不能把 HTTP 数量当作 API 调用量。DeepLX 每次实际重试单独统计，不调整其重试策略。

`outcome="success"` 不代表多节点结构通过：NMT 返回了可解析译文但合并了节点时，上游响应仍为成功，同时增加 `invalid_results_total` 并按现有策略降级。最终是否成功看翻译路由 HTTP 状态；译文准确性、顺序正确性不能由这些指标证明。

## 缓存与共享

| 指标 | 标签 | 统计口径 |
|---|---|---|
| `translation_cache_enabled` | `service` | 实际启用 Redis 包装器为 `1`，配置关闭或连接失败为 `0` |
| `translation_cache_lookups_total` | `service,mode,outcome` | 一次逻辑查找只计一次；`mode=single/batch`，`outcome=hit/miss` |
| `translation_shared_results_total` | `service,layer` | `layer=redis/provider` 的进行中结果复用，含共享错误，不含等待取消 |

缓存别名的多次 GET 不会重复增加逻辑查找量。读取失败、损坏或失效数据归为 miss。共享结果不算 Redis hit；结果已就绪但异步 SET 未完成时，复用也只增加 shared。Redis 关闭时不产生虚假的 miss，面板应结合 `cache_enabled` 显示“未启用”。

## 额度熔断、探测与降级

| 指标 | 标签 | 统计口径 |
|---|---|---|
| `translation_quota_circuit_open` | `service` | 当前层额度熔断为 `1`，正常为 `0` |
| `translation_quota_probe_in_progress` | `service` | 当前真实请求正在探测为 `1` |
| `translation_quota_next_probe_timestamp_seconds` | `service` | 最早可探测的 Unix 时间；未熔断时为 `0` |
| `translation_quota_probes_total` | `service,outcome` | 完成探测；`success/quota_exhausted/transient/invalid_result/permanent/canceled/interrupted` |
| `translation_fallback_total` | `service,reason` | 当前请求越过一层的次数；`quota_exhausted/transient/invalid_result/quota_open` |

只给启用月度降级的 text、nmt 层发布熔断状态，不给最终 llm 创建假熔断。状态随拥有者的互斥锁更新，保留现有按北京时间自然月、真实请求触发、绕过缓存的策略；抓取指标本身不会调用翻译或探测。

探测结果通过当前请求的数量、非空检查后，才清零熔断和下次探测时间并增加成功次数。无效或临时失败的探测保留熔断及当前可探测时间；额度和永久错误继续按现有规则推迟到下个月。异常退出也会清除“正在探测”。

`quota_open` 表示因为已熔断而跳过当前层，可能包含另一个请求正在探测时的跳过；不是又一次上游额度错误。临时错误与分段错误只对当前请求降级，不打开月度熔断。最终 llm 失败计入其上游错误和 HTTP 错误，没有不存在的下一层降级。

## 面板查询示例

最近 5 分钟各服务实际上游调用速率：

```promql
sum by (service) (rate(translation_upstream_requests_total[5m]))
```

仅翻译入口的 HTTP 成功率（无请求时无有效比例）：

```promql
(
  sum(rate(translation_http_requests_total{route=~"/translate/batch|/idea/v1/translate",code=~"2.."}[5m]))
  or 0 * sum(rate(translation_http_requests_total{route=~"/translate/batch|/idea/v1/translate"}[5m]))
)
/
sum(rate(translation_http_requests_total{route=~"/translate/batch|/idea/v1/translate"}[5m]))
```

各服务近 5 分钟 Redis 逻辑命中率（缓存关闭时结合 enabled 隐藏）：

```promql
(
  sum by (service) (rate(translation_cache_lookups_total{outcome="hit"}[5m]))
  or 0 * sum by (service) (rate(translation_cache_lookups_total[5m]))
)
/
sum by (service) (rate(translation_cache_lookups_total[5m]))
```

HTTP P95 耗时：

```promql
histogram_quantile(0.95,
  sum by (le, route) (rate(translation_http_request_duration_seconds_bucket[5m]))
)
```

各服务一小时提交尝试字符数：

```promql
sum by (service) (increase(translation_upstream_characters_total[1h]))
```

事件类指标在第一次事件后出现，不主动预建每个组合。没有事件时查询可能无序列，而不是故障；面板按需显示零。保留标准 `go_*`、`process_*` 运行时指标。标签不采集原文、译文、令牌、IP、原始路径、请求 ID、文本哈希或自由输入模型名。

## 验证范围

本地测试覆盖：重复创建 Server 不重复注册；401/413/404/500 统计和抓取排除；真实本地 HTTP 的 text → nmt → llm 标记、字符量和无效结果降级；Redis hit 与 ready-flight 复用区分；text/nmt 首次月度探测结果的状态同步；两个新子进程计数与运行时长重置。测试只用本地假上游，不消耗百度额度。

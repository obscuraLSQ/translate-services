# Translate Services

> 面向 KISS Translator 和 IDEA Translation 的 Go 自托管翻译网关，提供统一批量翻译、多级降级、分段校验、请求去重与运行监控。

网页翻译会产生大量长短不一的文本节点：客户端协议不同，上游可能合并或拆分句段，集中请求又容易触及频率和额度限制。本项目将协议适配、结果校验和厂商调用分开，优先保证译文能够可靠回填，并为个人本机使用提供可部署、可观察的翻译后端。

目前接入**百度通用文本、NMT 和 LLM**，支持按需启用 `Text → NMT → LLM` 降级链。网页节点提取与 DOM 回填由客户端负责，后端处理有序文本数组。

[快速开始](#快速开始) · [核心架构](#核心架构) · [批量可靠性](#批量可靠性节点边界与脏数据) · [降级与熔断](#多级降级与月度熔断) · [监控与持久化](#基础设施与可观测性) · [开发验证](#开发与可靠性验证)

## 快速开始

推荐使用本机 Docker Compose。准备 Docker Compose v2、可用的百度通用文本翻译 App ID/App Key，然后在仓库根目录操作。

### 1. 准备配置

首次使用，将模板复制为 `config.yaml`；已有配置时直接编辑，避免覆盖。

```sh
cp config.example.yaml config.yaml
```

在复制后的配置中填写以下字段，其余字段可先沿用模板：

```yaml
translation:
  service_type: baidu
  baidu_fallback_enabled: false
  baidu:
    app_id: "你的 App ID"
    app_key: "你的 App Key"
```

首次启动可只使用文本翻译。启用三级降级时，将 `baidu_fallback_enabled` 改为 `true`，并填写模板中的 `baidu_llm.app_id`、`api_key` 和有效 `base_url`；链内模型固定为 NMT、LLM。直接使用模型接口时选择 `service_type: baidu_llm`，通过 `baidu_llm.model_type` 选择模型。

`config.yaml` 和 `.env` 已加入 Git 忽略规则。程序必须读取有效配置文件，不会在读取失败时自动使用示例配置。

### 2. 启动服务

```sh
docker compose up -d --build
docker compose ps
```

Compose 一起启动翻译服务、Redis、Prometheus 和 Grafana，无需单独安装 Redis。打开 `http://127.0.0.1:60024/healthz` 检查进程是否可访问；健康接口不验证百度凭据或剩余额度。

### 3. 配置客户端

| 客户端 | 填写地址 | 配置要点 |
|---|---|---|
| KISS Translator | `http://127.0.0.1:60024/translate/batch` | 选择自定义接口并开启聚合，使用默认聚合协议时无需 Hook |
| IDEA Translation **3.9.3** | `http://127.0.0.1:60024/idea` | 选择 Google 翻译的自定义服务器，插件追加 `/v1/translate` |
| Grafana | `http://127.0.0.1:3000` | 自动打开中文仪表盘 |
| Prometheus | `http://127.0.0.1:9090` | 临时指标查询与抓取状态 |

本机部署默认仅发布回环地址。未设置 `ACCESS_TOKEN` 时不启用 HTTP 鉴权；设置后，KISS 需要发送 `Authorization: Bearer <token>`。IDEA 的专用 GET 入口因客户端限制跳过该鉴权，具体边界见 [IDEA 接入说明](docs/IDEA_TRANSLATION.md)。

KISS 的单节点模式也可通过 Hook 包装成一元素批次，见 [Hook 配置](docs/KISS_TRANSLATOR_HOOKS.md)。IDEA 目前有协议级 HTTP 回归测试，尚未完成插件内实测。

### 4. 验证一次翻译

以下为 bash 请求示例；配置令牌时还需附带 Authorization 请求头。此请求会调用所配置的翻译服务。

```sh
curl -X POST 'http://127.0.0.1:60024/translate/batch' \
  -H 'Content-Type: application/json' \
  -d '{"texts":["Hello","World"],"from":"en","to":"zh-CN"}'
```

响应结构示例，实际译文由上游决定：

```json
[{"text":"你好","src":"en"},{"text":"世界","src":"en"}]
```

完整配置与容器操作见 [本机部署](docs/DOCKER_LOCAL.md) 和 [配置模板](config.example.yaml)。直接开发需要 Go 1.25 或以上，准备配置后可执行 `go run .`。

## 核心架构

![客户端、协议适配与中立业务契约](docs/diagrams/core-data-flow.png)

协议转换存在于两个边界：HTTP 层理解客户端协议，Provider 理解厂商接口；中间统一传递 `BatchResult/Segment`。这样，KISS 无需经过 Google 响应对象，缓存和降级也不需要了解客户端格式。

| 层 | 承担职责 | 主动保留的边界 |
|---|---|---|
| `internal/server` | 请求解析、HTTP 响应、空节点保留和位置回填 | 不创建厂商实例，不实现百度清洗和额度规则 |
| `internal/translation` | 中立接口、分段结果和结构校验 | 仅依赖标准库，不包含 Google/KISS 响应类型 |
| `internal/service` | 验证输入，委托完整批次，验证结果 | 不隐式拆成单条，不返回部分成功批次 |
| `internal/provider/baidu` | 清洗、限制、聚合、签名/鉴权、响应解析及百度降级 | 厂商错误和分段规则留在厂商包内 |
| `internal/cache` | Redis 读写、有效性检查和相同请求合并 | 依赖中立契约，不依赖厂商实现 |
| `internal/app` | 创建实例、包装缓存、装配降级链及关闭共享资源 | 启动时装配，再由 main 注入 HTTP 层 |

### 单条客户端如何复用批量业务

IDEA 的一条 `query.text` 在入口转为一元素数组，经过同一套缓存、降级和结果校验，再在 HTTP 出口编码为 Google v1 JSON。单节点 KISS Hook 采用同样思路。

这里是**统一业务契约**：没有等待窗口，也不把多个 IDEA 请求收集成一个上游批次。项目当前没有跨请求微批处理，避免引入额外排队延迟、请求取消关联和错误分摊问题。

厂商必须实现 `TranslateBatch`；单文本也是一元素批次。厂商可以在自己的包内决定上游如何发送，公共层不再保留旧 Google 单条转换或通用逐条兜底。

代码：[服务契约](internal/translation/service.go) · [批量委托](internal/service/batch.go) · [IDEA 适配](internal/server/idea.go) · [依赖装配](internal/app/translation.go)。完整图解见 [核心架构](docs/CORE_ARCHITECTURE.md)。

## 批量可靠性：节点边界与脏数据

批量翻译的成功条件不仅是上游返回 HTTP 200，还需要结果能够逐项回填。

例如，客户端提交 `['<b>Hello</b>', ' ', 'World']`。百度准备阶段得到两个待译节点 `['Hello', 'World']`，再用换行合成一个 `q`。中间的空白节点保留原位置，不消耗本次上游翻译请求中的字符。

如果上游把两项合并为一段，直接按数组下标回填会丢失对应关系。项目将该层结果判为无效，启用降级时让**整个批次进入下一层**；不把合并结果强行分配给节点，也不缓存这份无效结果。

| 边界情况 | 处理方式 |
|---|---|
| 原始空白、清洗后为空 | 保留原文和位置，不提交该节点 |
| 节点内部带 HTML 残片或换行 | 百度包移除匹配的标签/实体，将段内空白折叠，再以换行连接节点 |
| 超过聚合大小限制 | 拼接后的 `q` 超过 2,000 个 Unicode 字符或 6,000 字节时拒绝；由客户端减小批次 |
| 一个节点被上游拆为多句 | 所有译文非空时，按返回顺序合并回这一个节点 |
| 多个节点数量不符、缺失或空译文 | 拒绝当前层结果；启用降级时切下一层，最终失败则返回错误 |

校验位于每层结果写缓存或用于解除熔断之前。后端只使用上游结构化分段，不按任意译文换行猜测边界，也不在批次失败后自动拆成单节点重试。

**能力边界：**数量一致不能证明顺序、语义和占位符一定正确。清洗规则也不是通用 HTML 解析器；项目不管理 DOM、不翻译完整 HTML 文件，不自动修复厂商的翻译质量问题。

代码：[百度准备与校验](internal/provider/baidu/baidu_batch.go) · [KISS 位置回填](internal/server/batch.go)。验证入口见 [可靠性验证](docs/RELIABILITY.md)。

## 多级降级与月度熔断

启用后按 `Text → NMT → LLM` 路由，优先使用前层；每层保留自己的缓存。Text/NMT 各维护一套额度状态，LLM 是最终兜底。

<details>
<summary>展开降级链、缓存与原始 Provider 的装配图</summary>

![独立缓存与绕缓存探测](docs/diagrams/core-fallback-chain.png)

</details>

| 当前层结果 | 当前请求 | 后续请求 |
|---|---|---|
| 有效完整结果 | 返回 | 继续优先使用该层 |
| 额度类错误 `54004` | 尝试下一层 | 记录当前层熔断，到期前跳过 |
| 临时网络错误、上游临时超时或 HTTP 408/502/503/504 | 请求上下文仍有效时尝试下一层 | 不打开月度熔断 |
| 数量不符或空译文 | 尝试下一层 | 不把结果错误当作额度耗尽 |
| 永久错误、请求取消或总超时 | 返回错误 | 不通过盲目重试掩盖问题 |

最终 LLM 失败直接返回，不继续增加隐式重试。某层因临时错误或数量不符被跳过，不影响下一次请求重新优先尝试该层。

### 为什么探测必须绕过缓存

缓存中的旧译文无法证明厂商额度已恢复。北京时间下一自然月开始后，首个实际到达该熔断层的请求直接调用原始 Provider；互斥锁只放行一个探测，其余并发请求继续走下一层。

![额度熔断与月度恢复](docs/diagrams/core-circuit-states.png)

只有首次探测结果通过数量及非空校验，才解除该层熔断。临时错误、无效结果或取消保留再次探测资格；额度或永久错误将探测推至下一月。永久错误和取消仍直接返回。图中的状态名对应现有状态字段，不是额外引入的通用熔断框架。

### 为什么不主动查询剩余额度

项目选择“错误反馈 + 真实请求按需探测”，不额外维护额度查询集成、定时任务和本地计费账本。这是面向个人使用的工程取舍，不代表厂商一定没有额度查询能力。

代价是：首次遇到额度问题仍需访问上游；重启后重新学习额度状态；不能提供实时余额或阻止超额计费的保证。`54004` 被项目按额度类错误处理，按月恢复属于使用场景假设，不等同于厂商统一承诺的免费额度重置。

代码：[状态选择、错误分流与恢复](internal/provider/baidu/baidu_fallback.go)。设计依据见 [架构决策](docs/DECISIONS.md)。

## QPS 保护与并发请求去重

网页上的多个节点会集中到达，失败后再重复发送还会增加上游压力。项目在调用前控制节奏，并合并重叠的相同请求。

- **适配器限速：**每个百度适配器串行发送，按约 100 ms 间隔节流，上限策略为 10 QPS；实际吞吐还受上游耗时影响。等待可被请求上下文取消。
- **进行中请求共享：**百度适配器合并相同文本、目标语言及兼容源语言的重叠调用，关闭 Redis 时仍然生效。
- **缓存写入窗口保护：**Redis 包装器共享从查询到翻译完成的结果，写入尚未结束时继续保留就绪记录，封住“结果已返回但缓存尚不可读”的窗口。

广播顺序为：**保存结果 → 广播并返回独立副本 → 异步 SET → 写入成功、失败或超时后删除记录**。等待者可单独取消；缓存写入失败不改变已经成功返回的译文。

这是每实例限速和进程内共享，不是跨实例、跨进程或按账号全局协调的 10 QPS。使用前需确认账户限制与当前策略匹配；当前没有可配置的账号级总限速。

代码：[百度运行时](internal/provider/baidu/baidu_runtime.go) · [缓存请求合并](internal/cache/flight.go)。两类 Map 的生命周期和边界见 [缓存说明](docs/BAIDU_CACHE_LIFECYCLE.md)。

## 基础设施与可观测性

Grafana 入口为 `http://127.0.0.1:3000`，自动加载中文仪表盘；`/metrics` 是 Prometheus 文本指标接口，图形展示由 Grafana 提供。

面板按实际调用层区分 Text/NMT/LLM，可查看 HTTP 成功率、耗时、上游调用与提交字符、Redis 命中、共享结果、降级原因、额度状态和探测结果。一批请求可能经过多层，因此不虚构一个唯一的“当前厂商”。字段口径见 [监控说明](docs/METRICS.md)。

| 数据 | 保存位置 | 重启后的行为 |
|---|---|---|
| 已完成译文 | Redis，默认 TTL 72h | Compose 使用 AOF/everysec 和命名卷，读取仍有效的数据 |
| 额度熔断、进行中请求 | 翻译进程内存 | 清空并重新建立 |
| 应用累计指标、运行时长 | 翻译进程内存 | 从新进程重新累计 |
| 已采集的监控历史 | Prometheus 数据卷 | 保留在配置的历史窗口内 |

调用/提交字符统计表示本服务观测到的请求尝试，不是百度官方账单或余额。进程在线也不等于上游翻译健康；日志只记录请求 ID、数量、语言、时长及错误分类，排除原文、译文和敏感请求细节。

部署使用多阶段构建、非 root 运行、运行时只读配置挂载、Redis 启动健康依赖、回环端口发布和日志轮转。Redis 不发布宿主机端口，配置 128-MB 淘汰阈值和 allkeys-lru。正常停机先停止 HTTP，再关闭共享缓存连接。

这套默认部署面向同一台电脑使用；IDEA 专用入口免鉴权、Grafana 匿名只读等配置不应直接照搬为公网部署方案。详见 [本机 Docker 部署](docs/DOCKER_LOCAL.md) 与 [日志边界](docs/LOGGING.md)。

## 开发与可靠性验证

测试使用本地 HTTP 模拟上游和可控 Cache 验证故障路径，不依赖真实百度额度。普通回归不会触发需要显式配置的在线测评。

```sh
go build ./...
go vet ./...
go test -race -count=1 ./...
python -m unittest discover -s scripts -p "test_evaluate_baidu_batch.py" -v
python scripts/validate.py .
```

`-race` 需要当前平台支持的 C 工具链与 CGO。[GitHub Actions CI](.github/workflows/ci.yml) 在 push、Pull Request 和手动触发时执行构建、`go vet`、全量竞态测试、Python 工具测试与项目文档校验。Go 版本读取 `go.mod`，Python 使用 3.13；测试不需要百度密钥或 Redis。开发文档改动后仍需检查链接、示例与实现一致性。

| 验证问题 | 回归证据 |
|---|---|
| 数量不符会不会误回填或误缓存 | [各层校验与 HTTP 降级](internal/provider/baidu/batch_test.go)、[批量缓存](internal/cache/batch_extension_test.go) |
| 探测有响应就会解除熔断吗 | [首次有效结果要求](internal/provider/baidu/batch_test.go)、[并发探测](internal/provider/baidu/baidu_fallback_test.go) |
| 并发相同请求会不会重复调用 | [共享、写入窗口、取消与副本隔离](internal/cache/concurrency_test.go) |
| 协议和基础设施会不会侵入业务 | [批量契约](internal/service/batch_test.go)、[装配与资源关闭](internal/app/app_test.go)、[IDEA 鉴权边界](internal/server/idea_test.go) |

逐项测试名、运行方式及测试不能证明的内容见 [可靠性验证索引](docs/RELIABILITY.md)。译文质量与真实样本评估见 [测评说明](docs/BAIDU_TEXT_EVALUATION.md)，小样本结论不作为整体翻译质量保证。

## 技术选型

| 技术 | 承担职责与取舍 |
|---|---|
| Go 1.25+ | 使用 context、互斥锁和通道管理请求取消与共享状态；保持单个服务进程 |
| Echo | 复用路由与中间件，协议处理留在 HTTP 层 |
| Redis / go-redis | 保存跨请求、跨进程重启的译文；增加的运行依赖由 Compose 一起管理 |
| Prometheus + Grafana | 分离指标采集与展示；额外容器换取故障和降级的可观察性 |
| Zerolog | 结构化元数据与请求关联；内容脱敏由项目明确约束 |
| YAML + 环境变量 | 文件提供基础配置、环境变量覆盖；HTTP 令牌仅从环境读取 |
| Docker Compose | 编排个人本机服务与数据卷，不引入集群控制面 |

依赖和版本见 [go.mod](go.mod)，模块职责见 [架构文档](docs/ARCHITECTURE.md)。`internal/translator` 仅保留迁移期兼容别名，新实现依赖底层契约。

## 扩展与后续计划

当前只有百度实现。后续按实际需求接入更多翻译厂商：在独立 Provider 包内实现 `TranslationService`，返回中立批量结果，并在 app 层装配；需要清洗或大小限制时实现可选 `BatchPreparer`。厂商的认证、聚合、错误语义和限制保留在自己的包内。

百度三级链仍是厂商专用策略，尚未实现通用跨厂商路由。后续新增服务时，再根据真实差异决定哪些策略值得抽象。

待完善事项包括更多多节点稳定性样本、按需新增厂商、开源许可证与贡献说明。跨请求微批处理、分布式熔断、部分结果修复及通用插件框架暂不纳入当前范围。

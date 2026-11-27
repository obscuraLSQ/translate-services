# Translate Services

一个用于网页文本节点翻译的轻量服务，支持百度和 DeepLX，提供 KISS 自定义批量接口 `/translate/batch` 与 IDEA Translation 专用 Google v1 文本接口 `/idea/v1/translate`，内建健康检查与 Prometheus 指标。网页节点提取与译文回填由客户端负责，后端不接收整份 HTML 文档或文件进行翻译。

## 特性

- **协议兼容**：支持 KISS 自定义批量协议和 IDEA Translation 3.9.3 Google v1 文本协议。
- **多提供商抽象**：通过 `internal/app` 选择并装配翻译后端，目前内置 DeepLX 和百度翻译。
- **稳健服务**：支持请求日志、超时、Body 限流、优雅停机与健康检查。
- **监控可观测**：内建 `/metrics`，Compose 自动配置 Prometheus 采集与 Grafana 中文监控仪表盘。

## 环境要求

- Go `1.25` 或以上。
- 可用的 DeepLX/第三方翻译服务（需有效 API Key）。

## 快速开始

本机 Docker 部署：已有有效的 `config.yaml` 时，启动 Docker 后在仓库根目录执行 `docker compose up -d --build`。KISS 使用 `http://127.0.0.1:60024/translate/batch`，IDEA 使用基地址 `http://127.0.0.1:60024/idea`。**监控仪表盘为 `http://127.0.0.1:3000`**，Prometheus 临时查询为 `http://127.0.0.1:9090`。端口仅发布到本机，默认不需要令牌；配置和日常操作见 [本机 Docker 部署](docs/DOCKER_LOCAL.md)。

直接运行 Go 程序：

```bash
# 1. 安装依赖
go mod download

# 2. 准备配置（可直接复制模板后编辑）
cp config.example.yaml config.yaml

# 3. 运行服务
go run .
```

> 默认监听 `:8080`。生产环境中建议使用 `CONFIG_FILE` 或环境变量管理密钥，避免将 Key 写死在仓库中。

## 配置说明

配置文件默认读取根目录 `config.yaml`，可通过 `CONFIG_FILE` 指定其他路径。配置文件不存在或读取失败时启动报错，不会自动加载示例配置。将 `config.example.yaml` 复制为本地 `config.yaml` 后填写翻译服务密钥；该本地文件已加入 Git 忽略规则。HTTP Bearer 鉴权令牌只从 `ACCESS_TOKEN` 环境变量读取，YAML 中的 `server.access_token` 不生效。核心字段如下：

```yaml
port: "8080"            # 服务监听端口，亦可用环境变量 PORT 覆盖
debug: false            # 控制日志级别
translation:
  service_type: baidu   # 一次性选择翻译厂商：baidu 或 deeplx
  api_key: "xxx"        # service_type=deeplx 时填写
  base_url: ""          # 可选，自定义 DeepLX/代理地址
  baidu:                 # service_type=baidu 时使用
    app_id: ""
    app_key: ""
    need_intervene: false
  baidu_llm:            # 独立的大模型翻译配置，使用 API Key 鉴权
    app_id: ""
    api_key: ""
    base_url: ""
    model_type: ""
    reference: ""
```

启用 HTTP 鉴权时，在启动服务的进程环境中设置 `ACCESS_TOKEN`。PowerShell：`$env:ACCESS_TOKEN = "your-token"`；bash：`export ACCESS_TOKEN="your-token"`。留空或未设置时不启用鉴权。

百度通用文本翻译在单个服务进程内串行请求，间隔至少 1 秒；单次文本不超过 2000 个 Unicode 字符和 6000 字节。浏览器插件会拆分长文本，直接调用接口时请自行控制长度。详见[百度接口说明](docs/baidu-translation-api.md)。

环境变量覆盖优先于文件，支持：

| 变量 | 作用 |
| ---- | ---- |
| `PORT` / `DEBUG` | 覆盖监听端口与调试开关 |
| `ACCESS_TOKEN` | 可选 HTTP Bearer 令牌；未设置或为空时不启用鉴权 |
| `TRANSLATION_SERVICE` / `DEEPLX_SERVICE` | 指定翻译后端类型 |
| `TRANSLATION_API_KEY` / `DEEPLX_API_KEY` | 配置 API Key |
| `TRANSLATION_BASE_URL` / `DEEPLX_BASE_URL` | 覆盖翻译后端地址 |
| `BAIDU_APP_ID` | 百度 AppID |
| `BAIDU_APP_KEY` | 百度翻译开放平台 AppKey |
| `BAIDU_NEED_INTERVENE` | 是否启用百度术语库（`true`/`false`） |
| `BAIDU_LLM_APP_ID` / `BAIDU_LLM_API_KEY` / `BAIDU_LLM_BASE_URL` | 百度大模型翻译 AppID、API Key 与接口地址 |
| `BAIDU_LLM_MODEL_TYPE` / `BAIDU_LLM_REFERENCE` | 百度大模型翻译自定义参数 |

## API 参考

### IDEA Translation 3.9.3

IDEA Google v1 文本接口为 `GET /idea/v1/translate`，配置基地址 `http://localhost:60024/idea`。协议、鉴权边界和响应说明见 [IDEA 接入说明](docs/IDEA_TRANSLATION.md)。

### `POST /translate/batch`（KISS Translator 文本接口）

百度通用文本、nmt 和 llm 均保留英文源语言 `en`（含 `en-US`、`en-GB` 别名），其他源语言提示统一改为 `auto`，由百度检测实际语言；KISS 单元素批次和 IDEA 文本请求同样适用，目标语言映射不变。此规则用于容忍插件源语言误判，不保证能解决所有 `58001` 语言方向错误。

遵循 [KISS 默认聚合协议](https://github.com/fishjar/kiss-translator/blob/a1279f2517bd478ef1dd93b941f9177094486cd4/custom-api_v2.md)：在插件中选择自定义接口，URL 填写完整的 `http://<主机>:<端口>/translate/batch`，开启聚合翻译，Request Hook 和 Response Hook 均留空。启用访问令牌时，在自定义请求头中配置 `Authorization: Bearer <token>`。

JSON POST 请求：

```json
{"texts":["Hello","World"],"from":"auto","to":"zh-CN"}
```

成功响应按输入顺序返回，数组下标就是批内对应关系：

```json
[{"text":"你好","src":"en"},{"text":"世界","src":"en"}]
```

`texts` 必须为非空字符串数组，`from` 省略时为 `auto`，`to` 必填且不能为 `auto`。空白节点原样回填，不调用上游。HTTP 层只执行通用协议、请求体限制和位置映射，清洗及厂商大小限制由可选 `BatchPreparer` 提供。

百度移除 HTML 标签和实体，将段内换行/空白折叠为空格，再用换行拼接；清洗后为空的节点原样回填。拼接后的文本最多 2,000 个 Unicode 字符且最多 6,000 字节，超限返回 400，请减小插件批次大小。缓存及降级链均保留该策略。DeepLX 保留各非空白节点的原文，包括标签、实体和内部换行，不受百度的聚合大小限制；仍受 HTTP 请求体和自身上游限制。

每层结果必须非空且每段译文非空。百度实际只有一个待译节点时，允许上游返回多段，按顺序用换行合并后回填；多个待译节点仍严格要求结构化结果数量匹配。IDEA 的单条文本请求也通过同一中立批量链路处理，再在 HTTP 边界适配为 IDEA Google v1 响应。启用百度降级时，校验失败让当前整批进入下一层，不标记额度耗尽；最终 llm 仍失败则返回 502。月度探测绕过缓存，首次结果必须经过相同归一化和校验才能解除该层熔断；失败时保持熔断并允许下次请求再探测。批量缓存保存归一化后的完整分段。该规则不增加重试，数量正确无法证明语义或顺序绝对正确，后端不会按任意译文换行猜测拆分。

DeepLX 暂时不维护。其接口现将上游失败或空结果作为翻译错误返回，不会再把原文伪装成成功译文；未增加新的重试或错误分类策略。

翻译链路使用与 KISS HTTP 协议无关的 `translation.BatchResult/Segment`：百度响应直接映射为分段结果，再由 Handler 输出 KISS 数组，不经过 Google `translation.Response`。DeepLX 逐条编排也直接返回中立结果。批量缓存使用 `batch-v2-` 命名空间，旧批量缓存不再命中并按原 TTL 过期。

Google v1 HTTP 适配仅保留给 IDEA Translation 3.9.3；KISS 不再使用该协议。详细取舍见 [批量翻译方案](docs/KISS_BATCH_TRANSLATION_PLAN.md)。

KISS 聚合和单条 Hook 配置见 [KISS Translator Hook 配置](docs/KISS_TRANSLATOR_HOOKS.md)：两种模式都发送到批量路由，单条请求包装为一个元素的 `texts`。Hook 本身不执行拆批重试。

采集数据重放和本次百度文本翻译测评见 [测评说明](docs/BAIDU_TEXT_EVALUATION.md)，工具输出 HTML 对照报告、Markdown 汇总及完整 JSON/JSONL 记录。

### 其他端点

| 方法 | 路径 | 描述 |
| ---- | ---- | ---- |
| `GET` | `/healthz` | 返回 `status` 与 `uptime`，供探活使用 |
| `GET` | `/metrics` | 暴露统一 Prometheus 指标，设置令牌时需要 Bearer 鉴权 |

IDEA Translation **3.9.3** 接入方式见 [专用说明](docs/IDEA_TRANSLATION.md)。

## 日志与监控

Redis 翻译缓存默认有效期为 3 天（`cache.ttl: "72h"`），缓存键按翻译厂商隔离，分别使用 `translate:baidu:`、`translate:deeplx:` 前缀。切换厂商后自动使用对应厂商的缓存，无需清理其他厂商缓存。已有共享缓存保留，但不会命中新厂商的缓存键；已有永久键不会因修改配置自动过期。

项目使用 Redis `SET` 写入缓存并指定 TTL，不配置 Redis 的磁盘持久化。是否启用 RDB 快照或 AOF 日志由 Redis 服务端配置决定，TTL 与磁盘持久化相互独立。

- 使用 Zerolog 记录结构化请求日志，自动附带 `request_id`。
- Echo 中间件提供 `2MB` Body 限制、`12s` 超时与 panic 恢复。
- `internal/metrics` 全局单例统一统计 HTTP、实际服务调用、字符数、缓存、降级及月度探测。业务指标统一用 `translation_` 前缀，以 `service` 标签区分实际服务；运行时长与内存计数随进程重启重置，见 [监控指标](docs/METRICS.md)。

## 项目结构速览

```
.
├── main.go                # 服务入口，加载配置并启动 Echo
├── internal/config        # 配置解析与校验
├── internal/app           # 厂商实例创建、缓存包装、降级链与资源生命周期
├── internal/server        # Echo 服务、路由、中间件与 Handler
├── internal/metrics       # 中立指标名、进程级 Registry 与跨包统计
├── internal/translation   # 底层翻译契约、响应类型与结构校验（仅依赖标准库）
├── internal/service       # 通用批量编排：原生批量或逐条调用
├── internal/provider/baidu # 百度文本、NMT/LLM 与额度降级
├── internal/provider/deeplx # DeepLX HTTP 适配器
└── internal/translator    # 迁移期兼容别名与转发入口
```

应用启动通过 `app.New` 创建完整翻译服务，再注入 `server.New`。HTTP 层不再创建厂商实例或连接 Redis；停机先停止 HTTP，再由 app 关闭共享缓存一次。

## 开发与测试

- 运行单元测试：`go test ./...`
- 自定义翻译提供商实现 `internal/translation.TranslationService`，可选实现返回中立结果的 `TextTranslationService`（顺序逐条编排）或 `BatchTranslationService`（原生批量）；在 `internal/app` 工厂中增加构造分支。厂商有清洗/输入限制时，可选实现 `BatchPreparer`，保持节点数量和顺序；缓存自动转发此能力。只有旧单条契约的提供商保留兼容适配。
- 提交前请确保 `go fmt ./...`、`go vet ./...` 能顺利通过，以维持代码质量。

## 部署建议

- 生产环境需通过环境变量或密钥管理服务注入 `TRANSLATION_API_KEY`。
- 搭配反向代理（Nginx、Caddy）处理 TLS，或直接将服务纳入容器编排（Docker/K8s）。
- 若放置在公网，建议额外接入认证/速率限制组件，防止滥用。

> 欢迎基于该服务扩展更多翻译后端，只需实现 `TranslationService` 接口并注册即可。

## 请求校验与访问控制

q 必填且最多 6000 个 Unicode 字符；sl、tl 必填，tl 不允许 auto（不区分大小写），非法参数返回 400。百度仍限制 2000 字符/6000 字节。

server.max_body_bytes 设置请求体最大字节数，默认 131072；包含编码开销，超限返回 413，无 Content-Length 同样受限。

环境变量 `ACCESS_TOKEN` 设置静态令牌。客户端发送 `Authorization: Bearer <token>`；非空令牌启用认证，除 `/healthz` 和 `GET /idea/v1/translate` 外所有接口均需认证，错误返回 401；留空或未设置时不启用鉴权。令牌不支持写入 YAML 或通过查询参数传递。

IDEA Translation **3.9.3** 的 Google 自定义服务器填写 `http://localhost:60024/idea`，插件自动请求 `/idea/v1/translate`。这个独立文本入口跳过 Bearer 鉴权，KISS 批量接口仍需鉴权；详见 [IDEA 接入说明](docs/IDEA_TRANSLATION.md)。

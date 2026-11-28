# 核心架构图

核对日期：2026-11-28。图示依据当前代码，覆盖客户端、协议适配、中立业务契约、百度降级链及月度熔断；公共契约已收敛为必需的批量接口。

[可编辑 Draw.io 源文件（包含三个页签）](diagrams/core-architecture.drawio)

## 1. 协议与业务解耦

![核心数据流](/docs/diagrams/core-data-flow.png)

- KISS 使用 `POST /translate/batch`，输入 `texts/from/to`，输出有序 `{text,src}` 数组；单节点 Hook 也提交一元素数组。空节点保留及原位置回填由 KISS Handler 负责。
- IDEA 使用 `GET /idea/v1/translate`，在 HTTP 边界把请求映射为一元素数组，再将中立结果编码为 Google v1 JSON。
- 两个入口均调用 `internal/service.TranslateBatch`，直接委托必需的批量能力，不再提供公共逐条兜底。内置 provider、缓存与降级链传递 `BatchResult/Segment`，无需先转换为 Google `Response`。
- `internal/translation` 定义底层契约；`server` 只依赖契约与编排。`internal/app` 创建 provider、包装缓存、装配降级链后，通过 `main` 注入 HTTP 服务。

蓝色双向箭头表示请求进入、结果或错误沿调用栈返回；紫色虚线表示启动时的依赖注入。

代码入口：[KISS](../internal/server/batch.go)、[IDEA](../internal/server/idea.go)、[通用编排](../internal/service/batch.go)、[中立结果](../internal/translation/result.go)。

## 2. 多级降级链与 Providers

![降级链与 Providers](/docs/diagrams/core-fallback-chain.png)

启用百度降级时，装配关系为 `F_text(C_text, raw_text, F_nmt(C_nmt, raw_nmt, C_llm))`：

- 当前层优先读取自己的 Redis 缓存，未命中才调用 provider；缓存键按 provider/model 隔离。
- Text 和 NMT 各有熔断器；下一层分别是 NMT、LLM。链内 NMT/LLM 固定模型，最终 LLM 失败直接返回。
- `C_text/C_nmt/C_llm` 是缓存装饰后的 provider。月度探测直接引用同一个底层原始实例 `raw_text/raw_nmt`，绕过译文缓存；不是另建一套业务协议。
- 百度 provider 自己完成文本清洗、换行聚合、厂商请求/响应转换及结果校验。多节点要求数量相等且每条非空；单节点允许合并上游句段。
- 校验在每层结果被缓存或用于解除熔断之前完成。无效批次只让当前请求降级，不把该层标为额度耗尽，也不拆成单条重试。

橙线表示按需进入下一层，紫色虚线是探测旁路，绿色虚线是缓存读写。工厂当前只创建百度文本或模型翻译实例。

代码入口：[链装配](../internal/app/translation.go)、[缓存装饰](../internal/cache/cached_service.go)、[百度批量准备及校验](../internal/provider/baidu/baidu_batch.go)。

## 3. 状态机与月度熔断

![熔断与月度探测状态机](/docs/diagrams/core-circuit-states.png)

`CLOSED/OPEN/PROBING` 是对 `exhausted/probing/nextProbe` 的可视化命名，不是新增枚举或通用熔断框架。

- 月额度错误 `54004` 才会使原本正常的 Text/NMT 层进入月度熔断；临时网络错误、无效结果只切换本次请求。其他永久错误及请求取消直接返回。
- 从北京时间下月 1 日 00:00 起，首个到达该层的真实请求触发无缓存探测；互斥锁仅放行一个，其余并发请求继续走下一层。没有后台定时探测任务。
- 只有首个探测结果通过数量和非空校验，才清除熔断、恢复该层优先级；不预测第二次及后续结果。
- 探测遇到临时错误、无效结果或取消时，保持已到期状态，允许下一次真实请求再探；额度或永久错误则将下次探测推至下一自然月。永久错误与取消仍直接返回，不因处于探测状态而自动降级。
- 高层可用时不调用或探测低层。熔断及进行中请求状态保存在进程内，与 Redis 译文缓存独立，重启后重置。

代码入口：[选择、记录及恢复状态](../internal/provider/baidu/baidu_fallback.go)。

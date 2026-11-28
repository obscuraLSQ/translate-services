# 百度请求去重与 Redis 译文缓存

核对日期：2026-11-28。当前两个 HTTP 入口都使用中立批量契约，单文本是一元素批次；旧 Google 单条缓存和别名扩展已删除。

**百度适配器的 Map 合并正在进行的上游调用；Redis 保存完成后的译文。Redis 包装器另有临时 Map，覆盖缓存查询、翻译和异步写入窗口。进程内 Map 随调用或写入结束删除，不保存全天历史译文。**

## 两种机制对照

| 对比项 | 百度适配器去重 | Redis 译文缓存 |
|---|---|---|
| 代码 | `internal/provider/baidu/baidu_recent_cache.go`、`baidu_runtime.go` | `internal/cache/batch.go`、`flight.go`、`redis.go` |
| 保存内容 | 进行中的调用、源语言条件、共享结果和广播通知 | 中立 `BatchResult/Segment`，保留各节点边界 |
| 存储位置 | 每个适配器实例的进程内 `flights` Map | 独立 Redis 服务 |
| 启用方式 | 始终存在；不依赖 Redis | `cache.enabled`；启动连接失败则不包装 |
| 身份 | 清洗后的 q 和百度目标语言；另检查源语言兼容性 | `batch-v2-<provider>` + 有序文本数组、请求语言、模型 |
| 生命周期 | `beginFlight` 到 `finishFlight`；正常成功/错误后广播并删除 | 默认 TTL 72 小时，由 Redis 管理过期 |
| 退出与重启 | 内存状态释放，重启为空 | 翻译服务只关闭连接；是否保留取决于 Redis 持久化 |

Redis 包装器另有 `batchFlights`：

- 相同文本数组、语言和模型的请求共享缓存查询与翻译；每个包装器独立，不跨进程协调。
- 先保存结果，再关闭通知通道广播；每个调用方得到独立副本。
- 广播发生在 Redis 写入之前。**异步 SET 尚未结束时保留 ready flight**，新请求可立即复用结果。
- SET 成功、失败或超时后才删除记录，默认写入超时 5 秒。失败允许下一次请求重新调用上游，不长期保留内存结果。
- 缓存命中或翻译错误不安排写入；加载 panic 会释放记录和等待者。等待者取消不取消首个请求。
- 不新增 TTL 扫描、LRU、后台任务或配置项。

## 请求链路

![请求链路与缓存边界](diagrams/baidu-cache-request-flow.png)

1. KISS `POST /translate/batch` 与 IDEA `GET /idea/v1/translate` 都转为中立批量请求。启用降级时，各层有自己的适配器和可选 Redis 包装器。
2. 包装器先合并相同请求，再查询 Redis。命中时校验段数与非空，直接返回。
3. 未命中、读取错误或缓存关闭时进入百度批量层。百度负责清洗、限制、换行拼接、调用和响应映射。
4. 百度适配器合并同 q、目标语言和兼容源语言的进行中请求，经过该实例的限速后访问上游。
5. 成功原始结果广播给适配器等待者，记录随调用结束删除。百度批量层仅对一个输入节点合并上游句段；多个节点严格验证数量。
6. 合法结果才进入包装器的有界异步 SET；批次失败不缓存部分结果。包装器 ready flight 持续到写入结束，覆盖底层记录删除而 Redis 尚不可读的窗口。
7. KISS 按原位置回填；IDEA 在 HTTP 出口生成 Google v1 JSON。两者使用同一批量缓存格式。

旧单条缓存和 `batch-v1-` Google 缓存不再读取或迁移，按原 TTL 过期；原本没有 TTL 的旧键不会自动消失。

## 广播顺序

| 到达时机 | 行为 |
|---|---|
| 翻译未完成 | 找到 flight，等待广播 |
| 已广播，Redis 尚未写完 | 找到 ready flight，立即取得译文 |
| 写入成功，flight 已删除 | Redis 命中 |
| 写入失败/超时，flight 已删除 | Redis 未命中时允许再次调用百度 |

## 生命周期与内存

![生命周期与内存处理](diagrams/baidu-cache-lifecycle.png)

正常路径不会积累全天历史 Key：适配器记录随调用结束删除；包装器记录最多延续到异步写入结束。条目数主要取决于并发、排队和待写入规模，不需要访问同一个 Key 才清理。Go Map 内部容量和垃圾回收会影响进程内存曲线，`delete` 不意味着操作系统立即回收内存；遇到持续增长仍需核对未结束调用和异常路径。

每天退出程序会释放进程内状态；电脑睡眠不等于退出。无需为了个人每天重启的场景增加清理协程。Redis 有意保存 TTL 内的历史译文，容量需由部署层控制。本机 Compose 已配置 AOF/everysec 持久化、命名卷和 128-MB allkeys-lru；翻译程序只传 TTL。

## 与月度探测的关系

Text/NMT 的探测使用同一个未包装 Redis 的适配器，防止旧译文被误判为额度恢复。适配器的进行中去重和限速仍生效。首个结果通过单节点归一化及数量/非空校验后，才解除月度熔断。额度状态独立于译文缓存，进程重启后重置。

## 代码与验证

- [适配器进行中调用](../internal/provider/baidu/baidu_recent_cache.go)、[百度运行时](../internal/provider/baidu/baidu_runtime.go)
- [百度批量准备及校验](../internal/provider/baidu/baidu_batch.go)
- [包装器共享、广播和释放](../internal/cache/flight.go)
- [批量缓存格式及异步写入](../internal/cache/batch.go)、[默认 TTL](../internal/cache/cached_service.go)
- [Redis 存储](../internal/cache/redis.go)、[装配及资源所有权](../internal/app/app.go)
- [可编辑 Draw.io 两页图](diagrams/baidu-cache-architecture.drawio)

`internal/cache/concurrency_test.go` 使用本地模拟上游和可控 Cache，覆盖 text/nmt/llm、一节点/多节点、关闭缓存、重叠请求、异步写入窗口、写入失败/超时、等待取消、副本隔离及错误/panic 后重试；不调用真实百度或 Redis。数量和首个探测结果校验由百度/HTTP 回归覆盖。

历史诊断在 `reports/baidu-text/20261115-cache-concurrency/`，只描述当时实现，不代表当前契约。当前检查：

```powershell
go test ./...
go test -race ./internal/cache ./internal/provider/baidu ./internal/server ./internal/app
python scripts/validate.py .
```

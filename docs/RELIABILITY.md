# 可靠性验证索引

核对日期：2026-11-28。本文将 README 中的边界承诺对应到现有测试。它不是生产可用性、翻译质量或性能基准报告；不添加新的运行能力。

## 运行方式

在仓库根目录执行：

```sh
go build ./...
go vet ./...
go test -race -count=1 ./...
python -m unittest discover -s scripts -p "test_evaluate_baidu_batch.py" -v
python scripts/validate.py .
```

业务回归以 `httptest` 模拟百度 HTTP 响应，并用内存中的可控 Cache 模拟命中、损坏和异步写入窗口；不需要真实百度凭据或 Redis。`examples/baidu_llm` 的在线测试需要显式运行配置，不属于默认离线验证。

只复现数量校验与首次探测规则：

```sh
go test ./internal/provider/baidu -run 'TestBatch(FallbackValidatesEveryTier|MonthlyProbeOnlyClearsAfterFirstValidResult)|TestBaiduBatchHTTPCountFallback' -count=1
```

`-race` 需要支持的 C 工具链和 CGO。首次编译缺少依赖时需要下载 Go 模块；测试本身不调用真实百度。[GitHub Actions CI](../.github/workflows/ci.yml) 在 Ubuntu 24.04 上执行这些检查，Go 版本来自 `go.mod`，Python 使用 3.13。工作流使用只读仓库权限，不注入百度凭据、不启用 `-live`；同一分支有新提交时取消旧运行。

## 场景、预期与代码证据

| 场景 | 应保持的行为 | 测试与文件 |
|---|---|---|
| 通用批量委托 | 一次传递完整有序输入和选项，不逐条拆发 | `TestBatchPreservesNodesAndOptions`，[service](../internal/service/batch_test.go) |
| 输入为空或已取消 | 调用 Provider 前拒绝 | `TestBatchRejectsInvalidInputBeforeProvider`，[service](../internal/service/batch_test.go) |
| 单节点返回多句 | 只在一个输入节点内合并非空句段，不修改原结果 | `TestBatchSingleNodeJoinsOnlyNonemptyTranslations`，[baidu](../internal/provider/baidu/batch_test.go) |
| 多节点被合并、拆分或出现空译文 | 各层结果先校验，失败再切下一层 | `TestBatchFallbackValidatesEveryTier`、`TestBaiduBatchHTTPCountFallback`，[baidu](../internal/provider/baidu/batch_test.go) |
| 返回了部分有效译文 | 不把部分结果缓存为成功批次 | `TestInvalidBatchDoesNotCachePartialResults`，[cache](../internal/cache/batch_extension_test.go) |
| 中间层因数量失败跳过 | 不把前层可用额度永久标为耗尽 | `TestBatchMismatchWithExhaustedNMTKeepsTextAvailable`，[baidu](../internal/provider/baidu/batch_test.go) |
| 首个跨月探测结果无效 | 保持熔断；首次结果有效才恢复优先级 | `TestBatchMonthlyProbeOnlyClearsAfterFirstValidResult`，[baidu](../internal/provider/baidu/batch_test.go) |
| 探测并发到达 | 当前层只放行一个探测，其余请求使用下一层 | `TestBaiduFallbackAllowsOnlyOneConcurrentMonthlyProbe`，[fallback](../internal/provider/baidu/baidu_fallback_test.go) |
| 临时网络错误 | 本次切下一层，不打开月度额度熔断 | `TestBaiduFallbackUsesNextTierForTransientErrorsWithoutTrippingCircuit`，[fallback](../internal/provider/baidu/baidu_fallback_test.go) |
| 请求已经取消 | 不再调用下一层 | `TestBaiduFallbackDoesNotCallNextTierAfterContextCancellation`，[fallback](../internal/provider/baidu/baidu_fallback_test.go) |
| 探测调用发生 panic | 返回错误并清理探测状态，避免永久卡在 probing | `TestBaiduFallbackReturnsErrorOnProviderPanic`，[fallback](../internal/provider/baidu/baidu_fallback_test.go) |
| Redis SET 尚未完成 | 复用 ready flight，不再次调用上游 | `TestBaiduCacheConcurrentRequests`，[concurrency](../internal/cache/concurrency_test.go) |
| SET 成功、失败或超时 | 写入结束释放记录；失败后允许下一次重试 | `TestCacheFlightReleasedAfterWrite`，[concurrency](../internal/cache/concurrency_test.go) |
| 等待者取消、调用方修改译文 | 取消相互独立，响应副本不污染共享结果 | `TestCacheFlightWaiterCancellationAndResponseIsolation`，[concurrency](../internal/cache/concurrency_test.go) |
| 加载错误或 panic | 唤醒等待者并清理记录，允许后续重试 | `TestCacheFlightFailureReleasesWaitersAndAllowsRetry`，[concurrency](../internal/cache/concurrency_test.go) |
| KISS 空节点与单节点 | 保留位置，单节点经百度合并后正常缓存 | `TestKissDefaultBatchProtocol`、`TestBatchSingleTranslatableNodeJoinsAndCaches`，[HTTP](../internal/server/batch_test.go) |
| IDEA 专用免鉴权入口 | 仅注册的 GET 路由例外，不按 User-Agent 放行其他路由 | `TestIdeaAuthExemptionIsLimitedToRegisteredGETRoutes`，[IDEA](../internal/server/idea_test.go) |
| 多层共用 Redis | app 统一拥有连接并只关闭一次，探测仍引用原实例 | `TestApplicationSelectsProvidersAndOwnsSharedCache`、`TestApplicationFallbackDecoratesEachTierOnce`，[app](../internal/app/app_test.go) |
| 日志记录错误与成功结果 | 原文、译文和敏感细节不进入日志 | `TestTranslationLogsExcludeContentAcrossRoutesAndErrors`，[logging](../internal/server/logging_test.go) |

## 如何验证“拒绝一层”而不是只有最终成功

数量测试使用不同的模拟 Provider 结果，并核对各层调用次数及熔断状态。HTTP 模拟上游测试进一步覆盖从请求聚合、结构化解析到下一层返回的链路。首次探测测试控制时间和当前层结果，检查无效结果不会误清状态，不依赖真实时间走到下月。

缓存窗口测试通过通道阻塞写入，明确制造“首个调用已返回、SET 仍未完成”的时序，再检查上游调用次数和结果副本；它不是用睡眠碰运气的压力测试。

## 这些检查不能证明什么

- 数量与非空检查不能发现所有同数量重排，也不证明语义、占位符和译文质量正确。
- 本地模拟错误不等同于所有真实网络环境；未据此承诺生产 SLA、最大吞吐或精确费用节省。
- 首个探测成功只能证明当前结果有效，不预测第二次及后续调用。
- 进程内请求合并和互斥锁不提供跨实例或跨进程协调。
- 协议回归不等同于真实客户端端到端实测；IDEA 插件内验证仍未完成。

真实文本的小样本重放与质量对照见 [百度测评说明](BAIDU_TEXT_EVALUATION.md)。状态与部署边界见 [架构](ARCHITECTURE.md)、[缓存生命周期](BAIDU_CACHE_LIFECYCLE.md) 和 [本机部署](DOCKER_LOCAL.md)。

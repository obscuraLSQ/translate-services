# 翻译日志

日志只保存诊断元数据，DEBUG 也不输出原文、译文、摘要、IP、缓存键、完整请求地址、查询参数、凭据、上游响应体或原始错误字符串。panic 仅记录事件，不输出其值及堆栈。翻译响应和 Redis 缓存内容沿用原有行为。

## 字段与事件

| 事件 | 主要字段 | 含义 |
| --- | --- | --- |
| 单条翻译成功/失败 | `request_id`, `handler`, `provider`, `requested_sl`, `requested_tl`, `requested_model`, `input_chars`, `duration_ms`, `status` | 当前 HTTP 请求的结果；成功时还有 `detected_src`、`returned_segments` |
| 批量翻译成功/失败 | 同上，以及 `original_segments`, `submitted_segments`；成功时还有 `returned_segments`, `output_segments`, `local_segments` | 区分原始节点、实际提交节点、翻译结果和本地保留节点 |
| `upstream_response` | `request_id`, `provider`, `model`, `input_chars`, `returned_segments`, `duration_ms`, `success` | 实际调用的厂商/模型和上游解析结果；在批量归一化及数量校验之前记录 |
| `translation_cache` | `request_id`, `provider`, `model`, `mode`, `cache_hit` | 各层已启用缓存的命中/未命中；缓存关闭和月度探测绕过缓存时不产生该事件 |
| `translation_shared_flight` | `request_id`, `shared_flight` | DEBUG 级别，表示复用同一缓存包装器内的进行中或待写入结果，没有独立查询 Redis |
| `translation_tier_failed` | `request_id`, `provider`, `model`, `fallback_reason`, `fallback`, `probe` | `quota_exhausted`、`transient`、`invalid_result` 或 `permanent`；`fallback` 表示是否尝试下一层 |
| `translation_tier_recovered` | `request_id`, `provider`, `model`, `probe` | 首次有效月度探测结果通过校验，恢复该层优先级 |
| `http_request` | `request_id`, `method`, `route`, `status`, `duration_ms` | DEBUG 记录成功访问，WARN/ERROR 记录失败；只使用已注册路由模板，未匹配请求记为 `unmatched` |

`provider` 在 Handler 事件里是装配后的服务名，如 `BaiduFallback` 或 `cached-Baidu`；实际命中的层应查看同一 `request_id` 的缓存/上游事件。`requested_model` 是请求/通用配置指定的模型，`model` 是相应调用层使用的值；直接模型模式为空时可由适配器的 `model_type` 补足。缓存事件中的模型为缓存调用参数。

字符数按 Unicode 字符统计。单条 Handler 的 `input_chars` 为客户端提交原文长度；批量为准备后非空节点长度之和，不包含聚合分隔换行。百度 `upstream_response.input_chars` 为清洗后实际 `q` 的长度，包含节点间换行。命中缓存时不会产生新的上游事件，因此这些统计不能直接作为账单或付费调用次数。

批量 `returned_segments` 在 Handler 中是最终有效节点结果数；上游事件中的同名字段是解析到的原始分段数。单节点多句合并后两者可能不同。数量不符时不会记录批量成功；上游数量可由该请求的 `upstream_response` 查看。`output_segments` 是最终回填数组长度，包括本地保留的空节点；全空批次提交/返回段数均为 0。

失败日志可附加 `error_kind`、`provider_code`、`upstream_status`。只有错误类型提供数字信息时才记录错误码/状态，不解析自由文本消息。自定义厂商应沿用此规则，避免自行打印请求或响应正文。

示例：

```text
INFO 批量翻译成功 request_id=... handler=translate_batch provider=BaiduFallback original_segments=8 submitted_segments=6 returned_segments=6 output_segments=8 local_segments=2 input_chars=620 duration_ms=450 status=200
WARN translation_tier_failed request_id=... provider=cached-Baidu provider_code=54004 fallback_reason=quota_exhausted fallback=true probe=false
```

已有历史日志不会自动清理。本次规则仅约束此后的应用日志；反向代理等外部组件的访问日志需各自配置。

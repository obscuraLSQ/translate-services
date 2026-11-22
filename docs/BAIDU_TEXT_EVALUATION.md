# 百度翻译网页样本测评

## 本次结果（2026-11-12）

通过本地 `/translate/batch` 重放根目录 `1.json`、`2.json`、`3.json` 的 78 个原始批次。测评进程明确使用 `baidu`，关闭缓存与 fallback，没有修改配置文件，没有调用 nmt 或 llm。

78 批全部返回 HTTP 200，原始节点、实际提交段数、经过接口校验的返回段数均为 78，数量差值 0；数量匹配率与有效完整批次率均为 100%，调用错误 0。规范化 q 合计 23,118 个 Unicode 字符、23,220 个 UTF-8 字节；HTTP 总耗时 39,604.68 ms，平均 507.75 ms/批。

全部采集批次只有一个节点。因此本次证明这些样本能通过批量接口逐条翻译回填，**不能证明多个节点合并时的分段稳定性，也不是译文质量评分**。本次没有改变原始批次、合并不同网页内容或追加单条质量对照调用。

## 百度大模型 NMT（2026-11-12）

同一批 78 个请求随后通过本地 `/translate/batch` 对百度大模型 `model_type=nmt` 重放。运行进程确认 `service_type=baidu_llm`、`model_type=nmt`，并关闭 fallback 与缓存；没有重排或重组批次，没有自动重试。

78 批全部返回 HTTP 200，提交 78 段、校验返回 78 段，数量匹配率与有效完整率均为 100%，错误 0。提交 23,118 个 Unicode 字符、23,220 字节；HTTP 总耗时 35,594.44 ms，平均 456.34 ms/批。

Markdown 报告：`reports/baidu-text/20261112-nmt/baidu_llm_nmt_report.md`。同目录保留逐批 `batches.jsonl` 和完整 `baidu_llm_nmt_report.json`；本次未生成 HTML。

## 百度大模型 LLM（2026-11-13）

同一批 78 个请求通过本地 `/translate/batch` 对 `service_type=baidu_llm`、`model_type=llm` 重放，关闭 fallback/cache，保留配置中的 reference。没有重组批次或自动重试；服务日志确认 78 次上游请求均为 llm，没有其他模型调用。测评后已停止临时服务，未修改配置文件。

68 批返回 HTTP 200 且通过数量/非空校验，10 批因段数不符返回 HTTP 502；数量匹配率和有效完整率均为 68/78（87.18%）。提交 78 段，已观测返回 89 段，差值 +11，未知计数批次 0。这里的 89 包含错误消息中明确给出的被拒绝段数，最终成功回填节点只有 68 个。

`1.json` 的 29 批和 `2.json` 的 32 批全部成功。`3.json` 仅 7/17 成功：第 2 批提交 1 段、返回 3 段；第 1、6、7、8、11、13、14、15、16 批各提交 1 段、返回 2 段。后端拒绝这些结果，未猜测合并或按下标回填。响应只保留数量错误，无法从本次记录对照被拒绝的原始译文。

提交 23,118 个 Unicode 字符、23,220 字节；HTTP 总耗时 136,256.08 ms，平均 1,746.87 ms/批。失败仍可能消耗额度，字符数不等于账单。以上仅是当前配置与样本的单次结果，未评分翻译质量，单节点样本仍不能证明多节点聚合稳定性。

Markdown 报告：`reports/baidu-text/20261113-llm/baidu_llm_report.md`。同目录保留 `baidu_llm_report.json` 和 `batches.jsonl`，已核对 78 条请求、输入哈希及逐批记录一致；未生成 HTML。

## LLM 单节点拆段复核与兼容（2026-11-13）

对历史失败样本 `3.json#2` 额外调用一次 llm，保持原清洗、语言及 reference，直接记录百度原始响应。HTTP 200，耗时 1,721.936 ms；上游再次返回三段，其 `src` 按顺序直接拼接与提交 q 完全一致。人工检查为正常的句子拆段，未见重复翻译或附加说明。

这份历史离线验证记录时，系统还提供百度 Google 兼容单条路由。单节点批量及该单条路由都允许将一个实际待译节点的多个非空译文按顺序换行合并；多节点仍严格校验，空段仍失败。缓存包装器也执行单条归一化。记录的两个待译节点收到三段时仍报数量错误。当前 KISS 已统一改为 `/translate/batch`，IDEA 用独立的 `/idea/v1/translate`；本报告不是当前端点清单，也未重跑全部 78 批。

本地复核报告：`reports/baidu-text/20261113-llm-single-node/single_node_review.md`；同目录的 `raw_sample.json` 保留脱敏请求和完整百度响应，`replay_result.json` 保留离线验证结果。临时调用程序已清理，没有新增生产日志输出原文或译文。

## 文本翻译报告文件

文本翻译本地结果位于 `reports/baidu-text/20261112-text/`：

- `baidu_text_batch_report.html`：独立 HTML，文件汇总、逐批耗时和可展开的原文/清洗文本/译文对照。
- `baidu_text_batch_report.md`：汇总、逐批统计、全部翻译内容对照。
- `baidu_text_batch_report.json`：输入文件 SHA-256、完整请求、响应、错误、耗时与计数依据。
- `batches.jsonl`：每个请求完成后立即追加的原始测评记录。

报告包含用户采集的网页内容，只保存在本地；生成目录已排除 Git 跟踪。文档仅记录汇总，不复制网页全文或凭据。

## 重放命令

先在单独终端启动本地服务。使用现有的配置来源和令牌，仅对测评进程禁用缓存和降级，防止把其他层结果当成文本翻译结果：

```powershell
$env:TRANSLATION_SERVICE = "baidu"
$env:BAIDU_FALLBACK_ENABLED = "false"
$env:CACHE_ENABLED = "false"
go run .
```

另一个终端中运行，`ACCESS_TOKEN` 填后端访问令牌，不是百度密钥。运行将真实消耗翻译额度，每个采集批次仅请求一次，不做自动重试。

```powershell
$env:ACCESS_TOKEN = "<后端访问令牌>"
python "scripts/evaluate_baidu_batch.py" "1.json" "2.json" "3.json"
```

工具兼容这些文件的独立 `//` 注释行和连续多个 JSON 数组，保留文件、页组、页内批次及来源 URL；不会重组采集的批次。默认输出到带时间戳的 `reports/baidu-text/` 子目录。它不会读取或保存百度凭据，也不会记录 Authorization 请求头。

测评百度大模型 NMT 时，确认服务为 `service_type=baidu_llm`、`model_type=nmt`，并关闭 fallback/cache。使用独立输出目录运行：

```powershell
python "scripts/evaluate_baidu_batch.py" "1.json" "2.json" "3.json" `
  --markdown-only --provider-label "百度大模型 NMT" --report-name "baidu_llm_nmt" `
  --output-dir "reports/baidu-text/20261112-nmt"
```

测评 LLM 时改用 `BAIDU_LLM_MODEL_TYPE=llm`，其余隔离条件相同：

```powershell
python "scripts/evaluate_baidu_batch.py" "1.json" "2.json" "3.json" `
  --markdown-only --provider-label "百度大模型 LLM" --report-name "baidu_llm" `
  --output-dir "reports/baidu-text/20261113-llm"
```

从保存的 JSON 离线重新生成报告**不会再次调用翻译接口**；加 `--markdown-only` 可跳过 HTML：

```powershell
python "scripts/evaluate_baidu_batch.py" `
  --render-json "reports/baidu-text/20261112-text/baidu_text_batch_report.json" `
  --output-dir "reports/baidu-text/20261112-text" --markdown-only
```

## 统计边界

- 原始节点数：每个请求 `texts` 的长度。实际提交段数：沿用后端清洗，移除标签/实体、折叠段内空白后仍非空的节点数。清洗后为空的节点由后端本地原样保留。
- 接口成功返回的数组包含本地保留节点，因此 HTTP 返回节点数与实际待译结果分开记录。成功结果只能推知后端校验/归一化后的有效段数；单节点的多个译文可能已合并，不能推知百度原始段数。失败时可记录错误中明确给出的被拒绝段数；两种口径不构成上游原始段数总计。重放工具未获得百度原始 `trans_result`，原始响应需独立采样。
- 数量错误导致 502 时，从明确的 `expected N segments, got M` 记录 M；网络、额度和其他错误的段数若不可观测则记为未知，不能记成 0，也不能声称某层合并/拆分。
- 数量匹配率：已证实匹配的批次 / 有非空提交段的所有批次；未知计数和失败同样留在分母。另记录已观测批次内的匹配率及未知计数数量，避免网络错误掩盖统计含义。
- 有效完整率：请求成功、数量匹配、所有待译节点的译文非空、本地保留节点原样返回的批次 / 所有批次。数量正确和译文非空分别检查。数量不匹配时不猜测原文与译文的位置对应。
- 耗时是客户端单次 HTTP 全程，包含本地服务及百度等待时间；不包含批间延迟。提交字符和字节按规范化 q 计算，含段间换行，只反映请求规模，不替代账单。
- 接口响应不标明 provider 或缓存命中情况；复跑时必须由操作者确认服务配置。若开启 fallback，工具无法从最终结果还原每层全部调用和被拒绝的译文，不能用于独立服务对比。

工具测试（使用本地模拟服务，不调用百度）：

```powershell
python -m unittest discover -s "scripts" -p "test_evaluate_baidu_batch.py" -v
```

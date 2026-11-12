# 百度翻译服务降级与质量评估方案

> 方案范围更新（2026-11-09）：个人使用场景的首版以 [KISS 批量翻译最小方案](KISS_BATCH_TRANSLATION_PLAN.md) 为准。下文的节点级补译、全量占位符保护和质量评估保留为后续扩展设想，不属于首版必做内容。

## 实施状态

- 已实现：结构化业务错误、通用文本 → nmt → llm 三级额度降级、前两层独立按北京时间自然月探测，以及分服务/模型缓存。
- 待实现：合并文本节点的稳定 ID、漏译检测、部分节点补翻译，以及质量评测和新增指标。

## 目标

百度通用文本翻译额度耗尽后自动切换到模型接口的 nmt，nmt 耗尽后再切换到 llm。项目后续需要保留合并文本的节点边界，以识别未翻译内容并只对这些内容补翻译。

方案目标：

- 按通用文本 → nmt → llm 顺序处理额度耗尽；
- 准确识别空结果、漏译、错位和格式损坏的节点；
- 尽量只将异常节点交给大模型，控制成本和延迟；
- 对切换前后的准确性、完整性、延迟和成本进行可量化比较。

## 总体链路

```text
文本节点
  -> 分配稳定节点 ID，保护标签和占位符
  -> 合并为一个请求
  -> 百度通用翻译
  -> 校验响应
       ├─ 正常：返回结果
       ├─ 配额错误：整批交给 nmt，nmt 配额耗尽后交给 llm
       └─ 部分节点异常：只将异常节点交给百度大模型
  -> 按节点 ID 合并结果
```

百度通用翻译和百度大模型翻译继续保持独立适配器，由组合服务负责路由和降级，不把切换逻辑直接写入某个具体适配器。

## 错误码和熔断

百度响应中的 `error_code` 已解析为 `BaiduAPIError`；`errors.As` 和 `IsBaiduQuotaExhausted` 可识别 `54004`。通用文本翻译和大模型翻译均使用该错误类型。

```go
type BaiduAPIError struct {
    Code    int
    Message string
}
```

当前仅将明确的 `54004` 作为额度耗尽错误，不将参数错误、限流、文本超长或网络错误误判为配额耗尽。配置入口为：

```yaml
translation:
  service_type: baidu
  baidu_fallback_enabled: true
  baidu:
    app_id: "<general-app-id>"
    app_key: "<general-app-key>"
  baidu_llm:
    app_id: "<llm-app-id>"
    api_key: "<llm-api-key>"
    base_url: "<llm-endpoint>"
```

也可用 `BAIDU_FALLBACK_ENABLED=true` 开启。配置校验要求通用翻译及大模型翻译的凭据齐全。额度数值按账户权益核对：通用文本翻译每月 100 万免费字符，大模型翻译 100 万测试字符；代码不硬编码额度。

已实现的降级状态：

1. 正常状态优先调用百度通用翻译；
2. 收到配额错误后，将通用翻译标记为 `quota-exhausted`；
3. 当月余下请求使用 nmt；若 nmt 也返回 `54004`，独立熔断 nmt 并切换到 llm；
4. 北京时间下个自然月，路由到各已熔断层的首个真实请求绕过缓存探测该层；每层只允许一个并发探测。高优先级层健康时不调用或探测低优先级层；
5. 只有返回有效 `trans_result` 才恢复该层优先级；响应可不含 `error_code`，若包含 `52000` 则按成功码处理；
6. 额度或不可恢复错误的失败探测推迟到下个自然月；临时网络故障仅对当前请求使用下一层，并保留下次真实请求的探测资格。取消、总请求超时和 panic 不继续降级。

不发送固定短文本探测。降级模式固定第二层 `model_type=nmt`、第三层 `model_type=llm`，请求模型参数和配置的 `model_type` 不改变该顺序；直接提供商模式仍使用原有模型选择。最终 llm 即使返回 `54004` 也不设熔断，错误直接返回。状态仅保存在进程内，重启或多实例可能再次尝试已耗尽层。通用文本和 nmt 的探测均使用原始实例绕过缓存，普通请求分别使用各层的缓存。

## 节点合并和结果校验

合并文本时必须保留稳定节点 ID，不能只依赖普通换行或数组下标。例如：

```text
⟦NODE:001⟧First sentence⟦/NODE⟧
⟦NODE:002⟧Second sentence⟦/NODE⟧
```

处理流程：

1. 保存原始节点 ID、原文、顺序和 HTML/变量占位符；
2. 合并前保护标签、变量、URL、数字等不可翻译内容；
3. 调用翻译服务；
4. 按节点 ID 拆分响应；
5. 检查节点数量、顺序、占位符和结果完整性；
6. 按节点 ID 合并最终结果。

节点应标记为“疑似未翻译”的情况包括：

- 译文为空或只有空白；
- 译文与原文归一化后完全相同，且原文包含明显可翻译文字；
- 返回节点数量与请求节点数量不一致；
- 保护占位符缺失、重复或被修改；
- 目标语言特征明显不符合预期；
- 返回内容发生节点错位或分隔符损坏。

“译文等于原文”不能作为唯一判断条件，因为专有名词、代码、数字和品牌名可能本来就不需要翻译。

## 降级策略

组合服务可以抽象为：

```go
type BaiduFallbackService struct {
    primary      TranslationService
    primaryProbe TranslationService // 绕过缓存
    fallback     TranslationService
}
```

处理规则：

```text
primaryResult = Baidu.Translate(batch)
failedNodes = ValidateAndCollectUntranslated(primaryResult, nodes)

如果 primary 返回配额错误：
    fallbackNodes = 全部节点
否则：
    fallbackNodes = failedNodes

llmResult = BaiduLLM.Translate(fallbackNodes)
MergeByNodeID(primaryResult, llmResult)
```

如果上游响应无法可靠保留节点边界，则不能准确判断单个节点是否漏译。此时应将整个合并批次交给大模型，或者重新按节点拆分请求。降级过程必须设置最大重试次数，避免异常结果造成无限递归。

## 缓存和指标

缓存键必须包含实际服务和模型，避免通用翻译结果覆盖大模型结果：

```text
provider=baidu
model=general
source=...
target=...
text_hash=...
```

大模型使用不同的 `provider` 或 `model` 值。额度错误、参数错误和未完成的结果不应写入成功缓存。

建议记录以下指标：

- `translation_requests_total{provider,model}`；
- `translation_fallback_total{reason}`；
- `translation_quota_error_total{provider,code}`；
- `translation_untranslated_nodes_total{provider}`；
- `translation_placeholder_error_total{provider}`；
- `translation_duration_seconds{provider,model}`；
- `translation_batch_size` 和批次字符数；
- 每千字符成本。

## 翻译质量比较

### 固定离线数据集

建立包含以下内容的固定数据集：

- 普通短句和长段落；
- HTML、变量和占位符；
- 专业术语和专有名词；
- 多语言和自动检测场景；
- 代码、数字和 URL；
- 真实出现过的漏译节点。

每条样本固定源文本、源语言、目标语言和参考译文，分别调用百度通用翻译、百度大模型翻译以及组合服务。测试时关闭缓存或隔离缓存。

记录成功率、P50/P95/P99 延迟、每千字符成本、额度错误率、未翻译节点率、占位符损坏率和重试率。

### 自动指标

有参考译文时可计算：

- BLEU：表面词序和词汇相似度；
- chrF：短文本和词形变化；
- COMET：语义翻译质量；
- 术语命中率；
- 占位符保留率；
- 节点完整率。

质量评估至少拆分为完整性、忠实度、流畅度、术语一致性和格式安全，不能只看单一 BLEU 分数。

### 人工盲测

评审者只看到原文和两个匿名译文，不知道服务来源。按 1～5 分评价准确性、流畅性、术语、格式和漏译情况，也可以直接进行成对比较：

```text
A 更好 / B 更好 / 基本相同
```

统计大模型相对通用翻译的胜率、平局率和失败率。

### 线上影子评估

对少量请求同时调用另一服务，但不影响用户实际返回结果。保存脱敏后的请求哈希、语言、节点数量、两种译文、延迟、错误码和校验结果，并设置采样比例、成本上限和数据保留期限。

## 实施顺序

1. 已完成：将百度错误码改为结构化错误；
2. 已完成：增加 `BaiduFallbackService`、配额熔断和月度真实请求探测；
3. 给合并节点增加稳定 ID 和占位符保护；
4. 增加节点完整性和未翻译检测；
5. 实现整批降级和部分节点降级；
6. 增加服务、模型、切换原因和质量指标；
7. 建立固定评测集和人工盲测流程；
8. 根据质量、延迟和成本数据确定默认服务策略。

核心原则是：服务切换负责选择翻译引擎，节点校验负责识别哪些内容确实没有翻译。只有保留节点边界，才能可靠地把未翻译内容交给大模型。

# DeepLX 兼容 AI 翻译接口 API 文档

## 接口简介

本项目提供一个与 DeepLX API 完全兼容的翻译服务，后端由强大的大型语言模型（LLM）驱动。它旨在为需要高质量、高兼容性翻译服务的开发者和用户提供一个无缝的替代方案。

此接口特别适合用于沉浸式翻译、Zotero等需要 DeepL 格式的场景，同时享受大模型带来的更佳翻译质量和灵活性。

**接口地址:** `https://translator.jayogo.com`

---

## API 文档

接口遵循 DeepLX 的规范，使用简单直观。您可以通过标准的 HTTP POST 请求与 API 进行交互。

### 请求结构

- **Method:** `POST`
- **Endpoint:**
  - 默认模型: `https://translator.jayogo.com/translate/{your_api_key}`
  - 指定模型: `https://translator.jayogo.com/translate/{your_api_key}/{model_name}`
- **Headers:**
  - `Content-Type: application/json`

### 支持的模型

通过在 Endpoint 中指定 `{model_name}` 参数，可以使用不同的 AI 模型进行翻译。

#### 按月不限量和按量均支持

这些模型的基础配置适用于"按月不限量"套餐。对于"按量付费"套餐，大部分模型共享这些配置，但部分模型（如 Gemini 1.5 Pro）在"按量额外支持"部分有更优惠的特定倍率。

| 模型名称 | 倍率（按月不限量套餐） | 说明 |
|---------|---------------------|------|
| `gpt-3.5-turbo` | 正常倍率 | 此模型为沉浸式翻译默认模型，本店的GPT-3.5模型针对翻译任务优化过，效果接近GPT-4，优于4o-mini，适合大部分翻译任务。（按量付费亦为此倍率） |
| `gpt-4o-mini` | 正常倍率 | （按量付费亦为此倍率） |
| `gpt-4o` | 10倍消耗 | _按月不限量套餐有使用限额，见下方注释。_（按量付费亦为此倍率，详情亦可见"按量额外支持"部分） |
| `gpt-4.1` | 10倍消耗 | _按月不限量套餐有使用限额，见下方注释。_（按量付费亦为此倍率） |
| `gpt-4.1-mini` | 正常倍率 | （按量付费亦为此倍率） |
| `gpt-4.1-nano` | 正常倍率 | （按量付费亦为此倍率） |
| `gpt-5-mini` | 正常倍率 | （按量付费亦为此倍率） |
| `deepseek-chat` | 正常倍率 | （按量付费亦为此倍率） |
| `gemini-1.5-flash-latest` | 正常倍率 | 最快的模型，质量尚可，但真的快。（按量付费亦为此倍率） |
| `gemini-1.5-pro-latest` | 10倍消耗 | **建议，翻译效果最好。** _按月不限量套餐有使用限额，见下方注释。_ 对于按量付费套餐，此模型有更优惠的3倍消耗率，请参见下方"按量额外支持"列表。 |
| `gemini-2.0-flash` | 正常倍率 | 翻译速度快，效果尚可，但是偶有幻觉 |
| `gemini-2.5-flash-nothinking` | 10倍消耗 | （按量付费亦为此倍率） |
| `gemini-2.5-pro-nothinking` | 20倍消耗 | 按月不限量套餐使用此模型，到额度后不再补充。（按量付费亦为此倍率） |

> **注意**：如果选择按月不限量套餐，将**有额外倍率的模型**使用到限额后（4000万token），套餐内不会额外补充额度。

#### 按量额外支持

以下为"按量付费"套餐额外支持的模型或提供的特定优惠倍率：

| 模型名称 | 倍率（按量付费套餐） | 说明 |
|---------|---------------------|------|
| `gemini-1.5-pro-latest` | 3倍消耗 | **按量付费套餐专享优惠倍率，效果最好且性价比高。** |
| `gpt-4o` | 10倍消耗 | 与上方列表中的倍率一致。 |
| `gpt-4-turbo` | 20倍消耗 | |
| `gpt-4` | 20倍消耗 | 不建议使用，又贵又难用，还慢 |
| `gemini-2.5-pro-nothinking` | 20倍消耗 | 与上方列表中的倍率一致。 |

> **提示**：
> - 本店的GPT-3.5模型针对翻译任务优化过，效果接近GPT-4，优于4o-mini，适合大部分翻译任务。
> - 对翻译质量要求特别高的用户，建议切换到 `gemini-1.5-pro-latest` 模型（目前翻译效果最好）。
> - 需要注意的是，模型的翻译质量各有所好，纯个人看法，各位可自行切换比对。

### 请求体 (JSON)

| 参数 | 类型 | 必需 | 描述 |
|------|------|------|------|
| `text` | string | 是 | 需要翻译的文本。可以包含换行符。 |
| `source_lang` | string | 否 | 源语言代码。如果留空，将由模型自动检测。推荐填写以获得更准确的结果。 |
| `target_lang` | string | 是 | 目标语言代码。 |

### 支持的语言代码

以下是一些常用的语言代码，理论上支持所有 DeepL 支持的语言。

| 代码 | 语言 | 代码 | 语言 |
|------|------|------|------|
| AR | 阿拉伯语 | BG | 保加利亚语 |
| BN | 孟加拉语 | CS | 捷克语 |
| DA | 丹麦语 | DE | 德语 |
| EL | 希腊语 | EN | 英语 |
| EN-GB | 英语 (英式) | EN-US | 英语 (美式) |
| ES | 西班牙语 | ES-419 | 西班牙语 (拉丁美洲) |
| ET | 爱沙尼亚语 | FI | 芬兰语 |
| FR | 法语 | HE | 希伯来语 |
| HI | 印地语 | HR | 克罗地亚语 |
| HU | 匈牙利语 | ID | 印度尼西亚语 |
| IT | 意大利语 | IW | 希伯来语 |
| JA | 日语 | KO | 韩语 |
| LT | 立陶宛语 | LV | 拉脱维亚语 |
| NB | 挪威语 (书面) | NL | 荷兰语 |
| NO | 挪威语 | PL | 波兰语 |
| PT | 葡萄牙语 | PT-BR | 葡萄牙语 (巴西) |
| PT-PT | 葡萄牙语 (葡萄牙) | RO | 罗马尼亚语 |
| RU | 俄语 | SK | 斯洛伐克语 |
| SL | 斯洛文尼亚语 | SR | 塞尔维亚语 |
| SV | 瑞典语 | SW | 斯瓦希里语 |
| TH | 泰语 | TR | 土耳其语 |
| UK | 乌克兰语 | VI | 越南语 |
| ZH | 中文 | ZH-HANS | 中文 (简体) |
| ZH-HANT | 中文 (繁体) | | |

---

## API 请求示例

### 请求头 (Headers)

```http
Content-Type: application/json
```

### 路由 (Endpoint)

**使用默认模型：**
```
POST https://translator.jayogo.com/translate/{your_api_key}
```

**使用指定模型：**
```
POST https://translator.jayogo.com/translate/{your_api_key}/{model_name}
```

示例：
- 默认模型：`https://translator.jayogo.com/translate/sk-xxxxxxxxxxxx`
- 指定模型：`https://translator.jayogo.com/translate/sk-xxxxxxxxxxxx/gemini-1.5-pro-latest`

### 请求参数 (Request Body)

```json
{
  "text": "Hello, world!",
  "source_lang": "EN",
  "target_lang": "ZH"
}
```

**参数说明：**

| 参数 | 类型 | 必需 | 说明 |
|------|------|------|------|
| `text` | string | ✅ 是 | 需要翻译的文本，可包含换行符 |
| `source_lang` | string | ❌ 否 | 源语言代码，留空则自动检测（建议填写以提高准确性） |
| `target_lang` | string | ✅ 是 | 目标语言代码 |

### 返回值 (Response)

**成功响应 (200 OK)：**

```json
{
  "alternatives": [],
  "code": 200,
  "data": "你好，世界！",
  "id": 8356681003,
  "method": "Free",
  "source_lang": "EN",
  "target_lang": "ZH"
}
```

**响应字段说明：**

| 字段 | 类型 | 说明 |
|------|------|------|
| `alternatives` | array | 备选翻译结果（通常为空数组） |
| `code` | int | 状态码，200表示成功 |
| `data` | string | 翻译后的文本 |
| `id` | int64 | 请求唯一标识ID |
| `method` | string | 翻译方法标识 |
| `source_lang` | string | 检测到或指定的源语言代码 |
| `target_lang` | string | 目标语言代码 |

---

## 错误处理

当请求失败时，API 会返回相应的 HTTP 状态码和错误信息。

常见错误码：
- `400` - 请求参数错误
- `401` - API密钥无效或未提供
- `429` - 请求频率超限
- `500` - 服务器内部错误

---

## 配置说明

### 沉浸式翻译配置要点

1. 将完整接口地址（包含API密钥）粘贴到API URL输入框
2. **必须设置**：每次请求最大段落数设置为 **100**
3. 可选：启用富文本翻译功能

### Zotero 配置要点

1. 在翻译设置中选择 "DeepLX(API)" 服务
2. 在接口配置中填入完整的接口地址（包含API密钥）
3. 保存配置后即可使用

---

## 注意事项

1. **API密钥安全**：请妥善保管您的API密钥（sk-开头），不要在公开场合泄露
2. **语言代码**：建议明确指定 `source_lang` 以获得更准确的翻译结果
3. **文本长度**：单次翻译的文本不宜过长，建议分段处理长文本
4. **请求频率**：请注意控制请求频率，避免触发限流

---

## 相关链接

- 在线文档: https://translate.ai.jayogo.com/translator.html
- 主页: https://translate.ai.jayogo.com/

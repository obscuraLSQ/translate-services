# `/translate_a/single` 谷歌兼容翻译接口

本文档说明项目提供的 `GET`/`POST /translate_a/single` 接口。接口对外使用谷歌翻译客户端常见的参数名和响应字段，服务端再根据 `translation.service_type` 配置选择百度、DeepLX 或其他翻译厂商。

## 请求

### 基本信息

| 项目 | 内容 |
| --- | --- |
| URL | `/translate_a/single` |
| 方法 | `GET`、`POST` |
| 请求类型 | GET 查询参数；POST JSON 或表单 |
| 成功状态码 | `200 OK` |

### JSON 请求

```http
POST /translate_a/single HTTP/1.1
Host: localhost:1188
Content-Type: application/json

{
  "q": "Hello, world!",
  "sl": "auto",
  "tl": "zh-CN",
  "dt": ["t"]
}
```

`dt` 是字符串数组。只需要普通翻译时可省略该字段，服务端会按 `["t"]` 处理。

### KISS Translator Google 自定义接口

在 KISS Translator 中使用 Google 自定义接口时，配置请求 URL 为 `http://<主机>:<端口>/translate_a/single?client=gtx&dj=1&dt=t&ie=UTF-8&q={{text}}&sl={{fromLang}}&tl={{toLang}}`。后端启用 `server.access_token` 后，Request Hook 需要把 KISS 接口的 Key 转成 Bearer 鉴权头：

```js
async (args, req = args.req) => {
  const url = args.url.replace("{{text}}", encodeURIComponent(args.texts[0]));
  const headers = { ...(req?.headers || {}) };
  headers.Authorization = `Bearer ${args.key}`;
  return { url, method: "GET", headers };
};
```

将 KISS 接口配置中的 Key 设置为后端 `server.access_token`（或环境变量 `ACCESS_TOKEN`）的相同值。后端已允许带 `Authorization` 的跨域预检请求（OPTIONS），实际 GET 仍会严格校验 token。该请求使用 GET 查询参数，不发送请求体；缺少 `sl` 时服务端按 `auto` 处理。KISS Translator 的 Response Hook 可读取 `sentences[0].trans` 和 `src`：

```js
async ({ res }) => ({
  translations: [[res?.sentences?.[0]?.trans || "", res?.src || ""]],
});
```

### 表单请求

```http
POST /translate_a/single HTTP/1.1
Host: localhost:1188
Content-Type: application/x-www-form-urlencoded

q=Hello%2C+world%21&sl=auto&tl=zh-CN&dt=t
```

表单或查询参数中的 `dt` 可以重复传递，例如：

```text
dt=t&dt=rm&dt=bd
```

### 请求参数

| 参数 | 类型 | 必填 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `q` | string | 是 | 无 | 待翻译文本，不能为空。 |
| `sl` | string | 否 | 空 | 源语言。`auto` 或空值表示由翻译服务自动检测。 |
| `tl` | string | 是 | 无 | 目标语言，例如 `zh-CN`、`en`、`ja`，不能为空。 |
| `dt` | string[] | 否 | `["t"]` | 要返回的数据段，见下文。JSON 使用数组；表单和查询参数可重复传递。 |
| `model` | string | 否 | 配置中的默认模型 | 指定翻译模型。当前请求体 JSON 支持该字段；省略时使用配置 `translation.model`。 |

对于非 JSON 请求，`q`、`sl`、`tl`、`dt` 从表单读取；`sl`、`tl`、`dt` 为空时还会从查询参数补充。`q` 和 `tl` 缺失分别返回 `MISSING_PARAMETER`。当前表单解析不读取 `model`，需要指定模型时请使用 JSON 请求。

### `dt` 数据段

| 值 | 含义 | 响应字段 |
| --- | --- | --- |
| `t` | 翻译文本 | `sentences` |
| `rm` | 音译信息 | `sentences[].src_translit`、`sentences[].translit` |
| `bd` | 词典信息 | `dict` |
| `qca` | 拼写检查 | `spell` |
| `ex` | 例句 | `examples` |

不同翻译厂商能提供的数据段可能不同。百度通用文本翻译主要提供 `t` 对应的翻译结果；其他字段是否有内容由当前适配器决定。未传 `dt` 时只请求翻译文本。

## 成功响应

```json
{
  "src": "en",
  "sentences": [
    {
      "orig": "Hello, world!",
      "trans": "你好，世界！",
      "backend": 1
    }
  ],
  "ld_result": {
    "srclangs": ["en"],
    "srclangs_confidences": [0.99]
  }
}
```

响应字段如下。标记为可选的字段在没有对应数据时不会返回。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `src` | string | 检测到的源语言代码。 |
| `sentences` | object[] | 句子翻译结果；请求包含 `t` 时返回。 |
| `sentences[].orig` | string | 原文。 |
| `sentences[].trans` | string | 译文。 |
| `sentences[].backend` | number | 后端标识，当前兼容响应通常为 `1`。 |
| `sentences[].src_translit` | string | 原文音译，请求包含 `rm` 且适配器提供时返回。 |
| `sentences[].translit` | string | 译文音译，请求包含 `rm` 且适配器提供时返回。 |
| `ld_result` | object | 语言检测结果。 |
| `ld_result.srclangs` | string[] | 检测到的源语言列表。 |
| `ld_result.srclangs_confidences` | number[] | 对应语言的置信度。 |
| `dict` | object[] | 词典结果，请求包含 `bd` 且适配器支持时返回。 |
| `spell` | object | 拼写检查结果，请求包含 `qca` 且适配器支持时返回。 |
| `alternative_translations` | object[] | 备选译文，适配器提供时返回。 |
| `examples` | object | 例句结果，请求包含 `ex` 且适配器支持时返回。 |

### 百度字段映射

接口层使用谷歌兼容字段，百度适配器调用百度接口时转换为百度字段：

| 本接口 | 百度请求字段 |
| --- | --- |
| `q` | `q` |
| `sl` | `from` |
| `tl` | `to` |

当 `sl` 为空或为 `auto` 时，适配器向百度使用自动检测语义。百度响应中的 `trans_result.data[].dst` 会转换为 `sentences[].trans`，原文转换为 `sentences[].orig`，检测语言转换为 `src`。

百度通用文本翻译适配器还会遵守请求限制：单次文本控制在约 2000 个 Unicode 字符以内、总请求体不超过约 6000 字节，并按标准版 QPS=1 在请求之间至少间隔 1 秒。网页翻译插件应在客户端或服务端先过滤无需翻译的文本，再按批次提交。

## 错误响应

错误统一返回 JSON：

```json
{
  "code": "MISSING_PARAMETER",
  "message": "missing required parameter: q",
  "details": {}
}
```

| HTTP 状态码 | `code` | 触发条件 |
| --- | --- | --- |
| `400` | `INVALID_REQUEST` | JSON 格式或请求体解析失败。 |
| `400` | `MISSING_PARAMETER` | `q` 或 `tl` 缺失、为空。 |
| `502` | `TRANSLATION_FAILED` | 上游翻译厂商返回错误或响应无法解析。 |
| `502` | `SERVICE_UNAVAILABLE` | 翻译服务返回空响应。 |

`details` 可能包含解析错误或上游错误信息，客户端应优先依据 `code` 判断错误类型，不要依赖具体错误文本。

## 调用示例

```bash
curl -X POST http://localhost:1188/translate_a/single \
  -H 'Content-Type: application/json' \
  -d '{"q":"Hello","sl":"auto","tl":"zh-CN","dt":["t"]}'
```

通过表单调用：

```bash
curl -X POST http://localhost:1188/translate_a/single \
  -H 'Content-Type: application/x-www-form-urlencoded' \
  --data-urlencode 'q=Hello' \
  --data-urlencode 'sl=auto' \
  --data-urlencode 'tl=zh-CN' \
  --data-urlencode 'dt=t'
```


# 百度翻译开放平台接口参数说明

本文仅针对百度翻译开放平台（`fanyi-api.baidu.com`），不适用于百度智能云机器翻译接口（`aip.baidubce.com`）。

## 通用文本翻译

### 请求地址

```http
GET|POST https://fanyi-api.baidu.com/api/trans/vip/translate
```

接口统一使用 UTF-8 编码。`q` 需要参与签名，但生成签名时不能先进行 URL 编码；发送 GET 请求时再对参数进行 URL 编码。

### 请求参数

| 参数 | 位置 | 必填 | 说明 |
| --- | --- | --- | --- |
| `q` | Query/Form | 是 | 待翻译文本，UTF-8 编码。按当前项目策略，单次不超过 2000 个 Unicode 字符，同时不超过 6000 字节。 |
| `from` | Query/Form | 是 | 源语言代码，例如 `en`；可使用 `auto` 自动检测。 |
| `to` | Query/Form | 是 | 目标语言代码，例如 `zh`。 |
| `appid` | Query/Form | 是 | 百度翻译开放平台 APPID。 |
| `salt` | Query/Form | 是 | 随机数，由调用方生成。 |
| `sign` | Query/Form | 是 | 32 位小写 MD5 签名，计算方式为 `md5(appid + q + salt + appkey)`。 |
| `needIntervene` | Query/Form | 否 | 是否启用自定义术语库，`1` 启用，`0` 或不传表示不启用。 |

### 签名示例

```text
sign = md5(appid + q + salt + appkey)
```

签名原文必须使用 UTF-8 的原始 `q`，不能先 URL 编码；请求发送时再对参数进行 URL 编码。

### GET 请求示例

```text
https://fanyi-api.baidu.com/api/trans/vip/translate?q=apple&from=en&to=zh&appid=APP_ID&salt=65478&sign=SIGN
```

### 返回结果

成功响应通常包含：

```json
{
  "from": "en",
  "to": "zh",
  "trans_result": [
    {
      "src": "apple",
      "dst": "苹果"
    }
  ]
}
```

错误响应通常包含 `error_code` 和 `error_msg`，例如签名错误为 `54001`。

大模型翻译使用独立接口和 API Key 配置，不复用本节通用文本翻译的
`app_id`/`app_key` 签名配置。

## 是否支持网页翻译

### 通用文本接口不支持直接保留 HTML

百度开放平台文档明确说明：通用文本翻译会把输入内容整体视为可翻译字符，不能保证 HTML 标签原样保留。直接提交 HTML 源码时，不能依赖接口返回结构完整、标签未被翻译或破坏。

网页实时翻译应采用以下流程：

1. 解析 HTML，提取文本节点。
2. 跳过 `script`、`style`、`code` 等不应翻译的节点。
3. 将文本节点内容提交给通用文本翻译接口。
4. 将 `trans_result[].dst` 写回原文本节点。
5. 保留原始标签、属性、链接和页面结构。

`needIntervene` 只用于自定义术语库，不是 HTML 保留或网页翻译开关。

### 文档翻译 API 支持 HTML 文件

百度翻译开放平台另有文档翻译 API，支持 `html` 和 `htm` 文件格式。它适合上传完整 HTML 文件并获取文档翻译结果，不等同于通用文本翻译接口。详见[文档翻译 API](https://fanyi-api.baidu.com/doc/22)。

## 当前项目配置对应关系

当前项目的百度适配器使用本文的百度翻译开放平台接口，配置示例：

```yaml
translation:
  service_type: baidu
  baidu:
    app_id: "your-baidu-app-id"
    app_key: "your-baidu-app-key"
    need_intervene: false
```

通用文本翻译地址固定为百度开放平台官方地址，无需在 YAML 中配置。百度大模型翻译使用独立的 `translation.baidu_llm.app_id`、`base_url`、API Key、`model_type` 和 `reference` 配置；请求体中的 `appid` 使用该独立 AppID。

`app_id`、`app_key` 用于生成每次请求的 `sign`；`need_intervene` 为 `true` 时会发送 `needIntervene=1`。

### 当前项目的请求限制

百度适配器串行发送请求，两次请求开始时间至少间隔 1 秒；等待时支持上下文取消。缓存命中不调用百度，不占用这个请求间隔。该限制作用于单个后端进程共享的百度实例；若多个服务或应用共用同一个 AppID，需要统一控制总请求频率。

单次 `q` 按 Unicode 字符计数，上限为 2000，同时保留 6000 字节保护。超过任一限制的直接接口请求会被拒绝；浏览器插件先拆分长文本，再顺序翻译并拼接结果。这是本项目采用的请求策略，不表示平台套餐的全部配额限制。

浏览器插件参考了 [hit_translate](https://github.com/Choi-sungjin/hit_translate/tree/10b3110b8254abb1ca602f824f10cda9c2e4d2d2) 的队列与长文本切分思路：`background.js` 使用字符数和条目数控制批次（默认 1600 字符、12 条），`pdf-extract.js` 的 `splitLongParagraph` 优先按句切分。该项目的模型接口支持数组批量翻译，没有可直接复用的百度适配器或 1 QPS 限速实现；本项目仍逐段调用百度通用文本接口。

## 官方文档

- [通用文本翻译：接入技术指南](https://fanyi-api.baidu.com/doc/23)
- [文档翻译 API](https://fanyi-api.baidu.com/doc/22)

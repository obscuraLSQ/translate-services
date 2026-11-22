# IDEA Translation 3.9.3

在 Translation 插件设置中选择 Google 翻译，启用自定义服务器，填写：

```text
http://localhost:60024/idea
```

填写服务基地址即可。3.9.3 会自动追加 `/v1/translate`，实际访问 `GET /idea/v1/translate`。KISS 使用独立的 `/translate/batch` 批量协议。

| 客户端入口 | 协议 | 配置了 `server.access_token` 时 |
|---|---|---|
| IDEA 3.9.3：`GET /idea/v1/translate` | Google v1 查询参数和响应对象 | 跳过 Bearer 鉴权 |
| KISS：`POST /translate/batch` | `{texts,from,to}` → `[{text,src}]` | 必须提供 Bearer 令牌 |

免鉴权按精确路由和 GET 方法决定，不检查 User-Agent、`client` 或 Google 的 `key` 参数。这个入口对所有能访问该地址的客户端开放，不能验证调用者确实是 IDEA。其他 `/idea/*` 路径没有免鉴权特权。

最小请求示例：

```http
GET /idea/v1/translate?query.text=hello&query.source_language=en&query.target_language=zh-CN
```

后端读取 `query.text`、`query.source_language` 和 `query.target_language`，源语言缺失时使用 `auto`，沿用单条输入校验、请求大小限制和超时。它调用同一个已装配的翻译服务，使用相同的默认模型、缓存及百度额度降级链。响应适配为插件需要的 `translation`、`sourceLanguage`、`sentences`、`detectedLanguages` 等字段；仅提供文本翻译，不补造词典和音标数据，不支持插件的 HTML 文档翻译或 TTS。

核对官方 3.9.3 源码：[请求路径与参数](https://github.com/YiiGuxing/TranslationPlugin/blob/v3.9.3/src/main/kotlin/cn/yiiguxing/plugin/translate/trans/google/GoogleTranslator.kt)、[响应结构](https://github.com/YiiGuxing/TranslationPlugin/blob/v3.9.3/src/main/kotlin/cn/yiiguxing/plugin/translate/trans/google/GoogleTranslation.kt)、[基地址拼接](https://github.com/YiiGuxing/TranslationPlugin/blob/v3.9.3/src/main/kotlin/cn/yiiguxing/plugin/translate/trans/google/GoogleTranslateAPI.kt)。本地 HTTP 测试覆盖协议适配、鉴权隔离、输入/大小校验、上游空响应及日志脱敏；尚未在 IDEA 插件内实测。

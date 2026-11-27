# KISS Translator Hook

KISS 的聚合与单条请求统一发到 `POST /translate/batch`。单条请求也以单元素 `texts` 数组发送，不再调用 Google 单条路由。

- URL：`http://<服务地址>:60024/translate/batch`
- API Key：填写服务进程的 `ACCESS_TOKEN` 环境变量值；未启用令牌时留空

**Request Hook**

```javascript
async (args) => {
  const { texts, toLang } = args;
  if (!Array.isArray(texts) || texts.length === 0 ||
      texts.some((text) => typeof text !== "string")) {
    throw new Error("待翻译文本必须为非空字符串数组");
  }
  if (!toLang) throw new Error("缺少目标语言代码 toLang");

  const base = args.url.split(/[?#]/)[0]
    .replace(/\/+$/, "")
    .replace(/\/translate\/batch$/, "");
  const headers = { "Content-Type": "application/json" };
  if (args.key) headers.Authorization = `Bearer ${args.key}`;

  return {
    url: base + "/translate/batch",
    method: "POST",
    headers,
    body: {
      texts,
      from: args.fromLang || "auto",
      to: toLang,
    },
  };
};
```

**Response Hook**

```javascript
async ({ res, texts }) => {
  if (!Array.isArray(res) || res.length !== texts.length) {
    throw new Error("聚合译文数量不符");
  }
  return {
    translations: res.map((item, index) => {
      if (typeof item?.text !== "string" ||
          (item.text.trim() === "" && texts[index]?.trim() !== "")) {
        throw new Error("聚合结果缺少有效译文");
      }
      return [item.text, item.src || ""];
    }),
  };
};
```

后端响应是按输入顺序排列的 `[{"text":"译文","src":"en"}]`。原始空白或清洗后为空的段落会原样回填。Hook 不负责重试拆批；百度降级在服务端以整批处理并校验各层结果。

访问令牌启用时，请求 Hook 将与服务端 `ACCESS_TOKEN` 相同的插件 API Key 作为 `Authorization: Bearer <token>` 发送。访问控制、请求体上限和百度批次限制仍由后端执行。

本地校验：`node scripts/test_kiss_hooks.cjs`，不访问真实翻译服务。

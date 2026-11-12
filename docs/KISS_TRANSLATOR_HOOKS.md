# KISS Translator 自定义接口 Hook

后端的 `POST /translate/batch` 同时兼容 KISS Translator 的聚合与非聚合模式。两种模式使用同一组 Hook：非聚合模式的 `args.texts` 通常只有一个元素，聚合模式包含当前批次的多个元素。

## 配置

- URL：`http://<服务地址>:60024/translate/batch`
- 聚合翻译：按需开启或关闭
- API Key：填写后端 `server.access_token`；未启用访问令牌时留空

Request Hook：

```javascript
async (args) => {
  const headers = { "Content-Type": "application/json" };
  if (args.key) headers.Authorization = `Bearer ${args.key}`;

  return {
    url: args.url,
    method: "POST",
    headers,
    body: {
      texts: Array.isArray(args.texts) ? args.texts : [args.texts || ""],
      from: args.fromLang || "auto",
      to: args.toLang,
    },
  };
};
```

Response Hook：

```javascript
async ({ res }) => {
  const items = Array.isArray(res)
    ? res
    : (Array.isArray(res?.translations) ? res.translations : null);

  if (!items) throw new Error("批量接口返回格式错误");

  return {
    translations: items.map((item) => {
      if (typeof item?.text !== "string") {
        throw new Error("批量接口结果缺少 text");
      }
      return [item.text, item.src || item.from || ""];
    }),
  };
};
```

Hook 不拼接文本，也不构造 `segments`。后端需要保留数组边界来校验每层结果数量。聚合请求的输入总量仍受百度 2,000 Unicode 字符/6,000 字节限制，超限时应在 KISS 中减小批次。

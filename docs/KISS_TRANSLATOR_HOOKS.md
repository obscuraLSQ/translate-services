# KISS Translator 自定义接口 Hook

同一组 Hook 支持两条路由：开启聚合时使用 `POST /translate/batch`；非聚合模式（如关闭聚合后的划词、页面翻译或客户端单条重试）使用 `POST /translate_a/single`。按 Request Hook 的 `args.useBatchFetch` 判断模式，不能按 `texts.length` 判断：聚合请求也可能只有一个节点。

## 配置

- URL：`http://<服务地址>:60024/translate/batch`（也可填服务根地址）
- 聚合翻译：按需开启或关闭
- API Key：填写后端 `server.access_token`；未启用访问令牌时留空

访问令牌由下面 Hook 的 `args.key` 读取，无需修改代码；文档示例中不要填写实际凭据。

Request Hook：

```javascript
async (args) => {
  const texts = args.texts;
  if (!Array.isArray(texts) || !texts.length ||
      texts.some((text) => typeof text !== "string")) {
    throw new Error("待翻译文本必须为非空字符串数组");
  }
  if (!args.toLang) throw new Error("缺少目标语言代码 toLang");

  const base = args.url.split(/[?#]/)[0]
    .replace(/\/+$/, "")
    .replace(/\/(translate\/batch|translate_a\/single)$/, "");
  const headers = { "Content-Type": "application/json" };
  if (args.key) headers.Authorization = `Bearer ${args.key}`;

  const batch = args.useBatchFetch === true;
  if (!batch && texts.length !== 1) {
    throw new Error("非聚合模式必须只有一个节点");
  }
  return {
    url: base + (batch ? "/translate/batch" : "/translate_a/single"),
    method: "POST",
    headers,
    body: batch ? {
      texts,
      from: args.fromLang || "auto",
      to: args.toLang,
    } : {
      q: texts[0],
      sl: args.fromLang || "auto",
      tl: args.toLang,
      dt: ["t"],
    },
  };
};
```

Response Hook：

```javascript
async ({ res, texts }) => {
  const items = Array.isArray(res)
    ? res
    : (Array.isArray(res?.translations) ? res.translations : null);

  if (items) {
    if (items.length !== texts.length) throw new Error("聚合译文数量不符");
    return {
      translations: items.map((item) => {
        if (typeof item?.text !== "string") {
          throw new Error("聚合结果缺少 text");
        }
        return [item.text, item.src || item.from || ""];
      }),
    };
  }

  if (texts.length !== 1 || !Array.isArray(res?.sentences) ||
      !res.sentences.length ||
      res.sentences.some((sentence) =>
        typeof sentence.trans !== "string" || !sentence.trans.trim())) {
    throw new Error("单条接口返回格式错误或译文为空");
  }
  return { translations: [[
    res.sentences.map((sentence) => sentence.trans).join("\n"),
    res.src || "",
  ]] };
};
```

Hook 不拼接待译节点，也不构造 `segments`。后端聚合链路直接使用中立的 `BatchResult/Segment`，HTTP 层映射为 KISS 的 `[{text,src}]`，不构造 Google `translation.Response`。只有单条 Google 兼容路由返回 `{sentences,src,...}`。

不开 Hook 时，仅聚合模式可直接使用 `/translate/batch` 的默认协议；KISS 默认非聚合请求发送 `{text,from,to}`，不能直接交给此路由。上述 Hook 才能让同一自定义接口配置同时使用两种模式。

后端百度降级仍按 text → nmt → llm 整批执行，每层数量/非空校验通过才接受结果；最终失败返回错误，不在后端自动逐节点重试。客户端若切换为非聚合重试，Request Hook 会选择 Google 单条路由。Hook 本身只构造/解析请求，不执行失败重试；插件是否自动拆批取决于实际版本和调用方，不能仅凭 Hook 保证。个人使用可关闭聚合后重试失败节点，避免隐式增加上游调用。

Hook 无法仅凭一个节点识别“划词”或“单节点聚合”。划词若复用开启聚合的配置，且插件仍传入 `useBatchFetch=true`，会走单节点批量请求；若要求划词固定走 Google 路由，应为划词选用关闭聚合的接口配置。

使用百度时，聚合请求仍受 2,000 Unicode 字符/6,000 字节限制，超限时应在 KISS 中减小批次；DeepLX 不套用百度清洗和大小限制，非空白节点按原文提交。空白及百度清洗后为空的节点会原样回填，因此 Response Hook 允许批量结果为原始空白，不把它误判为上游空译文。

核对依据：[自定义接口文档](https://github.com/fishjar/kiss-translator/blob/a1279f2517bd478ef1dd93b941f9177094486cd4/custom-api_v2.md)、[Hook 参数源码](https://github.com/fishjar/kiss-translator/blob/a1279f2517bd478ef1dd93b941f9177094486cd4/src/apis/trans.js)。该版本 Response Hook 未传入 `useBatchFetch`，因此按响应结构选择解析方式。

本地核验示例：`node scripts/test_kiss_hooks.cjs`；只检查路由、请求/响应和鉴权，不调用真实服务。

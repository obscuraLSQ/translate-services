# Translate Services 浏览器插件

这是一个同时适用于 Chrome 和 Edge 的 Manifest V3 扩展。它使用当前项目的 `/translate_a/single` 接口翻译网页文本，并直接替换原文，不提供双语显示。

## 使用方式

1. 启动后端服务，确认 `/translate_a/single` 可访问。
2. 打开 `chrome://extensions` 或 `edge://extensions`，开启“开发者模式”。
3. 选择“加载已解压的扩展程序”，选择本 `extension/` 目录。
4. 打开插件的“设置”，填写后端地址、源语言和目标语言。
5. 在网页上点击插件图标，再点击“翻译当前页面”。

如果提示“无法连接翻译服务”，先在浏览器打开配置的后端地址加 `/healthz`，例如 `http://localhost:8080/healthz`。必须返回状态为 `ok` 的 JSON；如果后端运行在其他机器或端口，需要在设置页填写浏览器实际可访问的地址。使用自签名 HTTPS 证书时，先在浏览器中打开并信任该证书。

插件会扫描可见文本节点，跳过脚本、样式、代码、表单控件、隐藏节点和 URL。翻译完成后，页面中新插入的文本会通过 `MutationObserver` 自动处理。

## 后端要求

默认请求 `http://localhost:8080/translate_a/single`，请求体为 JSON：

```json
{"q":"Hello","sl":"auto","tl":"zh-CN","dt":["t"]}
```

后端需要返回包含 `sentences[].trans` 的谷歌兼容响应。百度、DeepLX 或其他厂商由后端配置决定，插件不直接接触厂商密钥。

## 限制

- 浏览器禁止内容脚本运行的页面（例如浏览器设置页、扩展商店页面）无法翻译。
- 目前按文本节点进入 Service Worker 队列，优先在句子或空白边界分段；队列用换行合并多个单行节点，每个请求控制在约 1600 个 Unicode 字符和 6000 字节以内。Service Worker 串行发送请求，启动间隔至少 1 秒，并保留最多 500 条会话缓存。页面内容较多时需要等待。
- 页面翻译是直接替换原文，停止翻译不会恢复已经替换的内容；刷新页面可恢复原文。

## 实现参考与验证

参考 [hit_translate](https://github.com/Choi-sungjin/hit_translate) 的队列与长段落拆分思路：其 `background.js` 按字符数、条目数分批，`pdf-extract.js` 优先按句子拆分长段落。该项目使用模型接口接收文本数组，没有百度通用文本接口的每秒一次限速实现。本扩展根据百度的单文本参数独立实现分段与串行调度，不直接复用其模型批量请求协议。

运行 `node --test extension/translation.test.cjs` 可验证请求间隔、Unicode 分段和停止翻译行为。

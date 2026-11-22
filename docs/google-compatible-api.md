# Google 单条兼容接口状态

旧的 `/translate_a/single` 接口已移除。当前对外协议为：

- KISS 单条或批量文本：统一使用 `POST /translate/batch`，单条文本放入单元素 `texts` 数组。
- IDEA Translation 3.9.3：使用专用 `GET /idea/v1/translate`，这是项目保留的唯一 Google v1 HTTP 适配器。

本文件保留用于旧链接跳转说明。请查看 [KISS Hook 配置](KISS_TRANSLATOR_HOOKS.md) 或 [IDEA 接入说明](IDEA_TRANSLATION.md)。
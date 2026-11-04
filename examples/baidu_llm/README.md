# 百度模型翻译真实接口测试

从仓库根目录运行：

```powershell
go test ./examples/baidu_llm -run TestBaiduLLMDocumentInjection -live -v -count=1
```

默认读取根目录 `config.example.yaml` 的 `translation.baidu_llm` 配置，支持
`BAIDU_LLM_*` 环境变量覆盖。也可通过 `CONFIG_FILE` 指定配置文件的绝对路径。

测试直接发送报错原文（保留 `<i1>` 标签），使用 `from=auto`、`to=zh`，
包含 `appid` 及配置中的 `model_type`、`reference`，仅使用 Bearer 鉴权。
输出脱敏请求体、HTTP 状态和响应，用于定位 `58001`；业务错误会使测试失败。
这是直接接口诊断，不经过服务中的 HTML 清洗、Redis 或请求合并。

普通 `go test` 默认跳过；`-live` 会发送真实请求并消耗平台额度。

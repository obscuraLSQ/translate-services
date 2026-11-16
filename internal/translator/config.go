package translator

// TranslationServiceConfig 翻译服务配置 (统一的配置接口喵)
type TranslationServiceConfig struct {
	APIKey   string // API 密钥
	BaseURL  string // 基础 URL（可选）
	Timeout  int    // 超时时间（秒）
	Baidu    BaiduConfig
	BaiduLLM BaiduLLMConfig
}

// BaiduConfig 包含百度翻译开放平台的配置。
type BaiduConfig struct {
	AppID         string
	AppKey        string
	NeedIntervene bool
	BaseURL       string
}

// BaiduLLMConfig 是百度大模型翻译接口的独立配置，使用 API Key 鉴权。
type BaiduLLMConfig struct {
	AppID     string
	APIKey    string
	BaseURL   string
	ModelType string
	Reference string
}

package baidu

// Config configures the general text translation adapter.
type Config struct {
	AppID         string
	AppKey        string
	NeedIntervene bool
	BaseURL       string
}

// LLMConfig configures both nmt and llm adapters.
type LLMConfig struct {
	AppID     string
	APIKey    string
	BaseURL   string
	ModelType string
	Reference string
}

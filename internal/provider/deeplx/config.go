package deeplx

// Config contains only DeepLX adapter settings. Timeout is in seconds.
type Config struct {
	APIKey  string
	BaseURL string
	Timeout int
}

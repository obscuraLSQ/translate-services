package httpclient

import (
	"net/http"
	"time"
)

// New 创建带连接池优化的默认 HTTP 客户端，参数: 超时时间，返回: HTTP 客户端。
func New(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     90 * time.Second,
			DisableCompression:  false,
			ForceAttemptHTTP2:   true,
		},
	}
}

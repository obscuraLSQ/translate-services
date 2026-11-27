package deeplx

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/obscuraLSQ/translate-services/internal/metrics"
)

// doHTTP 发送 HTTP 请求并读取响应体，参数: 上下文、客户端、方法、地址、请求体，返回: 状态码、响应体或错误。
func doHTTP(ctx context.Context, client *http.Client, method, endpoint string, body []byte, observation *metrics.UpstreamCall) (int, []byte, error) {
	return doHTTPWithContentType(ctx, client, method, endpoint, body, "application/json", observation)
}

// doHTTPWithContentType 发送指定内容类型的 HTTP 请求并读取响应体。
func doHTTPWithContentType(ctx context.Context, client *http.Client, method, endpoint string, body []byte, contentType string, observation *metrics.UpstreamCall) (int, []byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil && contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	observation.Start()
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

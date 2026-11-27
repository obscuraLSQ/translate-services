package baidu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/metrics"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

type baiduHTTPStatusError struct {
	statusCode int
	body       string
}

func (e *baiduHTTPStatusError) LogHTTPStatus() int { return e.statusCode }

func (e *baiduHTTPStatusError) Error() string {
	return fmt.Sprintf("百度翻译返回 HTTP %d: %s", e.statusCode, e.body)
}

func isBaiduTransientError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var statusErr *baiduHTTPStatusError
	if errors.As(err, &statusErr) {
		switch statusErr.statusCode {
		case http.StatusRequestTimeout, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return dnsErr.IsTemporary || dnsErr.Timeout()
	}
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

// baiduRuntime 统一管理百度各翻译接口的进行中请求合并与串行限流。
// 通用文本翻译和大模型翻译共用 10 QPS 的节流策略，各实例独立计时。
type baiduRuntime struct {
	requestGate chan struct{}
	nextRequest time.Time
	recent      *recentBaiduCache
}

func newBaiduRuntime() baiduRuntime {
	return baiduRuntime{requestGate: make(chan struct{}, 1), recent: newRecentBaiduCache()}
}

func (r *baiduRuntime) beginFlight(q, sl, tl string) (*baiduTranslationFlight, bool) {
	return r.recent.beginFlight(q, sl, tl)
}

func (r *baiduRuntime) finishFlight(q, tl string, flight *baiduTranslationFlight, response *translation.BatchResult, err error) {
	r.recent.finishFlight(q, tl, flight, response, err)
}

// acquireRequest 串行等待百度请求间隔，等待期间支持上下文取消。
func (r *baiduRuntime) acquireRequest(ctx context.Context) error {
	select {
	case r.requestGate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	timer := time.NewTimer(time.Until(r.nextRequest))
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		<-r.requestGate
		return ctx.Err()
	}
}

func (r *baiduRuntime) releaseRequest() { <-r.requestGate }

// 留出少量调度余量，避免请求在严格的间隔边界上被测量为过快。
func (r *baiduRuntime) markRequest() {
	r.nextRequest = time.Now().Add(baiduRequestInterval + time.Millisecond)
}

// doRequest 统一执行百度 provider 的串行 HTTP 请求。调用方只负责构造 endpoint、请求体和鉴权头。
func (r *baiduRuntime) doRequest(ctx context.Context, client *http.Client, method, endpoint string, body []byte, contentType string, headers map[string]string, observation *metrics.UpstreamCall) ([]byte, error) {
	if err := r.acquireRequest(ctx); err != nil {
		return nil, err
	}
	defer r.releaseRequest()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	r.markRequest()
	observation.Start()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_, apiErr := parseBaiduResponse(data)
		var baiduErr *BaiduAPIError
		if errors.As(apiErr, &baiduErr) {
			return nil, fmt.Errorf("百度翻译返回 HTTP %d: %w", resp.StatusCode, baiduErr)
		}
		return nil, &baiduHTTPStatusError{statusCode: resp.StatusCode, body: strings.TrimSpace(string(data))}
	}
	return data, nil
}

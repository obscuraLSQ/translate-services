package translator

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/XgzK/translate-services/internal/translation"
)

// baiduRuntime 统一管理百度各翻译接口的进行中请求合并与串行限流。
// 通用文本翻译和大模型翻译共享同样的 q/from/to 请求语义及节流策略。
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

func (r *baiduRuntime) finishFlight(q, tl string, flight *baiduTranslationFlight, response *translation.Response, err error) {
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

// 留出少量调度余量，避免请求在严格的一秒边界上被测量为不足一秒。
func (r *baiduRuntime) markRequest() {
	r.nextRequest = time.Now().Add(baiduRequestInterval + time.Millisecond)
}

// doRequest 统一执行百度 provider 的串行 HTTP 请求。调用方只负责构造 endpoint、请求体和鉴权头。
func (r *baiduRuntime) doRequest(ctx context.Context, client *http.Client, method, endpoint string, body []byte, contentType string, headers map[string]string) ([]byte, error) {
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
		return nil, fmt.Errorf("百度翻译返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

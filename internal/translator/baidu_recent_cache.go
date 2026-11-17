package translator

import (
	"sync"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// recentBaiduCache 合并百度 provider 的进行中请求，避免并发重复调用上游。
type recentBaiduCache struct {
	mu      sync.Mutex
	flights map[string]*baiduTranslationFlight
}

type baiduTranslationFlight struct {
	source string
	done   chan struct{}
	result baiduTranslationResult
}

type baiduTranslationResult struct {
	response *translation.Response
	err      error
}

func newRecentBaiduCache() *recentBaiduCache {
	return &recentBaiduCache{flights: make(map[string]*baiduTranslationFlight)}
}

func baiduInFlightKey(q, tl string) string {
	return q + "\x00" + baiduLanguage(tl)
}

func (c *recentBaiduCache) beginFlight(q, sl, tl string) (*baiduTranslationFlight, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := baiduInFlightKey(q, tl)
	if flight, ok := c.flights[key]; ok {
		if flight.source == baiduLanguage(sl) || flight.source == "auto" || baiduLanguage(sl) == "auto" {
			return flight, false
		}
	}
	flight := &baiduTranslationFlight{source: baiduLanguage(sl), done: make(chan struct{})}
	c.flights[key] = flight
	return flight, true
}

func (c *recentBaiduCache) finishFlight(q, tl string, flight *baiduTranslationFlight, response *translation.Response, err error) {
	c.mu.Lock()
	if c.flights[baiduInFlightKey(q, tl)] == flight {
		delete(c.flights, baiduInFlightKey(q, tl))
	}
	// 先发布结果再关闭通知通道，让所有等待者读取同一个完成结果。
	flight.result = baiduTranslationResult{response: response, err: err}
	close(flight.done)
	c.mu.Unlock()
}

func cloneTranslationResponse(response *translation.Response) *translation.Response {
	return translation.CloneResponse(response)
}

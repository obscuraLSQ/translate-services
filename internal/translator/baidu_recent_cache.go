package translator

import (
	"sync"

	"github.com/XgzK/translate-services/internal/translation"
)

// recentBaiduCache 合并百度 provider 的进行中请求，避免并发重复调用上游。
type recentBaiduCache struct {
	mu      sync.Mutex
	flights map[string]*baiduTranslationFlight
}

type baiduTranslationFlight struct {
	source string
	done   chan baiduTranslationResult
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
	flight := &baiduTranslationFlight{source: baiduLanguage(sl), done: make(chan baiduTranslationResult, 1)}
	c.flights[key] = flight
	return flight, true
}

func (c *recentBaiduCache) finishFlight(q, tl string, flight *baiduTranslationFlight, response *translation.Response, err error) {
	c.mu.Lock()
	if c.flights[baiduInFlightKey(q, tl)] == flight {
		delete(c.flights, baiduInFlightKey(q, tl))
	}
	c.mu.Unlock()
	flight.done <- baiduTranslationResult{response: response, err: err}
}

func cloneTranslationResponse(response *translation.Response) *translation.Response {
	if response == nil {
		return nil
	}
	clone := *response
	clone.Sentences = append([]translation.Sentence(nil), response.Sentences...)
	if response.LDResult != nil {
		ld := *response.LDResult
		ld.Srclangs = append([]string(nil), response.LDResult.Srclangs...)
		ld.SrclangsConfidences = append([]float64(nil), response.LDResult.SrclangsConfidences...)
		clone.LDResult = &ld
	}
	return &clone
}

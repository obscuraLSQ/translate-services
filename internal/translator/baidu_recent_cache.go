package translator

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	"github.com/XgzK/translate-services/internal/translation"
)

const baiduRecentCacheTTL = 45 * time.Second

type recentBaiduTranslation struct {
	response  *translation.Response
	expiresAt time.Time
}

// recentBaiduCache 是百度 provider 的进程内短期去重缓存，避免个人部署中重复调用上游。
type recentBaiduCache struct {
	mu      sync.Mutex
	entries map[string]recentBaiduTranslation
}

func newRecentBaiduCache() *recentBaiduCache {
	return &recentBaiduCache{entries: make(map[string]recentBaiduTranslation)}
}

func baiduRecentCacheKey(q, sl, tl string) string {
	hash := sha256.Sum256([]byte(q + "\x00" + baiduLanguage(sl) + "\x00" + baiduLanguage(tl)))
	return hex.EncodeToString(hash[:])
}

func (c *recentBaiduCache) get(key string) *translation.Response {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return nil
	}
	if time.Now().After(entry.expiresAt) {
		delete(c.entries, key)
		return nil
	}
	return cloneTranslationResponse(entry.response)
}

func (c *recentBaiduCache) set(key string, response *translation.Response) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = recentBaiduTranslation{
		response:  cloneTranslationResponse(response),
		expiresAt: time.Now().Add(baiduRecentCacheTTL),
	}
}

func (c *recentBaiduCache) setForRequests(response *translation.Response, requests ...[3]string) {
	for _, request := range requests {
		c.set(baiduRecentCacheKey(request[0], request[1], request[2]), response)
	}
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

package cache

import (
	"testing"
	"time"
)

func TestNewCachedTranslationServiceDefaultsTTL(t *testing.T) {
	service := NewCachedTranslationService(nil, nil, CachedServiceConfig{Enabled: true})
	if service.ttl != 72*time.Hour {
		t.Fatalf("cache TTL = %s, want 72h", service.ttl)
	}
}

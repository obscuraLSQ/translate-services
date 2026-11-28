package cache

import (
	"strings"
	"testing"
)

func TestKeyGeneratorSeparatesServices(t *testing.T) {
	generator := NewKeyGenerator()
	baidu := generator.Generate("Baidu", "hello", "en", "zh", "")
	llm := generator.Generate("BaiduLLM", "hello", "en", "zh", "")
	if baidu == llm {
		t.Fatalf("different services generated the same cache key: %q", baidu)
	}
	if !strings.HasPrefix(baidu, "translate:baidu:") {
		t.Fatalf("unexpected Baidu key: %q", baidu)
	}
}

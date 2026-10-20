package cache

import (
	"strings"
	"testing"
)

func TestKeyGeneratorSeparatesServices(t *testing.T) {
	generator := NewKeyGenerator()
	baidu := generator.Generate("Baidu", "hello", "en", "zh", "")
	deeplx := generator.Generate("DeepLX", "hello", "en", "zh", "")
	if baidu == deeplx {
		t.Fatalf("different services generated the same cache key: %q", baidu)
	}
	if !strings.HasPrefix(baidu, "translate:baidu:") {
		t.Fatalf("unexpected Baidu key: %q", baidu)
	}
}

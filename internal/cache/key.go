package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	// KeyPrefix 缓存键前缀
	KeyPrefix = "translate"
)

// KeyGenerator 缓存键生成器
type KeyGenerator struct{}

// NewKeyGenerator 创建按翻译厂商隔离的缓存键生成器
func NewKeyGenerator() *KeyGenerator {
	return &KeyGenerator{}
}

// Generate 生成缓存键
// service: 服务提供商标识 (如 batch-v2-baidu, batch-v2-baidullm)
// text: 待翻译文本
// sourceLang: 源语言代码
// targetLang: 目标语言代码
// model: 翻译模型 (可选)
//
// 返回格式: translate:{service}:{hash}
func (g *KeyGenerator) Generate(service, text, sourceLang, targetLang, model string) string {
	hash := g.computeHash(text, sourceLang, targetLang, model)
	return fmt.Sprintf("%s:%s:%s", KeyPrefix, strings.ToLower(service), hash)
}

// computeHash 计算输入内容的哈希值
// 使用 SHA256 并取前 16 个十六进制字符 (8 字节)
func (g *KeyGenerator) computeHash(text, sourceLang, targetLang, model string) string {
	// 规范化输入，确保相同内容产生相同的哈希
	normalized := fmt.Sprintf("%s|%s|%s|%s",
		strings.TrimSpace(text),
		strings.ToLower(strings.TrimSpace(sourceLang)),
		strings.ToLower(strings.TrimSpace(targetLang)),
		strings.ToLower(strings.TrimSpace(model)),
	)

	// 计算 SHA256 哈希
	hash := sha256.Sum256([]byte(normalized))

	// 取前 8 字节 (16 个十六进制字符)
	return hex.EncodeToString(hash[:8])
}

// GenerateCacheKey 便捷函数：生成按厂商隔离的缓存键
func GenerateCacheKey(service, text, sourceLang, targetLang, model string) string {
	return NewKeyGenerator().Generate(service, text, sourceLang, targetLang, model)
}

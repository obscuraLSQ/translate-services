// Package cache 提供翻译结果的缓存功能
package cache

import (
	"context"
	"time"
)

// Cache 定义缓存操作接口
// 支持多种缓存后端实现（Redis、内存等）
type Cache interface {
	// Get 获取缓存值
	// 返回 nil, nil 表示缓存未命中
	Get(ctx context.Context, key string) ([]byte, error)

	// Set 设置缓存值
	// ttl 为 0 表示永不过期；翻译缓存包装器默认使用 72 小时
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error

	// Delete 删除缓存
	Delete(ctx context.Context, key string) error

	// Ping 检查连接是否正常
	Ping(ctx context.Context) error

	// Close 关闭连接
	Close() error
}

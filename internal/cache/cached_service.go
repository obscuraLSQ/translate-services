package cache

import (
	"context"
	"sync"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/logging"
	"github.com/obscuraLSQ/translate-services/internal/metrics"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/rs/zerolog"
)

// 缓存写入超时常量
const (
	defaultCacheWriteTimeout = 5 * time.Second // 缓存写入默认超时时间
	defaultCacheTTL          = 72 * time.Hour  // 缓存默认有效期
)

// CachedServiceConfig 缓存服务配置
type CachedServiceConfig struct {
	TTL          time.Duration // 缓存过期时间
	Enabled      bool          // 是否启用缓存
	WriteTimeout time.Duration // 缓存写入超时时间（可选）
}

// CachedTranslationService 包装 TranslationService 添加缓存功能
type CachedTranslationService struct {
	service      translation.TranslationService // 被包装的翻译服务
	cache        Cache                          // 缓存实现
	keyGenerator *KeyGenerator                  // 缓存键生成器
	ttl          time.Duration                  // 缓存过期时间
	enabled      bool                           // 是否启用缓存
	writeTimeout time.Duration                  // 缓存写入超时时间
	logger       *zerolog.Logger                // 日志器 (修复: 注入 Logger，保持一致性喵～)
	flightMu     sync.Mutex
	batchFlights map[string]*cacheFlight[translation.BatchResult]
}

// CachedServiceOption 缓存服务可选配置函数类型
type CachedServiceOption func(*CachedTranslationService)

// WithLogger 设置日志器，参数: zerolog.Logger 指针，返回: 配置函数
func WithLogger(logger *zerolog.Logger) CachedServiceOption {
	return func(c *CachedTranslationService) {
		c.logger = logger
	}
}

// WithWriteTimeout 设置缓存写入超时，参数: 超时时间，返回: 配置函数
func WithWriteTimeout(timeout time.Duration) CachedServiceOption {
	return func(c *CachedTranslationService) {
		c.writeTimeout = timeout
	}
}

// NewCachedTranslationService 创建缓存翻译服务
func NewCachedTranslationService(
	service translation.TranslationService,
	cache Cache,
	cfg CachedServiceConfig,
	opts ...CachedServiceOption,
) *CachedTranslationService {
	// 设置默认写入超时
	writeTimeout := cfg.WriteTimeout
	if writeTimeout <= 0 {
		writeTimeout = defaultCacheWriteTimeout
	}
	ttl := cfg.TTL
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}

	c := &CachedTranslationService{
		service:      service,
		cache:        cache,
		keyGenerator: NewKeyGenerator(),
		ttl:          ttl,
		enabled:      cfg.Enabled,
		writeTimeout: writeTimeout,
		batchFlights: make(map[string]*cacheFlight[translation.BatchResult]),
	}

	// 应用可选配置
	for _, opt := range opts {
		opt(c)
	}
	metrics.SetCacheEnabled(c.MetricsService(""), c.enabled && c.cache != nil)

	return c
}

func (c *CachedTranslationService) GetName() string {
	return "cached-" + c.service.GetName()
}

func (c *CachedTranslationService) MetricsService(model string) string {
	return metrics.ServiceName(c.service, model)
}

func (c *CachedTranslationService) IsAvailable() bool {
	return c.service.IsAvailable()
}

func (c *CachedTranslationService) Close() error {
	if c.cache != nil {
		return c.cache.Close()
	}
	return nil
}

func (c *CachedTranslationService) cacheResult(ctx context.Context, hit bool, mode, model string) {
	metrics.ObserveCache(c.MetricsService(model), mode, hit)
	logging.FromContext(ctx, c.logger).Info().Str("provider", logging.Label(c.service.GetName())).
		Str("model", logging.Label(model)).Str("mode", mode).Bool("cache_hit", hit).Msg("translation_cache")
}

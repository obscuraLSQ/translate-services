// Package app assembles providers, cache decorators and fallback chains.
// HTTP handlers receive the assembled service through dependency injection.
package app

import (
	"errors"
	"io"
	"sync"

	"github.com/obscuraLSQ/translate-services/internal/cache"
	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/logging"
	"github.com/obscuraLSQ/translate-services/internal/metrics"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/rs/zerolog"
)

// Services owns the shared cache; decorators and HTTP servers do not close it.
type Services struct {
	TranslationService translation.TranslationService
	cache              cache.Cache
	closeOnce          sync.Once
	closeErr           error
}

func New(cfg *config.Config, logger *zerolog.Logger) (*Services, error) {
	return newServices(cfg, logger, openCache)
}

func newServices(cfg *config.Config, logger *zerolog.Logger, createCache func(config.CacheConfig) (cache.Cache, error)) (*Services, error) {
	if cfg == nil {
		return nil, errors.New("config 不能为空")
	}
	if logger == nil {
		nop := zerolog.New(io.Discard)
		logger = &nop
	}
	primary, err := selectTranslationService(cfg)
	if err != nil {
		return nil, err
	}
	tiers, err := selectBaiduFallback(cfg)
	if err != nil {
		return nil, err
	}
	if !primary.IsAvailable() {
		logger.Warn().Msg("翻译服务不可用，请检查 API 密钥")
	} else {
		logger.Info().Str("provider", primary.GetName()).Msg("翻译服务初始化完成")
	}

	services := &Services{}
	if cfg.Cache.Enabled {
		store, err := createCache(cfg.Cache)
		if err != nil {
			logging.ErrorFields(logger.Warn(), err).Msg("Redis 缓存连接失败，将以无缓存模式运行")
		} else {
			services.cache = store
			logger.Info().Dur("ttl", cfg.Cache.GetTTL()).Msg("Redis 缓存初始化完成")
		}
	}
	withCache := func(provider translation.TranslationService) translation.TranslationService {
		metrics.SetCacheEnabled(metrics.ServiceName(provider, ""), services.cache != nil)
		if services.cache == nil {
			return provider
		}
		return cache.NewCachedTranslationService(provider, services.cache, cache.CachedServiceConfig{
			TTL: cfg.Cache.GetTTL(), Enabled: true,
		}, cache.WithLogger(logger))
	}
	if tiers != nil {
		services.TranslationService, err = newBaiduFallbackChain(primary, tiers, withCache)
		if err != nil {
			_ = services.Close()
			return nil, err
		}
		logger.Info().Str("provider", services.TranslationService.GetName()).Msg("百度额度降级已启用")
	} else {
		services.TranslationService = withCache(primary)
	}
	return services, nil
}

// Close releases application resources once, after HTTP shutdown.
func (s *Services) Close() error {
	s.closeOnce.Do(func() {
		if s.cache != nil {
			s.closeErr = s.cache.Close()
		}
	})
	return s.closeErr
}

func openCache(cfg config.CacheConfig) (cache.Cache, error) {
	return cache.NewRedisCache(cache.RedisConfig{
		Addr: cfg.Addr, Password: cfg.Password, DB: cfg.DB,
		PoolSize: cfg.GetPoolSize(), DialTimeout: cfg.GetDialTimeout(),
		ReadTimeout: cfg.GetReadTimeout(), WriteTimeout: cfg.GetWriteTimeout(),
	})
}

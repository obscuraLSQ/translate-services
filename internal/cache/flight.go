package cache

import (
	"context"
	"errors"

	"github.com/obscuraLSQ/translate-services/internal/logging"
	"github.com/obscuraLSQ/translate-services/internal/metrics"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

type cacheFlight[T any] struct {
	done     chan struct{}
	response *T
	err      error
}

// withCacheFlight 合并缓存查询和翻译；结果就绪立即广播，但直到异步写入结束才移除记录。
// load 返回可选的写入函数；命中缓存或调用失败时不安排写入。
func (c *CachedTranslationService) withCacheFlight(ctx context.Context, key, model string, load func() (*translation.Response, func(), error)) (*translation.Response, error) {
	return withFlight(c, c.flights, translation.CloneResponse, ctx, key, c.MetricsService(model), load)
}

// withFlight preserves ready results until bounded asynchronous cache writes finish.
func withFlight[T any](c *CachedTranslationService, flights map[string]*cacheFlight[T], clone func(*T) *T, ctx context.Context, key, service string, load func() (*T, func(), error)) (*T, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.flightMu.Lock()
	if flight, ok := flights[key]; ok {
		c.flightMu.Unlock()
		logging.FromContext(ctx, c.logger).Debug().Bool("shared_flight", true).Msg("translation_shared_flight")
		select {
		case <-flight.done:
			metrics.ObserveShared(service, "redis")
			logging.FromContext(ctx, c.logger).Debug().Bool("coalesced", true).Msg("translation_shared")
			return clone(flight.response), flight.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	flight := &cacheFlight[T]{done: make(chan struct{})}
	flights[key] = flight
	c.flightMu.Unlock()

	published := false
	defer func() {
		if !published {
			// 保留调用方原有的 panic 恢复行为，同时释放等待者和 Map 记录。
			flight.err = errors.New("cached translation interrupted before completion")
			close(flight.done)
			removeCacheFlight(c, flights, key, flight)
		}
	}()
	response, write, err := load()
	flight.response, flight.err = response, err
	if write == nil || err != nil {
		removeCacheFlight(c, flights, key, flight)
	}
	close(flight.done)
	published = true
	if write != nil && err == nil {
		go func() {
			defer removeCacheFlight(c, flights, key, flight)
			write()
		}()
	}
	return clone(response), err
}

func removeCacheFlight[T any](c *CachedTranslationService, flights map[string]*cacheFlight[T], key string, flight *cacheFlight[T]) {
	c.flightMu.Lock()
	if flights[key] == flight {
		delete(flights, key)
	}
	c.flightMu.Unlock()
}

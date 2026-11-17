package cache

import (
	"context"
	"errors"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

type cacheFlight struct {
	done     chan struct{}
	response *translation.Response
	err      error
}

// withCacheFlight 合并缓存查询和翻译；结果就绪立即广播，但直到异步写入结束才移除记录。
// load 返回可选的写入函数；命中缓存或调用失败时不安排写入。
func (c *CachedTranslationService) withCacheFlight(ctx context.Context, key string, load func() (*translation.Response, func(), error)) (*translation.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.flightMu.Lock()
	if flight, ok := c.flights[key]; ok {
		c.flightMu.Unlock()
		select {
		case <-flight.done:
			return translation.CloneResponse(flight.response), flight.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	flight := &cacheFlight{done: make(chan struct{})}
	c.flights[key] = flight
	c.flightMu.Unlock()

	published := false
	defer func() {
		if !published {
			// 保留调用方原有的 panic 恢复行为，同时释放等待者和 Map 记录。
			flight.err = errors.New("cached translation interrupted before completion")
			close(flight.done)
			c.removeCacheFlight(key, flight)
		}
	}()
	response, write, err := load()
	flight.response, flight.err = response, err
	if write == nil || err != nil {
		c.removeCacheFlight(key, flight)
	}
	close(flight.done)
	published = true
	if write != nil && err == nil {
		go func() {
			defer c.removeCacheFlight(key, flight)
			write()
		}()
	}
	return translation.CloneResponse(response), err
}

func (c *CachedTranslationService) removeCacheFlight(key string, flight *cacheFlight) {
	c.flightMu.Lock()
	if c.flights[key] == flight {
		delete(c.flights, key)
	}
	c.flightMu.Unlock()
}

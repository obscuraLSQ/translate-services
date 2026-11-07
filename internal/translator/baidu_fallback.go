package translator

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/XgzK/translate-services/internal/translation"
)

/**
主要翻译服务使用百度文本翻译,只在百度文本翻译月度额度耗尽后切换为模型翻译作为兜底
*/

// BaiduFallbackService 仅对通用文本翻译的额度错误熔断；大模型始终直接调用。
type BaiduFallbackService struct {
	primary      TranslationService //通用文本翻译
	primaryProbe TranslationService //探测用的通用翻译,绕过缓存
	fallback     TranslationService //模型翻译兜底
	now          func() time.Time

	mu        sync.Mutex
	exhausted bool  //通用翻译额度是否已经耗尽
	probing   bool  //是否在进行阅读探测
	nextProbe time.Time //下次探测时间点
}

// NewBaiduFallbackService 创建通用翻译优先、大模型降级的服务。
// primaryProbe 必须绕过缓存，确保月度探测确实到达通用翻译接口。
func NewBaiduFallbackService(primary, primaryProbe, fallback TranslationService) (*BaiduFallbackService, error) {
	if primary == nil || primaryProbe == nil || fallback == nil {
		return nil, errors.New("百度降级服务需要通用翻译、探测和大模型翻译实例")
	}
	return &BaiduFallbackService{
		primary:      primary,
		primaryProbe: primaryProbe,
		fallback:     fallback,
		now:          time.Now,
	}, nil
}

func (b *BaiduFallbackService) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	return b.TranslateWithModel(ctx, q, sl, tl, dt, "")
}

func (b *BaiduFallbackService) TranslateWithModel(ctx context.Context, q, sl, tl string, dt []string, model string) (*translation.Response, error) {
	primary, probe := b.choosePrimary()
	if !primary {
		return b.fallback.TranslateWithModel(ctx, q, sl, tl, dt, model)
	}

	if probe {
		defer func(){
			b.mu.Lock()
			b.probing=false
			b.mu.Unlock()
		}()
	}

	defer func(){
		if r := recover(); r != nil {
			_ = fmt.Errorf("翻译服务 panic: %v", r)
		}
	}()

	service := b.primary
	if probe {
		service = b.primaryProbe
	}
	response, err := service.TranslateWithModel(ctx, q, sl, tl, dt, model)
	if err == nil && response == nil {
		err = errors.New("百度通用翻译返回空响应")
	}
	b.recordPrimaryResult(err, probe)
	if err == nil {
		return response, nil
	}
	if !probe && !IsBaiduQuotaExhausted(err) {
		return nil, err
	}
	if probe && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		return nil, err
	}

	response, fallbackErr := b.fallback.TranslateWithModel(ctx, q, sl, tl, dt, model)
	if fallbackErr != nil {
		return nil, fmt.Errorf("百度大模型翻译失败（通用翻译错误: %v）: %w", err, fallbackErr)
	}
	return response, nil
}

func (b *BaiduFallbackService) choosePrimary() (primary, probe bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.exhausted {
		return true, false
	}
	if !b.probing && !b.now().Before(b.nextProbe) {
		b.probing = true
		return true, true
	}
	return false, false
}

func (b *BaiduFallbackService) recordPrimaryResult(err error, probe bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil {
		if probe {
			b.exhausted = false
			b.nextProbe = time.Time{}
			b.probing = false
		}
		return
	}
	if IsBaiduQuotaExhausted(err) {
		b.exhausted = true
		b.nextProbe = nextBaiduQuotaMonth(b.now())
	}
	if probe && !IsBaiduQuotaExhausted(err) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		b.nextProbe = nextBaiduQuotaMonth(b.now())
	}
	if probe {
		b.probing = false
	}
}

// 按北京时间的自然月探测。成功响应不一定携带 52000，还必须有有效翻译结果。
func nextBaiduQuotaMonth(now time.Time) time.Time {
	china := time.FixedZone("Asia/Shanghai", 8*60*60)
	local := now.In(china)
	return time.Date(local.Year(), local.Month()+1, 1, 0, 0, 0, 0, china)
}

func (b *BaiduFallbackService) GetName() string { return "BaiduFallback" }

func (b *BaiduFallbackService) IsAvailable() bool {
	return b.primary.IsAvailable() && b.primaryProbe.IsAvailable() && b.fallback.IsAvailable()
}

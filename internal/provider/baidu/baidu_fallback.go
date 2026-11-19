package baidu

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/logging"
	translationservice "github.com/obscuraLSQ/translate-services/internal/service"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// BaiduFallbackService 对当前层的额度错误按月熔断，并调用下一层兜底。
type BaiduFallbackService struct {
	primary       translation.TranslationService
	primaryProbe  translation.TranslationService // 探测必须绕过缓存
	fallback      translation.TranslationService
	primaryModel  string // 非空时固定当前层模型
	fallbackModel string // 非空时固定下一层模型
	now           func() time.Time

	mu        sync.Mutex
	exhausted bool      // 当前层额度是否已经耗尽
	probing   bool      // 是否正在探测
	nextProbe time.Time //下次探测时间点
}

// NewBaiduFallbackService 创建按月探测的百度降级服务，可嵌套构成多级降级。
// primaryProbe 必须绕过缓存，确保月度探测确实到达上游接口。
func NewBaiduFallbackService(primary, primaryProbe, fallback translation.TranslationService) (*BaiduFallbackService, error) {
	if primary == nil || primaryProbe == nil || fallback == nil {
		return nil, errors.New("百度降级服务需要当前层、探测和下一层翻译实例")
	}
	return &BaiduFallbackService{
		primary:      primary,
		primaryProbe: primaryProbe,
		fallback:     fallback,
		now:          time.Now,
	}, nil
}

// NewBaiduNMTFallbackService 固定使用 nmt 优先、llm 兜底，忽略请求的模型覆盖。
func NewBaiduNMTFallbackService(nmt, nmtProbe, llm translation.TranslationService) (*BaiduFallbackService, error) {
	service, err := NewBaiduFallbackService(nmt, nmtProbe, llm)
	if err != nil {
		return nil, err
	}
	service.primaryModel = "nmt"
	service.fallbackModel = "llm"
	return service, nil
}

func (b *BaiduFallbackService) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	return b.TranslateWithModel(ctx, q, sl, tl, dt, "")
}

func (b *BaiduFallbackService) TranslateWithModel(ctx context.Context, q, sl, tl string, dt []string, model string) (response *translation.Response, err error) {
	return translateWithFallback(b, ctx, model, func(service translation.TranslationService, selectedModel string) (*translation.Response, error) {
		return service.TranslateWithModel(ctx, q, sl, tl, dt, selectedModel)
	})
}

func (b *BaiduFallbackService) TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	return translateWithFallback(b, ctx, model, func(service translation.TranslationService, selectedModel string) (*translation.BatchResult, error) {
		return translationservice.TranslateBatch(ctx, service, texts, sl, tl, selectedModel)
	})
}

func (*BaiduFallbackService) NormalizeSingleResponse(response *translation.Response, original string) (*translation.Response, error) {
	return translation.NormalizeSingleResponse(response, original)
}

// call 在更新探测状态之前完成当前请求的结果校验。
func translateWithFallback[T any](b *BaiduFallbackService, ctx context.Context, model string, call func(translation.TranslationService, string) (*T, error)) (response *T, err error) {
	defer func() {
		if r := recover(); r != nil {
			response = nil
			err = fmt.Errorf("翻译服务 panic: %v", r)
		}
	}()
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	primary, probe := b.choosePrimary()
	fallbackModel := model
	if b.fallbackModel != "" {
		fallbackModel = b.fallbackModel
	}
	if !primary {
		return call(b.fallback, fallbackModel)
	}

	probeRecorded := false
	if probe {
		defer func() {
			if probeRecorded {
				return
			}
			b.mu.Lock()
			b.probing = false
			b.mu.Unlock()
		}()
	}

	service := b.primary
	if probe {
		service = b.primaryProbe
	}
	if b.primaryModel != "" {
		model = b.primaryModel
	}
	response, err = call(service, model)
	if err == nil && response == nil {
		err = errors.New("百度当前层翻译返回空响应")
	}
	if err != nil {
		reason := "permanent"
		switch {
		case IsBaiduQuotaExhausted(err):
			reason = "quota_exhausted"
		case errors.Is(err, translation.ErrBatchResult):
			reason = "invalid_result"
		case isBaiduTransientError(err):
			reason = "transient"
		}
		advance := (ctx == nil || ctx.Err() == nil) && reason != "permanent"
		logging.ErrorFields(logging.FromContext(ctx, nil).Warn(), err).
			Str("provider", logging.Label(service.GetName())).Str("model", logging.Label(model)).
			Str("fallback_reason", reason).Bool("fallback", advance).Bool("probe", probe).
			Msg("translation_tier_failed")
	} else if probe {
		logging.FromContext(ctx, nil).Info().Str("provider", logging.Label(service.GetName())).
			Str("model", logging.Label(model)).Bool("probe", true).Msg("translation_tier_recovered")
	}
	b.recordPrimaryResult(err, probe)
	probeRecorded = true
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err == nil {
		return response, nil
	}
	if !IsBaiduQuotaExhausted(err) && !isBaiduTransientError(err) && !errors.Is(err, translation.ErrBatchResult) {
		return nil, err
	}

	response, fallbackErr := call(b.fallback, fallbackModel)
	if fallbackErr != nil {
		return nil, fmt.Errorf("百度下一层翻译失败（当前层翻译错误: %v）: %w", err, fallbackErr)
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
	if probe && (isBaiduTransientError(err) || errors.Is(err, translation.ErrBatchResult)) {
		b.probing = false
		return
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

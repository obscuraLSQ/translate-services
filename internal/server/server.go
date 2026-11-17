package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo-contrib/echoprometheus"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/rs/zerolog"

	"github.com/obscuraLSQ/translate-services/internal/cache"
	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	"github.com/obscuraLSQ/translate-services/internal/server/googlecompat"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/obscuraLSQ/translate-services/internal/translator"
)

// Server 服务器结构 (封装翻译服务喵～)
type Server struct {
	echo               *echo.Echo
	translationService translation.TranslationService
	config             *config.Config
	logger             *zerolog.Logger
	startedAt          time.Time
	cache              cache.Cache // 可选的缓存实例
}

type Dependencies struct {
	TranslationService translation.TranslationService
}

type translateRequest struct {
	Q     string   `json:"q"`
	SL    string   `json:"sl"`
	TL    string   `json:"tl"`
	DT    []string `json:"dt"`
	Model string   `json:"model,omitempty"` // 可选：指定翻译模型
}

// New 构建服务器，参数: 配置、日志器、依赖注入，返回: 初始化好的 Server 或错误
func New(cfg *config.Config, logger *zerolog.Logger, deps *Dependencies) (*Server, error) {
	if cfg == nil {
		return nil, errors.New("config 不能为空")
	}

	if logger == nil {
		nop := zerolog.New(io.Discard)
		logger = &nop
	}

	service, err := selectTranslationService(cfg, deps)
	if err != nil {
		return nil, err
	}
	fallback, err := selectBaiduFallback(cfg, deps)
	if err != nil {
		return nil, err
	}

	if !service.IsAvailable() {
		logger.Warn().Msg("翻译服务不可用，请检查 API 密钥")
	} else {
		logger.Info().Str("provider", service.GetName()).Msg("翻译服务初始化完成")
	}

	// 初始化缓存（如果启用）
	var cacheInstance cache.Cache
	if cfg.Cache.Enabled {
		redisCache, err := cache.NewRedisCache(cache.RedisConfig{
			Addr:         cfg.Cache.Addr,
			Password:     cfg.Cache.Password,
			DB:           cfg.Cache.DB,
			PoolSize:     cfg.Cache.GetPoolSize(),
			DialTimeout:  cfg.Cache.GetDialTimeout(),
			ReadTimeout:  cfg.Cache.GetReadTimeout(),
			WriteTimeout: cfg.Cache.GetWriteTimeout(),
		})
		if err != nil {
			// 缓存连接失败，记录警告但继续运行（优雅降级）
			logger.Warn().Err(err).Msg("Redis 缓存连接失败，将以无缓存模式运行")
		} else {
			cacheInstance = redisCache
			logger.Info().
				Str("addr", cfg.Cache.Addr).
				Dur("ttl", cfg.Cache.GetTTL()).
				Msg("Redis 缓存初始化完成")
		}
	}
	withCache := func(provider translation.TranslationService) translation.TranslationService {
		if cacheInstance == nil {
			return provider
		}
		return cache.NewCachedTranslationService(provider, cacheInstance, cache.CachedServiceConfig{
			TTL:     cfg.Cache.GetTTL(),
			Enabled: true,
		}, cache.WithLogger(logger))
	}
	if fallback != nil {
		// 每层独立缓存；通用文本和 nmt 的月度探测均使用未缓存实例。
		service, err = newBaiduFallbackChain(service, fallback, withCache)
		if err != nil {
			if cacheInstance != nil {
				_ = cacheInstance.Close()
			}
			return nil, err
		}
		logger.Info().Str("provider", service.GetName()).Msg("百度额度降级已启用")
	} else {
		service = withCache(service)
	}

	e := echo.New()

	s := &Server{
		echo:               e,
		translationService: service,
		config:             cfg,
		logger:             logger,
		startedAt:          time.Now(),
		cache:              cacheInstance,
	}

	s.configureMiddleware()
	s.registerRoutes()

	return s, nil
}

type baiduFallbackServices struct {
	nmt translation.TranslationService
	llm translation.TranslationService
}

func newBaiduFallbackChain(primary translation.TranslationService, tiers *baiduFallbackServices, withCache func(translation.TranslationService) translation.TranslationService) (*baidu.BaiduFallbackService, error) {
	nmt, err := baidu.NewBaiduNMTFallbackService(withCache(tiers.nmt), tiers.nmt, withCache(tiers.llm))
	if err != nil {
		return nil, err
	}
	return baidu.NewBaiduFallbackService(withCache(primary), primary, nmt)
}

func selectBaiduFallback(cfg *config.Config, deps *Dependencies) (*baiduFallbackServices, error) {
	if cfg.Translation.BaiduFallbackEnabled && (deps == nil || deps.TranslationService == nil) {
		if !strings.EqualFold(cfg.Translation.ServiceType, string(translator.ServiceTypeBaidu)) {
			return nil, errors.New("百度降级仅支持 service_type=baidu")
		}
		modelConfig := baidu.LLMConfig{
			AppID:     cfg.Translation.BaiduLLM.AppID,
			APIKey:    cfg.Translation.BaiduLLM.APIKey,
			BaseURL:   cfg.Translation.BaiduLLM.BaseURL,
			ModelType: "nmt",
			Reference: cfg.Translation.BaiduLLM.Reference,
		}
		nmt, err := baidu.NewBaiduLLMTranslator(modelConfig)
		if err != nil {
			return nil, err
		}
		modelConfig.ModelType = "llm"
		llm, err := baidu.NewBaiduLLMTranslator(modelConfig)
		if err != nil {
			return nil, err
		}
		return &baiduFallbackServices{nmt: nmt, llm: llm}, nil
	}
	return nil, nil
}

// selectTranslationService 选择翻译服务，参数: 配置和测试依赖，返回: 翻译服务实例或错误
func selectTranslationService(cfg *config.Config, deps *Dependencies) (translation.TranslationService, error) {
	if deps != nil && deps.TranslationService != nil {
		return deps.TranslationService, nil
	}

	factory := translator.NewFactory()
	serviceType := cfg.Translation.ServiceType
	if strings.TrimSpace(serviceType) == "" {
		serviceType = string(translator.ServiceTypeDeepLX)
	}
	service, err := factory.CreateService(
		translator.ServiceType(strings.ToLower(serviceType)),
		&translator.TranslationServiceConfig{
			APIKey:  cfg.Translation.APIKey,
			BaseURL: cfg.Translation.BaseURL,
			Timeout: cfg.Translation.Timeout,
			Baidu: baidu.Config{
				AppID: cfg.Translation.Baidu.AppID, AppKey: cfg.Translation.Baidu.AppKey,
				NeedIntervene: cfg.Translation.Baidu.NeedIntervene,
			},
			BaiduLLM: baidu.LLMConfig{
				AppID:     cfg.Translation.BaiduLLM.AppID,
				APIKey:    cfg.Translation.BaiduLLM.APIKey,
				BaseURL:   cfg.Translation.BaiduLLM.BaseURL,
				ModelType: cfg.Translation.BaiduLLM.ModelType,
				Reference: cfg.Translation.BaiduLLM.Reference},
		},
	)
	if err != nil {
		return nil, err
	}
	return service, nil
}

// Start 启动服务器，参数: 监听地址字符串，返回: 启动失败的错误
func (s *Server) Start(addr string) error {
	return s.echo.Start(addr)
}

// Shutdown 优雅关闭服务器，参数: 上下文，用于超时控制，返回: 关闭时的错误
func (s *Server) Shutdown(ctx context.Context) error {
	// 关闭缓存连接
	if s.cache != nil {
		if err := s.cache.Close(); err != nil {
			s.logger.Warn().Err(err).Msg("关闭缓存连接失败")
		} else {
			s.logger.Info().Msg("缓存连接已关闭")
		}
	}
	return s.echo.Shutdown(ctx)
}

// translateHandler 处理翻译请求，参数: Echo 上下文，返回: 处理结果的错误
func (s *Server) translateHandler(c echo.Context) error {
	clientIP := c.RealIP()
	payload, err := s.decodeTranslateRequest(c)
	if err != nil {
		if errors.Is(err, echo.ErrStatusRequestEntityTooLarge) {
			return echo.ErrStatusRequestEntityTooLarge
		}
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			return echo.ErrStatusRequestEntityTooLarge
		}
		return BadRequestWithDetails(c, ErrCodeInvalidRequest, "invalid request payload", err.Error())
	}

	// 获取必需参数
	q := payload.Q
	if strings.TrimSpace(q) == "" {
		return BadRequest(c, ErrCodeMissingParameter, "missing required parameter: q")
	}

	sl := payload.SL
	tl := payload.TL
	dt := payload.DT
	model := payload.Model

	// 如果请求中没有指定模型，使用配置文件中的默认模型
	if model == "" && s.config.Translation.Model != "" {
		model = s.config.Translation.Model
	}

	if strings.TrimSpace(tl) == "" {
		return BadRequest(c, ErrCodeMissingParameter, "missing required parameter: tl")
	}

	if len(dt) == 0 {
		// 默认只返回翻译文本
		dt = []string{"t"}
	}

	// 调试日志：记录请求参数
	logEvent := s.logger.Debug().
		Str("handler", "translate_single").
		Str("ip", clientIP).
		Str("sl", sl).
		Str("tl", tl).
		Int("dt_count", len(dt))

	if model != "" {
		logEvent.Str("model", model)
	}
	logEvent.Msg("收到翻译请求")

	// 调用真实的翻译服务 (浮浮酱的核心改进喵～)，为外部调用增加超时
	requestTimeout := time.Duration(s.config.Server.GetRequestTimeout()) * time.Second
	ctx, cancel := context.WithTimeout(c.Request().Context(), requestTimeout)
	defer cancel()

	var resp *translation.Response

	// 根据是否指定模型选择不同的翻译方法
	if model != "" {
		resp, err = s.translationService.TranslateWithModel(ctx, q, sl, tl, dt, model)
	} else {
		resp, err = s.translationService.Translate(ctx, q, sl, tl, dt)
	}

	if err != nil {
		s.logger.Warn().
			Err(err).
			Str("handler", "translate_single").
			Str("ip", clientIP).
			Str("requested_tl", tl).
			Str("orig_summary", summarizeOriginalText(q)).
			Msg("翻译失败，返回上游错误")
		return BadGatewayWithDetails(c, ErrCodeTranslationFailed, "translation service unavailable", err.Error())
	}

	if resp == nil {
		s.logger.Error().
			Str("handler", "translate_single").
			Str("ip", clientIP).
			Msg("翻译返回为空")
		return BadGatewayWithDetails(c, ErrCodeServiceUnavailable, "translation service unavailable", "empty response from translation provider")
	}
	if normalizer, ok := s.translationService.(translation.SingleResponseNormalizer); ok {
		resp, err = normalizer.NormalizeSingleResponse(resp, q)
		if err != nil {
			s.logger.Warn().Err(err).Str("handler", "translate_single").Msg("单条翻译结果无法归一化")
			return BadGatewayWithDetails(c, ErrCodeTranslationFailed, "translation service unavailable", err.Error())
		}
	}

	// 请求成功日志（保持在 Info，默认可见）
	if len(resp.Sentences) > 0 {
		s.logger.Info().
			Str("handler", "translate_single").
			Str("ip", clientIP).
			Str("requested_sl", sl).
			Str("requested_tl", tl).
			Str("detected_src", resp.Src).
			Str("orig", resp.Sentences[0].Orig).
			Str("trans", resp.Sentences[0].Trans).
			Msg("翻译成功")
	}

	return c.JSON(http.StatusOK, resp)
}

// summarizeOriginalText 为失败日志生成有限长度的原文摘要，避免记录整段网页内容。
func summarizeOriginalText(text string) string {
	const maxRunes = 120

	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "…"
}

// translateDocumentHandler 处理文档翻译请求，参数: Echo 上下文，返回: 处理结果的错误
func (s *Server) translateDocumentHandler(c echo.Context) error {
	// 首先检查必需的查询参数 (修复：先检查缺失参数再检查格式喵～)
	requiredQueryParams := []string{"client", "sl", "tl", "format", "tk"}
	var missing []string
	for _, key := range requiredQueryParams {
		if strings.TrimSpace(c.QueryParam(key)) == "" {
			missing = append(missing, key)
		}
	}

	// 检查必需的表单参数
	q := c.FormValue("q")
	if strings.TrimSpace(q) == "" {
		missing = append(missing, "q")
	}

	// 如果有缺失参数，立即返回错误
	if len(missing) > 0 {
		return BadRequestWithDetails(c, ErrCodeMissingParameter, "missing required parameters", map[string]interface{}{
			"missing_fields": missing,
		})
	}

	// 参数完整后，再验证格式
	format := c.QueryParam("format")
	if strings.ToLower(format) != "html" {
		return BadRequestWithDetails(c, ErrCodeUnsupportedFormat, "unsupported format", map[string]interface{}{
			"format":    format,
			"supported": []string{"html"},
		})
	}

	resp := googlecompat.BuildDocumentResponse(q, c.QueryParam("sl"))
	return c.JSON(http.StatusOK, resp)
}

// elementHandler 返回元素脚本，参数: Echo 上下文，返回: 处理结果的错误
func (s *Server) elementHandler(c echo.Context) error {
	js := googlecompat.ElementScript()
	return c.Blob(http.StatusOK, "text/javascript; charset=utf-8", []byte(js))
}

// healthHandler 健康检查，参数: Echo 上下文，返回: 处理结果的错误
func (s *Server) healthHandler(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]interface{}{
		"status": "ok",
		"uptime": time.Since(s.startedAt).Seconds(),
	})
}

// configureMiddleware 配置中间件，参数: 无（使用接收者），返回: 无
func (s *Server) configureMiddleware() {
	s.echo.HideBanner = true
	s.echo.HidePort = true
	s.echo.Use(middleware.Recover())
	s.echo.Use(middleware.RequestID())
	// Authorization triggers a browser CORS preflight for KISS Translator.
	// Handle the preflight before authentication, while the actual request
	// still passes through accessControl below.
	s.echo.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: []string{"*"},
		AllowMethods: []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		AllowHeaders: []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAccept, echo.HeaderAuthorization},
	}))
	s.echo.Use(s.accessControl)
	s.echo.Use(s.limitRequestBody)
	s.echo.Use(middleware.TimeoutWithConfig(middleware.TimeoutConfig{
		Timeout: time.Duration(s.config.Server.GetMiddlewareTimeout()) * time.Second,
	}))

	s.echo.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		LogStatus:  true,
		LogURI:     true,
		LogMethod:  true,
		LogLatency: true,
		LogError:   true,
		LogValuesFunc: func(c echo.Context, v middleware.RequestLoggerValues) error {
			var event *zerolog.Event
			switch {
			case v.Error != nil:
				event = s.logger.Error().Err(v.Error)
			case v.Status >= http.StatusInternalServerError:
				event = s.logger.Error()
			case v.Status >= http.StatusBadRequest:
				event = s.logger.Warn()
			default:
				event = s.logger.Debug()
			}
			event = event.
				Str("method", v.Method).
				Str("uri", v.URI).
				Str("ip", c.RealIP()).
				Int("status", v.Status).
				Dur("latency", v.Latency)
			event.Msg("http_request")
			return nil
		},
	}))

	s.echo.Use(echoprometheus.NewMiddleware("deeplx"))
}

// registerRoutes 注册路由，参数: 无（使用接收者），返回: 无
func (s *Server) registerRoutes() {
	s.echo.GET("/translate_a/element.js", s.elementHandler)
	s.echo.GET("/translate_a/single", s.translateHandler)
	s.echo.POST("/translate_a/single", s.translateHandler)
	s.echo.POST("/translate/batch", s.translateBatchHandler)
	s.echo.POST("/translate_a/t", s.translateDocumentHandler)
	s.echo.GET("/healthz", s.healthHandler)
	s.echo.GET("/metrics", echoprometheus.NewHandler())
}

// decodeTranslateRequest 解析翻译请求参数，参数: Echo 上下文，返回: 翻译请求结构与错误
func (s *Server) decodeTranslateRequest(c echo.Context) (translateRequest, error) {
	var payload translateRequest
	contentType := c.Request().Header.Get("Content-Type")

	if c.Request().Method == http.MethodGet {
		payload.Q = c.QueryParam("q")
		payload.SL = c.QueryParam("sl")
		payload.TL = c.QueryParam("tl")
		payload.DT = append(payload.DT, c.QueryParams()["dt"]...)
		if payload.SL == "" {
			payload.SL = "auto"
		}
	} else if strings.Contains(strings.ToLower(contentType), "application/json") {
		if err := c.Bind(&payload); err != nil {
			return payload, err
		}
	} else {
		form, err := c.FormParams()
		if err != nil {
			return payload, err
		}
		payload.Q = form.Get("q")
		payload.SL = c.FormValue("sl")
		payload.TL = c.FormValue("tl")

		if formValues, err := c.FormParams(); err == nil && len(formValues["dt"]) > 0 {
			payload.DT = append(payload.DT, formValues["dt"]...)
		}
	}

	if payload.SL == "" {
		payload.SL = c.QueryParam("sl")
	}
	if payload.TL == "" {
		payload.TL = c.QueryParam("tl")
	}
	if len(payload.DT) == 0 {
		if queryValues := c.QueryParams()["dt"]; len(queryValues) > 0 {
			payload.DT = append(payload.DT, queryValues...)
		}
	}

	payload.SL = strings.TrimSpace(payload.SL)
	payload.TL = strings.TrimSpace(payload.TL)
	if strings.TrimSpace(payload.Q) == "" {
		return payload, errors.New("q 不能为空")
	}
	if utf8.RuneCountInString(payload.Q) > 6000 {
		return payload, errors.New("q 超过6000个字符")
	}
	if payload.SL == "" {
		return payload, errors.New("sl 不能为空")
	}
	if payload.TL == "" || strings.EqualFold(payload.TL, "auto") {
		return payload, errors.New("tl 不能为空或 auto")
	}
	return payload, nil
}

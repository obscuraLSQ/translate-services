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

	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/logging"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// Server 服务器结构 (封装翻译服务喵～)
type Server struct {
	echo               *echo.Echo
	translationService translation.TranslationService
	config             *config.Config
	logger             *zerolog.Logger
	startedAt          time.Time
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

	if deps == nil || deps.TranslationService == nil {
		return nil, errors.New("translation service is required; assemble it in internal/app")
	}
	service := deps.TranslationService

	e := echo.New()

	s := &Server{
		echo:               e,
		translationService: service,
		config:             cfg,
		logger:             logger,
		startedAt:          time.Now(),
	}

	s.configureMiddleware()
	s.registerRoutes()

	return s, nil
}

// Start 启动服务器，参数: 监听地址字符串，返回: 启动失败的错误
func (s *Server) Start(addr string) error {
	return s.echo.Start(addr)
}

// Shutdown 优雅关闭服务器，参数: 上下文，用于超时控制，返回: 关闭时的错误
func (s *Server) Shutdown(ctx context.Context) error {
	return s.echo.Shutdown(ctx)
}

// translateHandler 处理翻译请求，参数: Echo 上下文，返回: 处理结果的错误
func (s *Server) translateHandler(c echo.Context) error {
	started := time.Now()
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
		s.translationLog(c, logging.ErrorFields(s.logger.Warn(), err), "translate_single", sl, tl, model, started).
			Int("input_chars", utf8.RuneCountInString(q)).Int("status", http.StatusBadGateway).
			Msg("翻译失败，返回上游错误")
		return BadGatewayWithDetails(c, ErrCodeTranslationFailed, "translation service unavailable", err.Error())
	}

	if resp == nil {
		s.translationLog(c, s.logger.Error(), "translate_single", sl, tl, model, started).
			Str("error_kind", "empty_response").Int("status", http.StatusBadGateway).
			Msg("翻译返回为空")
		return BadGatewayWithDetails(c, ErrCodeServiceUnavailable, "translation service unavailable", "empty response from translation provider")
	}
	if normalizer, ok := s.translationService.(translation.SingleResponseNormalizer); ok {
		resp, err = normalizer.NormalizeSingleResponse(resp, q)
		if err != nil {
			s.translationLog(c, logging.ErrorFields(s.logger.Warn(), err), "translate_single", sl, tl, model, started).
				Int("input_chars", utf8.RuneCountInString(q)).Int("status", http.StatusBadGateway).Msg("单条翻译结果无法归一化")
			return BadGatewayWithDetails(c, ErrCodeTranslationFailed, "translation service unavailable", err.Error())
		}
	}

	s.translationLog(c, s.logger.Info(), "translate_single", sl, tl, model, started).
		Str("detected_src", logging.Label(resp.Src)).Int("input_chars", utf8.RuneCountInString(q)).
		Int("returned_segments", len(resp.Sentences)).Int("status", http.StatusOK).Msg("翻译成功")

	return c.JSON(http.StatusOK, resp)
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
	if s.logger == nil {
		nop := zerolog.Nop()
		s.logger = &nop
	}
	s.echo.HideBanner = true
	s.echo.HidePort = true
	s.echo.Use(middleware.RequestID())
	s.echo.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			id := c.Response().Header().Get(echo.HeaderXRequestID)
			c.Set("log_request_id", id)
			logger := s.logger.With().Str("request_id", id).Logger()
			c.SetRequest(c.Request().WithContext(logger.WithContext(c.Request().Context())))
			return next(c)
		}
	})
	s.echo.Use(middleware.RecoverWithConfig(middleware.RecoverConfig{
		DisablePrintStack: true,
		LogErrorFunc: func(c echo.Context, _ error, _ []byte) error {
			logging.FromContext(c.Request().Context(), s.logger).Error().Str("error_kind", "panic").Msg("http_panic")
			return echo.ErrInternalServerError
		},
	}))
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
		LogMethod:  true,
		LogLatency: true,
		LogError:   true,
		LogValuesFunc: func(c echo.Context, v middleware.RequestLoggerValues) error {
			var event *zerolog.Event
			switch {
			case v.Error != nil:
				event = logging.ErrorFields(s.logger.Error(), v.Error)
			case v.Status >= http.StatusInternalServerError:
				event = s.logger.Error()
			case v.Status >= http.StatusBadRequest:
				event = s.logger.Warn()
			default:
				event = s.logger.Debug()
			}
			event = event.
				Str("method", v.Method).
				Str("route", safeRoute(c)).
				Str("request_id", requestLogID(c)).
				Int("status", v.Status).
				Int64("duration_ms", v.Latency.Milliseconds())
			event.Msg("http_request")
			return nil
		},
	}))

	s.echo.Use(echoprometheus.NewMiddleware("deeplx"))
}

// registerRoutes 注册路由，参数: 无（使用接收者），返回: 无
func (s *Server) registerRoutes() {
	s.echo.GET("/translate_a/single", s.translateHandler)
	s.echo.POST("/translate_a/single", s.translateHandler)
	s.echo.POST("/translate/batch", s.translateBatchHandler)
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

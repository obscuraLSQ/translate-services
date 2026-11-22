package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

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
	s.echo.POST("/translate/batch", s.translateBatchHandler)
	s.echo.GET(ideaV1Route, s.ideaTranslateHandler)
	s.echo.GET("/healthz", s.healthHandler)
	s.echo.GET("/metrics", echoprometheus.NewHandler())
}

package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/obscuraLSQ/translate-services/internal/logging"
	translationservice "github.com/obscuraLSQ/translate-services/internal/service"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// 使用 KISS Translator 自定义接口的默认聚合协议，数组下标就是批内 ID。
type batchRequest struct {
	Texts []string `json:"texts"`
	From  string   `json:"from"`
	To    string   `json:"to"`
}

type batchTranslation struct {
	Text string `json:"text"`
	Src  string `json:"src"`
}

func (s *Server) translateBatchHandler(c echo.Context) error {
	started := time.Now()
	if !strings.HasPrefix(strings.ToLower(c.Request().Header.Get(echo.HeaderContentType)), echo.MIMEApplicationJSON) {
		return BadRequest(c, ErrCodeInvalidRequest, "batch requires application/json")
	}
	var request batchRequest
	if err := c.Bind(&request); err != nil {
		return BadRequestWithDetails(c, ErrCodeInvalidRequest, "invalid batch payload", err.Error())
	}
	request.From = strings.TrimSpace(request.From)
	request.To = strings.TrimSpace(request.To)
	if request.From == "" {
		request.From = "auto"
	}
	if len(request.Texts) == 0 || request.To == "" || strings.EqualFold(request.To, "auto") {
		return BadRequest(c, ErrCodeInvalidRequest, "texts must be nonempty and to must be a target language")
	}

	prepared, err := translationservice.PrepareBatch(s.translationService, request.Texts)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, translation.ErrBatchResult) {
			status = http.StatusBadGateway
		}
		s.translationLog(c, logging.ErrorFields(s.logger.Warn(), err), "translate_batch", request.From, request.To, s.config.Translation.Model, started).
			Int("original_segments", len(request.Texts)).Int("status", status).Msg("批量准备失败")
		if errors.Is(err, translation.ErrBatchResult) {
			return BadGatewayWithDetails(c, ErrCodeTranslationFailed, "batch preparation failed", err.Error())
		}
		return BadRequest(c, ErrCodeInvalidRequest, err.Error())
	}
	results := make([]batchTranslation, len(request.Texts))
	texts := make([]string, 0, len(request.Texts))
	positions := make([]int, 0, len(request.Texts))
	for i, text := range prepared {
		results[i] = batchTranslation{Text: request.Texts[i], Src: request.From}
		if strings.TrimSpace(text) != "" {
			positions = append(positions, i)
			texts = append(texts, text)
		}
	}
	if len(texts) == 0 {
		s.logBatchSuccess(c, request, texts, 0, "", started)
		return c.JSON(http.StatusOK, results)
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), time.Duration(s.config.Server.GetRequestTimeout())*time.Second)
	defer cancel()
	response, err := translationservice.TranslateBatch(ctx, s.translationService, texts, request.From, request.To, s.config.Translation.Model)
	if err != nil {
		s.translationLog(c, logging.ErrorFields(s.logger.Warn(), err), "translate_batch", request.From, request.To, s.config.Translation.Model, started).
			Int("original_segments", len(request.Texts)).Int("submitted_segments", len(texts)).
			Int("input_chars", countBatchChars(texts)).Int("status", http.StatusBadGateway).Msg("批量翻译失败")
		return BadGatewayWithDetails(c, ErrCodeTranslationFailed, "batch translation failed", err.Error())
	}
	for i, position := range positions {
		results[position] = batchTranslation{Text: response.Segments[i].Text, Src: response.SourceLang}
	}
	s.logBatchSuccess(c, request, texts, len(response.Segments), response.SourceLang, started)
	return c.JSON(http.StatusOK, results)
}

func (s *Server) logBatchSuccess(c echo.Context, request batchRequest, texts []string, returned int, source string, started time.Time) {
	s.translationLog(c, s.logger.Info(), "translate_batch", request.From, request.To, s.config.Translation.Model, started).
		Str("detected_src", logging.Label(source)).Int("original_segments", len(request.Texts)).
		Int("submitted_segments", len(texts)).Int("returned_segments", returned).
		Int("output_segments", len(request.Texts)).Int("local_segments", len(request.Texts)-len(texts)).
		Int("input_chars", countBatchChars(texts)).Int("status", http.StatusOK).Msg("批量翻译成功")
}

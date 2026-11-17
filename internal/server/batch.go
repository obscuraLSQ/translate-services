package server

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	translationservice "github.com/obscuraLSQ/translate-services/internal/service"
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

	results := make([]batchTranslation, len(request.Texts))
	texts := make([]string, 0, len(request.Texts))
	positions := make([]int, 0, len(request.Texts))
	for i, text := range request.Texts {
		results[i] = batchTranslation{Text: text, Src: request.From}
		normalized := baidu.NormalizeBatchText(text)
		if normalized != "" {
			positions = append(positions, i)
			texts = append(texts, normalized)
		}
	}
	q := strings.Join(texts, "\n")
	if utf8.RuneCountInString(q) > baidu.MaxQueryChars || len(q) > baidu.MaxQueryBytes {
		return BadRequest(c, ErrCodeInvalidRequest, "batch exceeds 2000 characters or 6000 bytes; reduce plugin batch size")
	}
	if len(texts) == 0 {
		return c.JSON(http.StatusOK, results)
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), time.Duration(s.config.Server.GetRequestTimeout())*time.Second)
	defer cancel()
	response, err := translationservice.TranslateBatch(ctx, s.translationService, texts, request.From, request.To, s.config.Translation.Model)
	if err != nil {
		s.logger.Warn().Err(err).Str("handler", "translate_batch").Int("segments", len(texts)).Msg("批量翻译失败")
		return BadGatewayWithDetails(c, ErrCodeTranslationFailed, "batch translation failed", err.Error())
	}
	for i, position := range positions {
		results[position] = batchTranslation{Text: response.Segments[i].Text, Src: response.SourceLang}
	}
	return c.JSON(http.StatusOK, results)
}

package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"github.com/obscuraLSQ/translate-services/internal/logging"
	translationservice "github.com/obscuraLSQ/translate-services/internal/service"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

const ideaV1Route = "/idea/v1/translate"

// The plugin cannot supply our Bearer token. Only its explicitly registered
// GET entry point skips authentication; KISS and administrative routes do not.
func isIdeaTranslationRoute(c echo.Context) bool {
	return c.Request().Method == http.MethodGet && c.Path() == ideaV1Route
}

func (s *Server) ideaTranslateHandler(c echo.Context) error {
	started := time.Now()
	request := decodeIdeaTranslateRequest(c)
	if request.err != nil {
		return BadRequestWithDetails(c, ErrCodeInvalidRequest, "invalid translation request", request.err.Error())
	}
	ctx, cancel := context.WithTimeout(c.Request().Context(), time.Duration(s.config.Server.GetRequestTimeout())*time.Second)
	defer cancel()
	result, err := translationservice.TranslateBatch(ctx, s.translationService, []string{request.text}, request.source, request.target, s.config.Translation.Model)
	if err != nil {
		s.translationLog(c, logging.ErrorFields(s.logger.Warn(), err), "idea_translate_v1", request.source, request.target, s.config.Translation.Model, started).
			Int("input_chars", utf8.RuneCountInString(request.text)).Int("status", http.StatusBadGateway).Msg("IDEA 翻译失败")
		return BadGatewayWithDetails(c, ErrCodeTranslationFailed, "translation service unavailable", err.Error())
	}
	s.translationLog(c, s.logger.Info(), "idea_translate_v1", request.source, request.target, s.config.Translation.Model, started).
		Str("detected_src", logging.Label(result.SourceLang)).Int("input_chars", utf8.RuneCountInString(request.text)).
		Int("returned_segments", len(result.Segments)).Int("status", http.StatusOK).Msg("IDEA 翻译成功")
	return renderIdeaTranslation(c, result)
}

type ideaTextRequest struct {
	text, source, target string
	err                  error
}

func decodeIdeaTranslateRequest(c echo.Context) ideaTextRequest {
	text := c.QueryParam("query.text")
	source := strings.TrimSpace(c.QueryParam("query.source_language"))
	if source == "" {
		source = "auto"
	}
	target := strings.TrimSpace(c.QueryParam("query.target_language"))
	switch {
	case strings.TrimSpace(text) == "":
		return ideaTextRequest{err: errors.New("query.text is required")}
	case utf8.RuneCountInString(text) > 6000:
		return ideaTextRequest{err: errors.New("query.text exceeds 6000 characters")}
	case target == "" || strings.EqualFold(target, "auto"):
		return ideaTextRequest{err: errors.New("query.target_language must be a target language")}
	default:
		return ideaTextRequest{text: text, source: source, target: target}
	}
}

// This is the text-only subset consumed by TranslationPlugin's v1 parser.
// Dictionary, HTML-document translation and TTS are outside this adapter.
type ideaTranslation struct {
	Translation           string                 `json:"translation"`
	SourceLanguage        string                 `json:"sourceLanguage"`
	SourceTransliteration string                 `json:"sourceTransliteration"`
	TargetTransliteration string                 `json:"targetTransliteration"`
	Sentences             []ideaSentence          `json:"sentences"`
	DetectedLanguages     ideaDetectedLanguages  `json:"detectedLanguages"`
}

type ideaSentence struct {
	Original    string `json:"orig"`
	Translation string `json:"trans"`
}

type ideaDetectedLanguages struct {
	SourceLanguages []string  `json:"srclangs"`
	Confidences     []float64 `json:"srclangsConfidences"`
	Extended        []string  `json:"extendedSrclangs"`
}

func renderIdeaTranslation(c echo.Context, response *translation.BatchResult) error {
	source := strings.TrimSpace(response.SourceLang)
	if source == "" {
		source = strings.TrimSpace(c.QueryParam("query.source_language"))
		if source == "" {
			source = "auto"
		}
	}
	parts := make([]string, len(response.Segments))
	sentences := make([]ideaSentence, len(response.Segments))
	for i, segment := range response.Segments {
		parts[i] = segment.Text
		sentences[i] = ideaSentence{Original: segment.Original, Translation: segment.Text}
	}
	return c.JSON(http.StatusOK, ideaTranslation{
		Translation: strings.Join(parts, "\n"), SourceLanguage: source,
		Sentences: sentences,
		DetectedLanguages: ideaDetectedLanguages{
			SourceLanguages: []string{source}, Confidences: []float64{}, Extended: []string{},
		},
	})
}

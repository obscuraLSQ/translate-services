package baidu

import (
	"regexp"
	"strings"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

var (
	// 百度只接收待翻译文本，不接收 kiss-translator 传来的 HTML 标记和实体。
	baiduHTMLTagPattern    = regexp.MustCompile(`<[^>]+>`)
	baiduHTMLEntityPattern = regexp.MustCompile(`&[a-zA-Z]+;|&#\d+;`)
)

// cleanBaiduText 按类型移除上游 Google 兼容请求中的 HTML 内容并归一化空白。
// 标签与实体分开处理，便于后续扩展其他百度专用清洗规则。
func cleanBaiduText(q string) string {
	q = baiduHTMLTagPattern.ReplaceAllString(q, "")
	q = baiduHTMLEntityPattern.ReplaceAllString(q, "")
	lines := strings.Split(q, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func (b *BaiduTranslator) CacheKeyVariants(q, sl, tl, model string) []translation.CacheKeyVariant {
	cleaned := cleanBaiduText(q)
	sl = baiduSourceLanguage(sl)
	variants := []translation.CacheKeyVariant{{Text: cleaned, SourceLang: sl, TargetLang: tl, Model: model}}
	if baiduLanguage(sl) != "auto" {
		variants = append(variants, translation.CacheKeyVariant{Text: cleaned, SourceLang: "auto", TargetLang: tl, Model: model})
	}
	return variants
}

// NormalizeBatchText cleans a node and folds it into one upstream line.
func NormalizeBatchText(text string) string {
	return strings.Join(strings.Fields(cleanBaiduText(text)), " ")
}

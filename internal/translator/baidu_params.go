package translator

// baiduTranslationParams 是通用文本和大模型翻译共同的语言请求参数。
// 两种接口的鉴权、请求编码和专用参数仍由各自 provider 负责。
type baiduTranslationParams struct {
	Q    string `json:"q"`
	From string `json:"from"`
	To   string `json:"to"`
}

func newBaiduTranslationParams(q, sl, tl string) baiduTranslationParams {
	return baiduTranslationParams{Q: q, From: baiduSourceLanguage(sl), To: baiduLanguage(tl)}
}

// baiduSourceLanguage 保留显式英文，其余交给百度检测，避免客户端误判源语言。
// 目标语言继续使用 baiduLanguage 的完整映射。
func baiduSourceLanguage(source string) string {
	if baiduLanguage(source) == "en" {
		return "en"
	}
	return "auto"
}

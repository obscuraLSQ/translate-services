package translator

// baiduTranslationParams 是通用文本和大模型翻译共同的语言请求参数。
// 两种接口的鉴权、请求编码和专用参数仍由各自 provider 负责。
type baiduTranslationParams struct {
	Q    string `json:"q"`
	From string `json:"from"`
	To   string `json:"to"`
}

func newBaiduTranslationParams(q, sl, tl string) baiduTranslationParams {
	return baiduTranslationParams{Q: q, From: baiduLanguage(sl), To: baiduLanguage(tl)}
}

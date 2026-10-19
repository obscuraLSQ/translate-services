package translator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/XgzK/translate-services/internal/translation"
)

const (
	defaultBaiduBaseURL = "https://aip.baidubce.com"
	maxBaiduQueryBytes  = 6000
)

type BaiduTranslator struct {
	config      BaiduConfig
	client      *http.Client
	baseURL     string
	mu          sync.Mutex
	accessToken string
	tokenExpiry time.Time
}

type baiduTokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
	Error       string `json:"error"`
	ErrorDesc   string `json:"error_description"`
}

type baiduTranslateResponse struct {
	Result *struct {
		From        string `json:"from"`
		To          string `json:"to"`
		TransResult []struct {
			Src string `json:"src"`
			Dst string `json:"dst"`
		} `json:"trans_result"`
	} `json:"result"`
	ErrorCode int    `json:"error_code"`
	ErrorMsg  string `json:"error_msg"`
}

// NewBaiduTranslator creates a Baidu translation service from provider-specific settings.
func NewBaiduTranslator(config BaiduConfig) (*BaiduTranslator, error) {
	if strings.TrimSpace(config.AccessToken) == "" &&
		(strings.TrimSpace(config.AppID) == "" || strings.TrimSpace(config.SecretKey) == "") {
		return nil, errors.New("百度翻译需要 access token 或 app id/secret key")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaiduBaseURL
	}
	return &BaiduTranslator{
		config:  config,
		client:  &http.Client{Timeout: 10 * time.Second},
		baseURL: baseURL,
	}, nil
}

func (b *BaiduTranslator) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	return b.TranslateWithModel(ctx, q, sl, tl, dt, "")
}

func (b *BaiduTranslator) TranslateWithModel(ctx context.Context, q, sl, tl string, dt []string, _ string) (*translation.Response, error) {
	if len([]byte(q)) > maxBaiduQueryBytes {
		return nil, fmt.Errorf("百度翻译文本超过 %d 字节限制", maxBaiduQueryBytes)
	}
	if strings.TrimSpace(q) == "" {
		return nil, errors.New("翻译文本不能为空")
	}
	if strings.TrimSpace(tl) == "" {
		return nil, errors.New("目标语言不能为空")
	}

	token, err := b.getAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]string{
		"from": baiduLanguage(sl),
		"to":   baiduLanguage(tl),
		"q":    q,
	})
	if err != nil {
		return nil, fmt.Errorf("序列化百度翻译请求失败: %w", err)
	}
	endpoint := b.baseURL + "/rpc/2.0/mt/texttrans/v2?access_token=" + url.QueryEscape(token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("创建百度翻译请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求百度翻译失败: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取百度翻译响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("百度翻译返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var result baiduTranslateResponse
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("解析百度翻译响应失败: %w", err)
	}
	if result.ErrorCode != 0 || result.Result == nil {
		return nil, fmt.Errorf("百度翻译失败 (%d): %s", result.ErrorCode, result.ErrorMsg)
	}

	response := &translation.Response{Src: result.Result.From}
	if response.Src == "" {
		response.Src = baiduLanguage(sl)
	}
	response.Src = normalizeBaiduSource(response.Src)
	response.LDResult = &translation.LanguageDetectionResult{Srclangs: []string{response.Src}, SrclangsConfidences: []float64{0.99}}
	if includes(dt, "t") || len(dt) == 0 {
		for _, sentence := range result.Result.TransResult {
			response.Sentences = append(response.Sentences, translation.Sentence{Orig: sentence.Src, Trans: sentence.Dst, Backend: 1})
		}
	}
	return response, nil
}

func (b *BaiduTranslator) getAccessToken(ctx context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.accessToken != "" && time.Now().Before(b.tokenExpiry) {
		return b.accessToken, nil
	}
	if strings.TrimSpace(b.config.AccessToken) != "" {
		b.accessToken = b.config.AccessToken
		b.tokenExpiry = time.Now().Add(24 * time.Hour)
		return b.accessToken, nil
	}
	endpoint := b.baseURL + "/oauth/2.0/token?grant_type=client_credentials&client_id=" + url.QueryEscape(b.config.AppID) + "&client_secret=" + url.QueryEscape(b.config.SecretKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("创建百度 token 请求失败: %w", err)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求百度 token 失败: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取百度 token 响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("百度 token 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var token baiduTokenResponse
	if err := json.Unmarshal(data, &token); err != nil {
		return "", fmt.Errorf("解析百度 token 响应失败: %w", err)
	}
	if token.AccessToken == "" {
		return "", fmt.Errorf("获取百度 token 失败: %s %s", token.Error, token.ErrorDesc)
	}
	b.accessToken = token.AccessToken
	ttl := time.Duration(token.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = time.Hour
	}
	b.tokenExpiry = time.Now().Add(ttl - time.Minute)
	return b.accessToken, nil
}

func (b *BaiduTranslator) GetName() string { return "Baidu" }

func (b *BaiduTranslator) IsAvailable() bool {
	return strings.TrimSpace(b.config.AccessToken) != "" ||
		(strings.TrimSpace(b.config.AppID) != "" && strings.TrimSpace(b.config.SecretKey) != "")
}

func baiduLanguage(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "", "auto":
		return "auto"
	case "zh-cn", "zh-hans", "zh":
		return "zh"
	case "zh-tw", "zh-hant":
		return "cht"
	case "en-us", "en-gb":
		return "en"
	case "ja":
		return "jp"
	case "ko":
		return "kor"
	default:
		return strings.ToLower(strings.TrimSpace(code))
	}
}

func normalizeBaiduSource(code string) string {
	if code == "zh" {
		return "zh-CN"
	}
	if code == "cht" {
		return "zh-TW"
	}
	if code == "jp" {
		return "ja"
	}
	if code == "kor" {
		return "ko"
	}
	return code
}

func includes(values []string, wanted string) bool {
	for _, value := range values {
		if strings.EqualFold(value, wanted) {
			return true
		}
	}
	return false
}

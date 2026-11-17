package baidu_llm_test

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/config"
)

var live = flag.Bool("live", false, "发送真实百度大模型翻译请求")

// TestBaiduLLMDocumentInjection 使用报错原文验证 auto → zh，仅显式指定 -live 时调用上游。
func TestBaiduLLMDocumentInjection(t *testing.T) {
	if !*live {
		t.Skip("真实接口测试：使用 -live 开启")
	}
	if os.Getenv("CONFIG_FILE") == "" {
		t.Setenv("CONFIG_FILE", "../../config.example.yaml")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.Translation.BaiduLLM
	if c.AppID == "" || c.APIKey == "" || c.BaseURL == "" {
		t.Fatal("请配置 translation.baidu_llm 的 app_id、api_key 和 base_url")
	}
	payload := map[string]string{
		"appid": c.AppID,
		"from":  "auto",
		"to":    "zh",
		"q":     "Document injection <i1>ETL framework</i1> for Data Engineering.",
	}
	if c.ModelType != "" {
		payload["model_type"] = c.ModelType
	}
	if c.Reference != "" {
		payload["reference"] = c.Reference
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	// 诊断输出保留实际参数，但隐藏凭据。
	redact := func(s string) string {
		for _, secret := range []string{c.APIKey, c.AppID} {
			s = strings.ReplaceAll(s, secret, "[REDACTED]")
		}
		return s
	}
	t.Logf("request: %s", redact(string(body)))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL, bytes.NewReader(body))
	if err != nil {
		t.Fatal(redact(err.Error()))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(redact(err.Error()))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("HTTP %d response: %s", resp.StatusCode, redact(string(data)))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("上游 HTTP 状态异常: %d", resp.StatusCode)
	}
	var result struct {
		ErrorCode   json.RawMessage `json:"error_code"`
		TransResult []struct {
			Dst string `json:"dst"`
		} `json:"trans_result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.ErrorCode) != 0 {
		t.Fatal("百度返回业务错误，见上方脱敏响应")
	}
	if len(result.TransResult) == 0 || result.TransResult[0].Dst == "" {
		t.Fatal("响应中没有翻译结果")
	}
}

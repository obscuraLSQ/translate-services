package baidu

import (
	"context"
	"encoding/json"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBaiduSourceLanguageFallbackRequests(t *testing.T) {
	for _, provider := range []string{"text", "nmt", "llm"} {
		for _, source := range []struct{ input, want string }{
			{"en", "en"}, {" EN ", "en"}, {"en-US", "en"}, {"en-GB", "en"},
			{"es", "auto"}, {"spa", "auto"}, {"fr", "auto"}, {"zh-CN", "auto"},
			{"ja", "auto"}, {"invalid", "auto"}, {"auto", "auto"}, {"", "auto"},
		} {
			t.Run(provider+"/"+source.input, func(t *testing.T) {
				calls := 0
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					var from, to, query string
					if provider == "text" {
						if err := r.ParseForm(); err != nil {
							t.Error(err)
						}
						from, to, query = r.Form.Get("from"), r.Form.Get("to"), r.Form.Get("q")
					} else {
						var body map[string]string
						if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
							t.Error(err)
						}
						from, to, query = body["from"], body["to"], body["q"]
						if body["model_type"] != provider {
							t.Errorf("model=%q want=%q", body["model_type"], provider)
						}
					}
					if from != source.want || to != "zh" || query != "5 Common Misconceptions About Día de los Muertos" {
						t.Errorf("request from=%q to=%q q=%q; want from=%q", from, to, query, source.want)
					}
					_, _ = w.Write([]byte(`{"from":"en","to":"zh","trans_result":[{"src":"title","dst":"关于亡灵节的五个常见误解"}]}`))
				}))
				defer upstream.Close()
				var service translation.TranslationService
				var err error
				if provider == "text" {
					service, err = NewBaiduTranslator(Config{AppID: "app", AppKey: "key", BaseURL: upstream.URL})
				} else {
					service, err = NewBaiduLLMTranslator(LLMConfig{AppID: "app", APIKey: "key", BaseURL: upstream.URL, ModelType: provider})
				}
				if err != nil {
					t.Fatal(err)
				}
				response, err := service.TranslateBatch(context.Background(), []string{"5 Common Misconceptions About Día de los Muertos"}, source.input, "zh-CN", "")
				if err != nil || response == nil || response.SourceLang != "en" || calls != 1 {
					t.Fatalf("response=%v err=%v calls=%d", response, err, calls)
				}
			})
		}
	}
}

func TestBaiduSourceFallbackPreservesTargetMapping(t *testing.T) {
	for _, target := range []struct{ input, want string }{
		{"zh-CN", "zh"}, {"zh-TW", "cht"}, {"ja", "jp"}, {"ko", "kor"}, {"en", "en"}, {"fr", "fr"},
	} {
		params := newBaiduTranslationParams("hello", "es", target.input)
		if params.From != "auto" || params.To != target.want {
			t.Fatalf("target=%s params=%+v", target.input, params)
		}
	}
}

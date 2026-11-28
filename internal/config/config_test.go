package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestValidate 测试配置校验逻辑，参数: 测试实例，返回: 无
func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{
			name: "valid config",
			cfg: Config{
				Port:  "8080",
				Debug: false,
				Translation: TranslationConfig{
					ServiceType: "baidu",
					Baidu:       BaiduConfig{AppID: "app", AppKey: "key"},
				},
			},
			wantErr: false,
		},
		{
			name: "removed service rejected",
			cfg: Config{
				Port:  "8080",
				Debug: false,
				Translation: TranslationConfig{
					ServiceType: "deeplx",
				},
			},
			wantErr: true,
		},
		{
			name: "invalid port",
			cfg: Config{
				Port: "70000",
				Translation: TranslationConfig{
					ServiceType: "deeplx",
				},
			},
			wantErr: true,
		},
		{
			name: "missing service type",
			cfg: Config{
				Port:        "8080",
				Translation: TranslationConfig{},
			},
			wantErr: true,
		},
		{
			name: "valid baidu config",
			cfg: Config{
				Port: "8080",
				Translation: TranslationConfig{
					ServiceType: "baidu",
					Baidu:       BaiduConfig{AppID: "app", AppKey: "key"},
				},
			},
			wantErr: false,
		},
		{
			name: "missing baidu app key",
			cfg: Config{
				Port: "8080",
				Translation: TranslationConfig{
					ServiceType: "baidu",
					Baidu:       BaiduConfig{AppID: "app"},
				},
			},
			wantErr: true,
		},
		{
			name: "valid baidu fallback config",
			cfg: Config{
				Port: "8080",
				Translation: TranslationConfig{
					ServiceType:          "baidu",
					BaiduFallbackEnabled: true,
					Baidu:                BaiduConfig{AppID: "app", AppKey: "key"},
					BaiduLLM:             BaiduLLMConfig{AppID: "app", APIKey: "key", BaseURL: "https://example.test"},
				},
			},
			wantErr: false,
		},
		{
			name: "baidu fallback requires llm credentials",
			cfg: Config{
				Port: "8080",
				Translation: TranslationConfig{
					ServiceType:          "baidu",
					BaiduFallbackEnabled: true,
					Baidu:                BaiduConfig{AppID: "app", AppKey: "key"},
				},
			},
			wantErr: true,
		},
		{
			name: "baidu fallback requires general text provider",
			cfg: Config{
				Port: "8080",
				Translation: TranslationConfig{
					ServiceType:          "baidu_llm",
					BaiduFallbackEnabled: true,
					BaiduLLM:             BaiduLLMConfig{AppID: "app", APIKey: "key", BaseURL: "https://example.test"},
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDefaultConfigUsesBaidu(t *testing.T) {
	if got := defaultConfig().Translation.ServiceType; got != "baidu" {
		t.Fatalf("default service type = %q, want baidu", got)
	}
}

func TestCacheDefaults(t *testing.T) {
	cfg := defaultConfig()
	if got := cfg.Cache.GetTTL(); got != 72*time.Hour {
		t.Fatalf("default cache TTL = %s, want 72h", got)
	}
}

func TestEmptyCacheTTLUsesThreeDays(t *testing.T) {
	for _, ttl := range []string{"", "0", "invalid"} {
		cfg := CacheConfig{TTL: ttl}
		if got := cfg.GetTTL(); got != 72*time.Hour {
			t.Fatalf("TTL %q = %s, want 72h", ttl, got)
		}
	}
}

// TestLoadFromFile 测试从文件加载配置，参数: 测试实例，返回: 无
func TestLoadFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	data := `
port: "9000"
debug: true
translation:
  service_type: "baidu"
  baidu:
    app_id: "file-app"
    app_key: "file-key"
server:
  access_token: "file-token"
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatalf("写入配置文件失败: %v", err)
	}

	t.Setenv("CONFIG_FILE", path)
	t.Setenv("ACCESS_TOKEN", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Port != "9000" || !cfg.Debug {
		t.Fatalf("Load() 未解析顶层字段: %#v", cfg)
	}
	if cfg.Translation.ServiceType != "baidu" ||
		cfg.Translation.Baidu.AppID != "file-app" ||
		cfg.Translation.Baidu.AppKey != "file-key" {
		t.Fatalf("Load() 未解析 translation 字段: %#v", cfg.Translation)
	}
	if cfg.Server.AccessToken != "" {
		t.Fatal("Load() 不应从 YAML 读取 server.access_token")
	}
}

// TestLoadEnvOverrides 测试环境变量覆盖配置，参数: 测试实例，返回: 无
func TestLoadEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("port: \"8080\"\nserver:\n  access_token: file-token\n"), 0o600); err != nil {
		t.Fatalf("写入配置文件失败: %v", err)
	}
	t.Setenv("CONFIG_FILE", path)
	t.Setenv("PORT", "9100")
	t.Setenv("DEBUG", "true")
	t.Setenv("TRANSLATION_SERVICE", "baidu")
	t.Setenv("BAIDU_APP_ID", "env-app")
	t.Setenv("BAIDU_APP_KEY", "env-key")
	t.Setenv("BAIDU_FALLBACK_ENABLED", "true")
	t.Setenv("ACCESS_TOKEN", "env-token")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Port != "9100" || !cfg.Debug {
		t.Fatalf("环境变量未覆盖顶层字段: %#v", cfg)
	}
	if cfg.Translation.ServiceType != "baidu" ||
		cfg.Translation.Baidu.AppID != "env-app" ||
		cfg.Translation.Baidu.AppKey != "env-key" ||
		!cfg.Translation.BaiduFallbackEnabled {
		t.Fatalf("环境变量未覆盖 translation 字段: %#v", cfg.Translation)
	}
	if cfg.Server.AccessToken != "env-token" {
		t.Fatal("Load() 未读取 ACCESS_TOKEN")
	}
}

func TestLoadAccessTokenRequiresEnvironmentVariable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("port: \"8080\"\nserver:\n  access_token: yaml-token\n"), 0o600); err != nil {
		t.Fatalf("写入配置文件失败: %v", err)
	}
	t.Setenv("CONFIG_FILE", path)
	t.Setenv("ACCESS_TOKEN", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Server.AccessToken != "" {
		t.Fatalf("YAML token must be ignored, got %q", cfg.Server.AccessToken)
	}
}

func TestLoadMissingConfigDoesNotUseExampleConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.example.yaml"), []byte(`
port: "9123"
translation:
  service_type: "custom"
  api_key: "sk-example"
`), 0o600); err != nil {
		t.Fatalf("写入示例配置失败: %v", err)
	}
	t.Chdir(dir)
	t.Setenv("CONFIG_FILE", "")

	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "config.yaml") {
		t.Fatalf("缺少 config.yaml 时应报错，实际 error=%v", err)
	}
}

func TestRemovedDeepLXEnvironmentAliasesAreIgnored(t *testing.T) {
	t.Setenv("TRANSLATION_SERVICE", "")
	t.Setenv("TRANSLATION_MODEL", "")
	t.Setenv("DEEPLX_SERVICE", "deeplx")
	t.Setenv("DEEPLX_MODEL", "obsolete")
	t.Setenv("DEEPLX_API_KEY", "obsolete")
	t.Setenv("DEEPLX_BASE_URL", "https://obsolete.test")
	cfg := defaultConfig()
	applyEnvOverrides(cfg)
	if cfg.Translation.ServiceType != "baidu" || cfg.Translation.Model != "" {
		t.Fatalf("obsolete aliases applied: %+v", cfg.Translation)
	}
}

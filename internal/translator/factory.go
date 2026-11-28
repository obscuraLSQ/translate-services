package translator

import "github.com/obscuraLSQ/translate-services/internal/app"

// Temporary compatibility aliases. Application assembly lives in internal/app.
type ServiceType = app.ServiceType
type TranslationServiceFactory = app.TranslationServiceFactory

const (
	ServiceTypeBaidu    = app.ServiceTypeBaidu
	ServiceTypeBaiduLLM = app.ServiceTypeBaiduLLM
)

func NewFactory() *TranslationServiceFactory { return app.NewFactory() }

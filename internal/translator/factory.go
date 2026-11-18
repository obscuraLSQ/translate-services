package translator

import "github.com/obscuraLSQ/translate-services/internal/app"

// Temporary compatibility aliases. Application assembly lives in internal/app.
type ServiceType = app.ServiceType
type TranslationServiceFactory = app.TranslationServiceFactory

const (
	ServiceTypeDeepLX   = app.ServiceTypeDeepLX
	ServiceTypeBaidu    = app.ServiceTypeBaidu
	ServiceTypeBaiduLLM = app.ServiceTypeBaiduLLM
	ServiceTypeYoudao   = app.ServiceTypeYoudao
	ServiceTypeGoogle   = app.ServiceTypeGoogle
	ServiceTypeCustom   = app.ServiceTypeCustom
)

func NewFactory() *TranslationServiceFactory { return app.NewFactory() }

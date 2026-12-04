package service

import (
	"github.com/smarttoken-foundry/stf/internal/config"
	"github.com/smarttoken-foundry/stf/internal/util/responseheaders"
)

func compileResponseHeaderFilter(cfg *config.Config) *responseheaders.CompiledHeaderFilter {
	if cfg == nil {
		return nil
	}
	return responseheaders.CompileHeaderFilter(cfg.Security.ResponseHeaders)
}

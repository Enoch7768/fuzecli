package app

import (
	"github.com/Enoch7768/fuzecli/internal/config"
	"github.com/Enoch7768/fuzecli/internal/provider"
	"github.com/Enoch7768/fuzecli/internal/providerfactory"
)

func buildProviders(c config.Config) []provider.Provider {
	return providerfactory.New(c)
}

func (a *App) ReloadProviders() {
	c := a.Config
	defaults := make(map[string]string, len(c.Providers))
	for name, cfg := range c.Providers {
		defaults[name] = cfg.DefaultModel
	}
	a.Registry = provider.NewRegistry(c.FallbackOrder, defaults, buildProviders(c)...)
	a.Registry.SetExplicitFallback(c.AllowProviderFallback)
}

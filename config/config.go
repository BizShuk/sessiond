// Package config is sessiond's typed wrapper around gosdk viper. It owns all
// configuration keys (defaults + names) so the rest of the codebase never
// touches os.Getenv or viper directly.
//
// Resolution order (gosdk default):
//
//  1. defaults registered via SetDefault below
//  2. YAML/JSON/env files in ./conf and ~/.config/superset/conf/
//  3. explicit APP_* environment variables checked by the getters below
package config

import (
	gosdkcfg "github.com/bizshuk/gosdk/v2/config"
	"github.com/bizshuk/sessiond/config/example"

	"github.com/spf13/viper"
)

// APP_NAME decides the config directory: ~/.config/superset.
const APP_NAME = "superset"

// Load runs gosdk's config.Default with config/example/settings.example.json as
// the lowest layer — the single source of sessiond's defaults.
func Load() {
	gosdkcfg.Default(gosdkcfg.WithAppName(APP_NAME), gosdkcfg.WithDefaultValue(string(example.Settings)))
}

// HookPaused reports whether one named hook is disabled.
// The flag lives at sessiond.hooks.<name>.paused in settings.json.
func HookPaused(name string) (bool, error) {
	if name == "" {
		return false, nil
	}
	return viper.GetBool("sessiond.hooks." + name + ".paused"), nil
}

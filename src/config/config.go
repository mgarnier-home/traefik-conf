// Package config lit config.yml, relu à chaque appel de Traefik.
package config

import (
	"fmt"
	"strings"

	"github.com/mgarnier-home/utils/common"
)

type DefaultTLS struct {
	CertResolver string `yaml:"defaultCertResolver"`
	Options      string `yaml:"defaultOptions"`
}

// Config est le contenu de config.yml. Les clés de la 2.x qui ne servent plus (hosts, proxies) sont
// ignorées, pour que le même fichier convienne aux deux versions.
type Config struct {
	DomainName             string      `yaml:"domainName"`
	DefaultEntrypoints     string      `yaml:"defaultEntrypoints"`
	DefaultMiddlewares     string      `yaml:"defaultMiddlewares"`
	DefaultTLS             *DefaultTLS `yaml:"defaultTls"`
	SablierURL             string      `yaml:"sablierUrl"`
	SablierTheme           string      `yaml:"sablierTheme"`
	SablierSessionDuration string      `yaml:"sablierSessionDuration"`
}

// Load lit et valide config.yml.
func Load(path string) (*Config, error) {
	cfg, err := common.ReadYamlFile[Config](path)
	if err != nil {
		return nil, fmt.Errorf("lecture de la configuration : %w", err)
	}
	// Sans ce contrôle, une faute de frappe sur defaultMiddlewares donnerait des routes sans protection.
	for _, required := range []struct{ key, value string }{
		{"domainName", cfg.DomainName},
		{"defaultEntrypoints", cfg.DefaultEntrypoints},
		{"defaultMiddlewares", cfg.DefaultMiddlewares},
	} {
		if len(SplitList(required.value)) == 0 {
			return nil, fmt.Errorf("configuration : %s est obligatoire", required.key)
		}
	}
	if cfg.SablierTheme == "" {
		cfg.SablierTheme = "default"
	}
	if cfg.SablierSessionDuration == "" {
		cfg.SablierSessionDuration = "5m"
	}
	return cfg, nil
}

// SplitList découpe une liste séparée par des virgules, sans espaces ni éléments vides.
func SplitList(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

package main

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/mgarnier-home/utils/common"
)

// Env est lu par config.GetConfig de utils.
type Env struct {
	ServerPort   int      `key:"SERVER_PORT" default-value:"3000"`
	DataFilePath string   `key:"DATA_FILE_PATH" required:"true"`
	DockerHosts  []string `key:"DOCKER_HOSTS" required:"true"`
}

// Host est un hôte Docker, joint via son docker-socket-proxy.
type Host struct {
	Name string
	URL  string
	IP   string // sert aussi à joindre les services de l'hôte
}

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

func parseHosts(entries []string) ([]Host, error) {
	var hosts []Host
	seen := map[string]bool{}
	for _, entry := range entries {
		name, rawURL, _ := strings.Cut(entry, "=")
		name, rawURL = strings.TrimSpace(name), strings.TrimRight(strings.TrimSpace(rawURL), "/")
		u, err := url.Parse(rawURL)
		if name == "" || err != nil || u.Scheme != "http" || u.Hostname() == "" {
			return nil, fmt.Errorf("DOCKER_HOSTS : entrée invalide %q (attendu nom=http://ip:port)", entry)
		}
		// Les routeurs sont nommés en minuscules : deux noms qui ne diffèrent que par la casse se mélangeraient.
		key := strings.ToLower(name)
		if seen[key] {
			return nil, fmt.Errorf("DOCKER_HOSTS : hôte en double %q", entry)
		}
		seen[key] = true
		hosts = append(hosts, Host{Name: name, URL: rawURL, IP: u.Hostname()})
	}
	return hosts, nil
}

func loadConfig(path string) (*Config, error) {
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
		if len(splitList(required.value)) == 0 {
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

// splitList découpe une liste séparée par des virgules, sans espaces ni éléments vides.
func splitList(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

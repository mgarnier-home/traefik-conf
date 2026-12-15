package collector

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mgarnier-home/utils/logger"

	"github.com/mgarnier-home/traefik-conf/config"
	"github.com/mgarnier-home/traefik-conf/docker"
	"github.com/mgarnier-home/traefik-conf/routes"
)

// ErrNoRoutes évite d'envoyer une configuration vide : sur une erreur, Traefik garde la précédente.
var ErrNoRoutes = errors.New("aucune route connue")

type Stats struct {
	LastRequestAt      *time.Time  `json:"lastRequestAt"`
	ConfigError        *string     `json:"configError"`
	Routers            int         `json:"routers"`
	Hosts              []HostStats `json:"hosts"`
	UnprotectedRouters []string    `json:"unprotectedRouters"`
	Warnings           []string    `json:"warnings"`
}

type HostStats struct {
	Name          string     `json:"name"`
	Reachable     bool       `json:"reachable"`
	Routers       int        `json:"routers"`
	LastSuccessAt *time.Time `json:"lastSuccessAt"`
	Error         *string    `json:"error"`
}

// hostState est le dernier état connu d'un hôte, conservé dans le fichier d'état.
type hostState struct {
	LastSuccessAt time.Time          `json:"lastSuccessAt"`
	Containers    []docker.Container `json:"containers"`
}

// Collector lit les hôtes à chaque appel de Traefik et garde le dernier état connu de chacun.
type Collector struct {
	Hosts      []docker.Host
	ConfigPath string
	StatePath  string
	Timeout    time.Duration // par hôte ; Traefik abandonne au bout de 5 s

	collecting sync.Mutex // une collecte à la fois ; protège states et dirty
	states     map[string]hostState
	dirty      bool // l'état en mémoire n'est pas encore sur disque

	// mu ne protège que stats et n'est jamais tenu pendant une lecture ou une écriture : /stats doit
	// répondre même si le disque, en NFS, se fige.
	mu    sync.Mutex
	stats Stats
}

// New charge le dernier état connu ; un fichier d'état absent ou illisible donne un état vide.
func New(hosts []docker.Host, configPath string) *Collector {
	c := &Collector{
		Hosts:      hosts,
		ConfigPath: configPath,
		StatePath:  strings.TrimSuffix(configPath, filepath.Ext(configPath)) + ".state.json",
		Timeout:    3 * time.Second,
		stats:      Stats{UnprotectedRouters: []string{}, Warnings: []string{}},
	}
	c.loadState()
	for _, h := range hosts {
		c.stats.Hosts = append(c.stats.Hosts, HostStats{Name: h.Name, LastSuccessAt: c.lastSuccess(h.Name)})
	}
	return c
}

func (c *Collector) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}

// Collect ne prend pas le contexte de la requête : un client qui raccroche ne doit pas faire passer les
// hôtes pour injoignables.
func (c *Collector) Collect() (*routes.DynamicConfig, error) {
	c.collecting.Lock()
	defer c.collecting.Unlock()

	cfg, err := config.Load(c.ConfigPath)
	if err != nil {
		c.recordConfigError(err)
		return nil, err
	}
	results := c.readHosts()
	now := time.Now().UTC().Truncate(time.Second)
	known := c.applyResults(results, now)
	result := routes.Build(known, cfg)
	c.updateStats(results, result, now)
	c.saveState()

	if len(result.Config.HTTP.Routers) == 0 {
		return nil, ErrNoRoutes
	}
	return &result.Config, nil
}

type hostResult struct {
	containers []docker.Container
	err        error
}

func (c *Collector) readHosts() []hostResult {
	ctx, cancel := context.WithTimeout(context.Background(), c.Timeout)
	defer cancel()
	results := make([]hostResult, len(c.Hosts))
	var wg sync.WaitGroup
	for i, h := range c.Hosts {
		wg.Go(func() {
			results[i].containers, results[i].err = docker.ListContainers(ctx, h.URL)
		})
	}
	wg.Wait()
	return results
}

// applyResults met à jour le dernier état connu et renvoie celui de chaque hôte déjà lu.
func (c *Collector) applyResults(results []hostResult, now time.Time) []routes.HostContainers {
	var known []routes.HostContainers
	for i, h := range c.Hosts {
		state, ok := c.states[h.Name]
		if results[i].err == nil {
			if !ok || !reflect.DeepEqual(state.Containers, results[i].containers) {
				c.dirty = true
			}
			state, ok = hostState{LastSuccessAt: now, Containers: results[i].containers}, true
			c.states[h.Name] = state
		}
		if ok {
			known = append(known, routes.HostContainers{Host: h, Containers: state.Containers})
		}
	}
	return known
}

func (c *Collector) updateStats(results []hostResult, result routes.Result, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	previous := c.stats
	if previous.ConfigError != nil {
		logger.Infof("Configuration de nouveau lisible")
	}
	c.stats = Stats{
		LastRequestAt:      &now,
		Routers:            len(result.Config.HTTP.Routers),
		UnprotectedRouters: result.Unprotected,
		Warnings:           result.Warnings,
	}
	for i, h := range c.Hosts {
		host := HostStats{Name: h.Name, Reachable: results[i].err == nil, Routers: result.ByHost[h.Name], LastSuccessAt: c.lastSuccess(h.Name)}
		if err := results[i].err; err != nil {
			message := err.Error()
			host.Error = &message
		}
		logHostChange(previous.Hosts[i], host)
		c.stats.Hosts = append(c.stats.Hosts, host)
	}
	for _, warning := range result.Warnings {
		if !slices.Contains(previous.Warnings, warning) {
			logger.Warnf("%s", warning)
		}
	}
}

// logHostChange journalise les changements seulement : Traefik appelle toutes les 10 s.
func logHostChange(previous, current HostStats) {
	switch {
	case !current.Reachable && (previous.Reachable || previous.Error == nil):
		logger.Errorf("%s injoignable : %s", current.Name, *current.Error)
	case current.Reachable && !previous.Reachable:
		logger.Infof("%s joignable, %d routeurs", current.Name, current.Routers)
	}
}

func (c *Collector) recordConfigError(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	message := err.Error()
	if c.stats.ConfigError == nil || *c.stats.ConfigError != message {
		logger.Errorf("%s", message)
	}
	now := time.Now().UTC().Truncate(time.Second)
	c.stats.LastRequestAt, c.stats.ConfigError = &now, &message
}

func (c *Collector) lastSuccess(host string) *time.Time {
	if state, ok := c.states[host]; ok {
		return &state.LastSuccessAt
	}
	return nil
}

// loadState ne bloque jamais le démarrage : sans fichier lisible, l'état est vide.
func (c *Collector) loadState() {
	c.states = map[string]hostState{}
	data, err := os.ReadFile(c.StatePath)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	saved := map[string]hostState{}
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err != nil {
		logger.Errorf("Fichier d'état ignoré : %v", err)
		return
	}
	for _, h := range c.Hosts {
		if state, ok := saved[h.Name]; ok {
			c.states[h.Name] = state
		}
	}
}

// saveState écrit dans un fichier temporaire puis le renomme : un arrêt brutal ne laisse pas de JSON
// tronqué. En cas d'échec, dirty reste vrai et l'écriture est retentée à l'appel suivant.
func (c *Collector) saveState() {
	if !c.dirty {
		return
	}
	data, err := json.Marshal(c.states)
	if err == nil {
		tmp := c.StatePath + ".tmp"
		if err = os.WriteFile(tmp, data, 0o600); err == nil {
			err = os.Rename(tmp, c.StatePath)
		}
	}
	if err != nil {
		logger.Errorf("Écriture du fichier d'état : %v", err)
		return
	}
	c.dirty = false
}

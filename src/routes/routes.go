// Package routes transforme les conteneurs en configuration Traefik, sans aucune entrée-sortie.
package routes

import (
	"github.com/mgarnier-home/traefik-conf/config"
	"github.com/mgarnier-home/traefik-conf/docker"

	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

const routerPrefix = docker.LabelPrefix + "http.routers."

// HostContainers est le dernier état connu d'un hôte.
type HostContainers struct {
	Host       docker.Host
	Containers []docker.Container
}

// DynamicConfig est lue par le provider HTTP de Traefik. Les blocs vides ne doivent pas être émis :
// « middlewares: {} » fait refuser toute la configuration (panne du 28/10/2026).
type DynamicConfig struct {
	HTTP HTTPConfig `yaml:"http"`
}

type HTTPConfig struct {
	Services    map[string]Service    `yaml:"services,omitempty"`
	Routers     map[string]Router     `yaml:"routers,omitempty"`
	Middlewares map[string]Middleware `yaml:"middlewares,omitempty"`
}

type Router struct {
	EntryPoints []string   `yaml:"entryPoints,omitempty"`
	Middlewares []string   `yaml:"middlewares,omitempty"`
	Service     string     `yaml:"service"`
	Rule        string     `yaml:"rule"`
	TLS         *RouterTLS `yaml:"tls,omitempty"`
}

type RouterTLS struct {
	CertResolver string `yaml:"certResolver,omitempty"`
	Options      string `yaml:"options,omitempty"`
}

type Service struct {
	LoadBalancer LoadBalancer `yaml:"loadBalancer"`
}

type LoadBalancer struct {
	Servers []Server `yaml:"servers"`
}

type Server struct {
	URL string `yaml:"url"`
}

type Middleware struct {
	Plugin Plugin `yaml:"plugin"`
}

type Plugin struct {
	Sablier Sablier `yaml:"sablier"`
}

type Sablier struct {
	Group      string           `yaml:"group"`
	SablierURL string           `yaml:"sablierUrl"`
	Blocking   *SablierBlocking `yaml:"blocking,omitempty"`
	Dynamic    *SablierDynamic  `yaml:"dynamic,omitempty"`
}

type SablierBlocking struct {
	Timeout string `yaml:"timeout"`
}

type SablierDynamic struct {
	ShowDetails      bool   `yaml:"showDetails"`
	Theme            string `yaml:"theme"`
	RefreshFrequency string `yaml:"refreshFrequency"`
	SessionDuration  string `yaml:"sessionDuration"`
}

type Result struct {
	Config      DynamicConfig
	ByHost      map[string]int // nombre de routeurs émis par hôte
	Unprotected []string       // routeurs sans aucun middleware
	Warnings    []string
}

// builder accumule les routes de tous les conteneurs.
type builder struct {
	cfg      *config.Config
	http     HTTPConfig
	owners   map[string]string // « routeur x » → « hôte/conteneur » qui l'a défini
	byHost   map[string]int
	warnings []string
}

// Build calcule les routes de tous les hôtes.
func Build(hosts []HostContainers, cfg *config.Config) Result {
	b := &builder{
		cfg:      cfg,
		http:     HTTPConfig{Services: map[string]Service{}, Routers: map[string]Router{}, Middlewares: map[string]Middleware{}},
		owners:   map[string]string{},
		byHost:   map[string]int{},
		warnings: []string{},
	}
	for _, h := range hosts {
		before := len(b.http.Routers)
		for _, c := range h.Containers {
			b.addContainer(h.Host, c)
		}
		b.byHost[h.Host.Name] = len(b.http.Routers) - before
	}
	b.warnSameRule()

	unprotected := []string{}
	for _, name := range slices.Sorted(maps.Keys(b.http.Routers)) {
		if len(b.http.Routers[name].Middlewares) == 0 {
			unprotected = append(unprotected, name)
		}
	}
	return Result{Config: DynamicConfig{HTTP: b.http}, ByHost: b.byHost, Unprotected: unprotected, Warnings: b.warnings}
}

func (b *builder) warn(format string, args ...any) {
	b.warnings = append(b.warnings, fmt.Sprintf(format, args...))
}

func (b *builder) addContainer(host docker.Host, c docker.Container) {
	owner := host.Name + "/" + c.Name
	routers := map[string]*Router{}

	middleware := ""
	if group := c.Labels["sablier.group"]; group != "" {
		middleware = "sablier-" + group
		add(b, "middleware", b.http.Middlewares, middleware, b.sablier(group, c.Labels["sablier.group.strategy"]), owner)
	}
	if _, ok := c.Labels[docker.LabelPrefix+"port"]; ok {
		b.addDefaultRoute(host, c, owner, middleware, routers)
	}
	b.applyRouterLabels(c.Labels, owner, routers)

	for _, name := range slices.Sorted(maps.Keys(routers)) {
		if routers[name].Rule == "" || routers[name].Service == "" {
			b.warn("%s : routeur %s ignoré, rule et service sont obligatoires", owner, name)
			continue
		}
		add(b, "routeur", b.http.Routers, name, *routers[name], owner)
	}
}

// addDefaultRoute crée le service et le routeur du label traefik-conf.port.
func (b *builder) addDefaultRoute(host docker.Host, c docker.Container, owner, middleware string, routers map[string]*Router) {
	port, err := strconv.Atoi(c.Labels[docker.LabelPrefix+"port"])
	if err != nil || port < 1 || port > 65535 {
		b.warn("%s : traefik-conf.port invalide %q", owner, c.Labels[docker.LabelPrefix+"port"])
		return
	}
	service := c.Labels[docker.LabelPrefix+"name"]
	if service == "" {
		service = c.Labels[docker.ComposeLabel]
	}
	if service == "" {
		b.warn("%s : aucun nom de service, ajouter traefik-conf.name", owner)
		return
	}

	middlewares := config.SplitList(c.Labels[docker.LabelPrefix+"middlewares"])
	if len(middlewares) == 0 {
		middlewares = config.SplitList(b.cfg.DefaultMiddlewares)
	}
	if middleware != "" {
		middlewares = append(middlewares, middleware+"@http")
	}

	name := strings.ToLower(host.Name + "_" + service)
	router := &Router{
		EntryPoints: config.SplitList(b.cfg.DefaultEntrypoints),
		Middlewares: middlewares,
		Service:     name,
		Rule:        fmt.Sprintf("Host(`%s.%s`)", service, b.cfg.DomainName),
	}
	if tls := b.cfg.DefaultTLS; tls != nil {
		router.TLS = &RouterTLS{CertResolver: tls.CertResolver, Options: tls.Options}
	}
	routers[name] = router
	url := fmt.Sprintf("http://%s:%d", host.IP, port)
	add(b, "service", b.http.Services, name, Service{LoadBalancer{[]Server{{URL: url}}}}, owner)
}

// applyRouterLabels crée ou modifie les routeurs traefik-conf.http.routers.<nom>.*, et signale les
// labels inconnus.
func (b *builder) applyRouterLabels(labels map[string]string, owner string, routers map[string]*Router) {
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		if !strings.HasPrefix(key, docker.LabelPrefix) {
			continue
		}
		switch strings.TrimPrefix(key, docker.LabelPrefix) {
		case "port", "name", "middlewares":
			continue
		}
		path, isRouter := strings.CutPrefix(key, routerPrefix)
		name, field, _ := strings.Cut(path, ".")
		if !isRouter || name == "" || !knownRouterField(field) {
			b.warn("%s : label inconnu %s", owner, key)
			continue
		}
		// Sans doute une variable absente du compose : l'appliquer retirerait la protection du routeur.
		if len(config.SplitList(labels[key])) == 0 {
			b.warn("%s : label vide ignoré %s", owner, key)
			continue
		}
		if routers[name] == nil {
			routers[name] = &Router{}
		}
		setRouterField(routers[name], field, labels[key])
	}
}

func knownRouterField(field string) bool {
	return slices.Contains([]string{"rule", "service", "entrypoints", "middlewares", "tls.certResolver", "tls.options"}, field)
}

func setRouterField(r *Router, field, value string) {
	if strings.HasPrefix(field, "tls.") && r.TLS == nil {
		r.TLS = &RouterTLS{}
	}
	switch field {
	case "rule":
		r.Rule = value
	case "service":
		r.Service = value
	case "entrypoints":
		r.EntryPoints = config.SplitList(value)
	case "middlewares":
		r.Middlewares = config.SplitList(value)
	case "tls.certResolver":
		r.TLS.CertResolver = value
	case "tls.options":
		r.TLS.Options = value
	}
}

func (b *builder) sablier(group, strategy string) Middleware {
	s := Sablier{Group: group, SablierURL: b.cfg.SablierURL}
	if strategy == "dynamic" {
		s.Dynamic = &SablierDynamic{ShowDetails: true, Theme: b.cfg.SablierTheme, RefreshFrequency: "2s", SessionDuration: b.cfg.SablierSessionDuration}
	} else {
		s.Blocking = &SablierBlocking{Timeout: "1m"}
	}
	return Middleware{Plugin{s}}
}

// add garde la première définition d'un nom. Une définition identique (réplicas) est normale ; une
// définition différente est signalée.
func add[T any](b *builder, kind string, dst map[string]T, name string, value T, owner string) {
	existing, ok := dst[name]
	if !ok {
		dst[name] = value
		b.owners[kind+" "+name] = owner
		return
	}
	if !reflect.DeepEqual(existing, value) {
		b.warn("%s : %s %s déjà défini par %s", owner, kind, name, b.owners[kind+" "+name])
	}
}

func (b *builder) warnSameRule() {
	byRule := map[string][]string{}
	for _, name := range slices.Sorted(maps.Keys(b.http.Routers)) {
		rule := b.http.Routers[name].Rule
		byRule[rule] = append(byRule[rule], fmt.Sprintf("%s (%s)", name, b.owners["routeur "+name]))
	}
	for _, rule := range slices.Sorted(maps.Keys(byRule)) {
		if len(byRule[rule]) > 1 {
			b.warn("règle en double %s : %s", rule, strings.Join(byRule[rule], ", "))
		}
	}
}

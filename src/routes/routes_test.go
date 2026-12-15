package routes

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mgarnier-home/traefik-conf/config"
	"github.com/mgarnier-home/traefik-conf/docker"
)

func testConfig() *config.Config {
	return &config.Config{
		DomainName:             "mgarnier11.fr",
		DefaultEntrypoints:     "https",
		DefaultMiddlewares:     "ip-wl@file,authelia@file",
		SablierURL:             "http://100.64.98.100:12026",
		SablierTheme:           "custom",
		SablierSessionDuration: "1m",
	}
}

// onHost place un conteneur « c » portant labels sur un hôte.
func onHost(host string, labels map[string]string) []HostContainers {
	return []HostContainers{{Host: docker.Host{Name: host, IP: "1.2.3.4"}, Containers: []docker.Container{{Name: "c", Labels: labels}}}}
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBuildRoutesYAML(t *testing.T) {
	hosts := []HostContainers{{
		Host: docker.Host{Name: "athena", IP: "100.64.98.100"},
		Containers: []docker.Container{{Name: "mealie", Labels: map[string]string{
			"com.docker.compose.service": "mealie",
			"sablier.enable":             "true",
			"sablier.group":              "mealie",
			"sablier.group.strategy":     "dynamic",
			"traefik-conf.port":          "12023",
		}}},
	}}
	const want = "http:\n" +
		"    services:\n" +
		"        athena_mealie:\n" +
		"            loadBalancer:\n" +
		"                servers:\n" +
		"                    - url: http://100.64.98.100:12023\n" +
		"    routers:\n" +
		"        athena_mealie:\n" +
		"            entryPoints:\n" +
		"                - https\n" +
		"            middlewares:\n" +
		"                - ip-wl@file\n" +
		"                - authelia@file\n" +
		"                - sablier-mealie@http\n" +
		"            service: athena_mealie\n" +
		"            rule: Host(`mealie.mgarnier11.fr`)\n" +
		"    middlewares:\n" +
		"        sablier-mealie:\n" +
		"            plugin:\n" +
		"                sablier:\n" +
		"                    group: mealie\n" +
		"                    sablierUrl: http://100.64.98.100:12026\n" +
		"                    dynamic:\n" +
		"                        showDetails: true\n" +
		"                        theme: custom\n" +
		"                        refreshFrequency: 2s\n" +
		"                        sessionDuration: 1m\n"

	got := Build(hosts, testConfig())
	if out := marshal(t, got.Config); out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	if len(got.Warnings) != 0 || got.Warnings == nil || len(got.Unprotected) != 0 || got.Unprotected == nil {
		t.Errorf("avertissements %#v, sans protection %#v", got.Warnings, got.Unprotected)
	}
}

var (
	defaults = []string{"ip-wl@file", "authelia@file"}
	https    = []string{"https"}
)

var routerCases = []struct {
	name   string
	host   string
	labels map[string]string
	want   map[string]Router
}{
	{
		name:   "nom du service compose",
		host:   "apollon",
		labels: map[string]string{"traefik-conf.port": "1", "com.docker.compose.service": "a"},
		want:   map[string]Router{"apollon_a": {https, defaults, "apollon_a", "Host(`a.mgarnier11.fr`)", nil}},
	},
	{
		name:   "nom imposé",
		host:   "apollon",
		labels: map[string]string{"traefik-conf.port": "1", "com.docker.compose.service": "autoscaler", "traefik-conf.name": "autoscaler.apollon"},
		want:   map[string]Router{"apollon_autoscaler.apollon": {https, defaults, "apollon_autoscaler.apollon", "Host(`autoscaler.apollon.mgarnier11.fr`)", nil}},
	},
	{
		name:   "majuscules",
		host:   "Apollon",
		labels: map[string]string{"traefik-conf.port": "1", "traefik-conf.name": "Web"},
		want:   map[string]Router{"apollon_web": {https, defaults, "apollon_web", "Host(`Web.mgarnier11.fr`)", nil}},
	},
	{
		name:   "middlewares avec espaces",
		host:   "apollon",
		labels: map[string]string{"traefik-conf.port": "1", "traefik-conf.name": "a", "traefik-conf.middlewares": "a@file, b@file,"},
		want:   map[string]Router{"apollon_a": {https, []string{"a@file", "b@file"}, "apollon_a", "Host(`a.mgarnier11.fr`)", nil}},
	},
	{
		name:   "middlewares vides",
		host:   "apollon",
		labels: map[string]string{"traefik-conf.port": "1", "traefik-conf.name": "a", "traefik-conf.middlewares": ""},
		want:   map[string]Router{"apollon_a": {https, defaults, "apollon_a", "Host(`a.mgarnier11.fr`)", nil}},
	},
	{
		name: "surcharge du routeur par défaut",
		host: "apollon",
		labels: map[string]string{
			"traefik-conf.port":                                       "11004",
			"com.docker.compose.service":                              "ntfy",
			"traefik-conf.http.routers.apollon_ntfy.middlewares":      "ip-wl@file,geoblock@file",
			"traefik-conf.http.routers.apollon_ntfy.tls.certResolver": "tls-resolver",
		},
		want: map[string]Router{"apollon_ntfy": {https, []string{"ip-wl@file", "geoblock@file"}, "apollon_ntfy", "Host(`ntfy.mgarnier11.fr`)", &RouterTLS{CertResolver: "tls-resolver"}}},
	},
	{
		name: "routeur public",
		host: "apollon",
		labels: map[string]string{
			"traefik-conf.http.routers.pub.rule":        "Host(`les-potixx.fr`)",
			"traefik-conf.http.routers.pub.service":     "apollon_potixx",
			"traefik-conf.http.routers.pub.entrypoints": "https",
			"traefik-conf.http.routers.pub.tls.options": "ca@file",
		},
		want: map[string]Router{"pub": {https, nil, "apollon_potixx", "Host(`les-potixx.fr`)", &RouterTLS{Options: "ca@file"}}},
	},
}

func TestBuildRoutesRouters(t *testing.T) {
	for _, tt := range routerCases {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(onHost(tt.host, tt.labels), testConfig())
			if !reflect.DeepEqual(got.Config.HTTP.Routers, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got.Config.HTTP.Routers, tt.want)
			}
			if len(got.Warnings) != 0 {
				t.Errorf("avertissements inattendus : %q", got.Warnings)
			}
			if out := marshal(t, got.Config); strings.Contains(out, "{}") {
				t.Errorf("bloc vide émis, que Traefik refuse :\n%s", out)
			}
			if _, public := tt.want["pub"]; public != reflect.DeepEqual(got.Unprotected, []string{"pub"}) {
				t.Errorf("sans protection : %q", got.Unprotected)
			}
		})
	}
}

func TestBuildRoutesDefaultTLS(t *testing.T) {
	cfg := testConfig()
	cfg.DefaultTLS = &config.DefaultTLS{CertResolver: "r"}
	labels := map[string]string{"traefik-conf.port": "1", "traefik-conf.name": "a", "traefik-conf.http.routers.h_a.tls.options": "o"}

	got := Build(onHost("h", labels), cfg).Config.HTTP.Routers["h_a"].TLS
	if want := (&RouterTLS{CertResolver: "r", Options: "o"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestBuildRoutesSablierBlocking(t *testing.T) {
	labels := map[string]string{"traefik-conf.port": "1", "traefik-conf.name": "a", "sablier.group": "a"}

	got := marshal(t, Build(onHost("h", labels), testConfig()).Config.HTTP.Middlewares)
	const want = "sablier-a:\n" +
		"    plugin:\n" +
		"        sablier:\n" +
		"            group: a\n" +
		"            sablierUrl: http://100.64.98.100:12026\n" +
		"            blocking:\n" +
		"                timeout: 1m\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestBuildRoutesWarnings(t *testing.T) {
	for _, tt := range []struct {
		name   string
		labels map[string]string
		want   []string
	}{
		{"port vide", map[string]string{"traefik-conf.port": "", "traefik-conf.name": "a"}, []string{`h/c : traefik-conf.port invalide ""`}},
		{"port nul", map[string]string{"traefik-conf.port": "0", "traefik-conf.name": "a"}, []string{`h/c : traefik-conf.port invalide "0"`}},
		{"port trop grand", map[string]string{"traefik-conf.port": "65536", "traefik-conf.name": "a"}, []string{`h/c : traefik-conf.port invalide "65536"`}},
		{"port avec suffixe", map[string]string{"traefik-conf.port": "12a", "traefik-conf.name": "a"}, []string{`h/c : traefik-conf.port invalide "12a"`}},
		{"port en template", map[string]string{"traefik-conf.port": "{{env X}}", "traefik-conf.name": "a"}, []string{`h/c : traefik-conf.port invalide "{{env X}}"`}},
		{"aucun nom", map[string]string{"traefik-conf.port": "1"}, []string{"h/c : aucun nom de service, ajouter traefik-conf.name"}},
		{"labels inconnus", map[string]string{
			"traefik-conf.http.services.apollon-ext.middlewares": "ip-wl@file",
			"traefik-conf.http.routers.x.priority":               "1",
			"traefik-conf.midlewares":                            "a",
		}, []string{
			"h/c : label inconnu traefik-conf.http.routers.x.priority",
			"h/c : label inconnu traefik-conf.http.services.apollon-ext.middlewares",
			"h/c : label inconnu traefik-conf.midlewares",
		}},
		{"routeur sans règle ni service, labels vides", map[string]string{"traefik-conf.http.routers.x.rule": "", "traefik-conf.http.routers.x.entrypoints": ","}, []string{
			"h/c : label vide ignoré traefik-conf.http.routers.x.entrypoints",
			"h/c : label vide ignoré traefik-conf.http.routers.x.rule",
		}},
		{"routeur sans service", map[string]string{"traefik-conf.http.routers.x.rule": "Host(`x`)"}, []string{"h/c : routeur x ignoré, rule et service sont obligatoires"}},
		{"routeur sans règle", map[string]string{"traefik-conf.http.routers.x.service": "x"}, []string{"h/c : routeur x ignoré, rule et service sont obligatoires"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(onHost("h", tt.labels), testConfig())
			if !reflect.DeepEqual(got.Warnings, tt.want) {
				t.Errorf("got  %q\nwant %q", got.Warnings, tt.want)
			}
			if len(got.Config.HTTP.Routers) != 0 || len(got.Config.HTTP.Services) != 0 {
				t.Errorf("routes émises : %+v", got.Config.HTTP)
			}
		})
	}
}

func TestReplicas(t *testing.T) {
	labels := map[string]string{"traefik-conf.port": "1", "traefik-conf.name": "a", "sablier.group": "g"}
	hosts := []HostContainers{{Host: docker.Host{Name: "h", IP: "1.2.3.4"}, Containers: []docker.Container{{Name: "a-1", Labels: labels}, {Name: "a-2", Labels: labels}}}}

	got := Build(hosts, testConfig())
	if len(got.Config.HTTP.Routers) != 1 || len(got.Warnings) != 0 || got.ByHost["h"] != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestSameName(t *testing.T) {
	hosts := []HostContainers{{Host: docker.Host{Name: "h", IP: "1.2.3.4"}, Containers: []docker.Container{
		{Name: "a-1", Labels: map[string]string{"traefik-conf.port": "1", "traefik-conf.name": "a"}},
		{Name: "a-2", Labels: map[string]string{"traefik-conf.port": "2", "traefik-conf.name": "a"}},
	}}}

	got := Build(hosts, testConfig())
	if out := marshal(t, got.Config); !strings.Contains(out, "http://1.2.3.4:1\n") {
		t.Errorf("le premier conteneur n'est pas gardé :\n%s", out)
	}
	if want := []string{"h/a-2 : service h_a déjà défini par h/a-1"}; !reflect.DeepEqual(got.Warnings, want) {
		t.Errorf("got  %q\nwant %q", got.Warnings, want)
	}
}

func TestSameRule(t *testing.T) {
	hosts := []HostContainers{{Host: docker.Host{Name: "apollon", IP: "1.2.3.4"}, Containers: []docker.Container{
		{Name: "authelia", Labels: map[string]string{
			"traefik-conf.port":                              "11019",
			"com.docker.compose.service":                     "authelia",
			"traefik-conf.http.routers.authelia-ext.rule":    "Host(`authelia.mgarnier11.fr`)",
			"traefik-conf.http.routers.authelia-ext.service": "apollon_authelia",
		}},
	}}}

	got := Build(hosts, testConfig())
	if len(got.Config.HTTP.Routers) != 2 {
		t.Errorf("routeurs : %+v", got.Config.HTTP.Routers)
	}
	want := []string{"règle en double Host(`authelia.mgarnier11.fr`) : apollon_authelia (apollon/authelia), authelia-ext (apollon/authelia)"}
	if !reflect.DeepEqual(got.Warnings, want) {
		t.Errorf("got  %q\nwant %q", got.Warnings, want)
	}
}

func TestByHost(t *testing.T) {
	hosts := append(
		onHost("apollon", map[string]string{
			"traefik-conf.port": "1", "traefik-conf.name": "a",
			"traefik-conf.http.routers.pub.rule": "Host(`pub`)", "traefik-conf.http.routers.pub.service": "apollon_a",
		}),
		onHost("atlas", map[string]string{"traefik-conf.port": "1", "traefik-conf.name": "b"})...)

	got := Build(hosts, testConfig()).ByHost
	if want := map[string]int{"apollon": 2, "atlas": 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestEmptyRouterLabels : une variable compose manquante ne doit pas retirer la protection d'un routeur.
func TestEmptyRouterLabels(t *testing.T) {
	got := Build(onHost("h", map[string]string{
		"traefik-conf.port":                         "1",
		"traefik-conf.name":                         "a",
		"traefik-conf.http.routers.h_a.middlewares": "",
		"traefik-conf.http.routers.h_a.entrypoints": " , ",
	}), testConfig())

	want := Router{https, defaults, "h_a", "Host(`a.mgarnier11.fr`)", nil}
	if router := got.Config.HTTP.Routers["h_a"]; !reflect.DeepEqual(router, want) {
		t.Errorf("got  %+v\nwant %+v", router, want)
	}
	if len(got.Warnings) != 2 || len(got.Unprotected) != 0 {
		t.Errorf("avertissements %q, sans protection %q", got.Warnings, got.Unprotected)
	}
}

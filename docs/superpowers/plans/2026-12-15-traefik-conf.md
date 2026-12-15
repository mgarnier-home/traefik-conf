# traefik-conf 3.0.0 — plan d'implémentation

> **Pour l'agent qui exécute :** SOUS-SKILL OBLIGATOIRE : superpowers:subagent-driven-development ou
> superpowers:executing-plans, tâche par tâche. Les étapes utilisent des cases (`- [ ]`).

**But :** remplacer traefik-conf 2.5.0 (TypeScript) par un service Go qui produit les mêmes routes
Traefik, sans clé SSH, et expose son état sur `/stats`.

**Architecture :** un package `main` à la racine. L'appel de Traefik à `/dynamic-config` déclenche
la lecture de `config.yml` et des quatre `docker-socket-proxy` ; une fonction pure transforme les
conteneurs en routes ; le dernier état connu de chaque hôte est gardé en mémoire et sur disque.

**Technique :** Go 1.26.4, `net/http`, `gopkg.in/yaml.v3`, `github.com/mgarnier-home/utils` v1.4.0.

**Spec :** `docs/superpowers/specs/2026-12-15-traefik-conf-design.md`, à lire avant de commencer.

## Contraintes globales

- Module `github.com/mgarnier-home/traefik-conf`, Go 1.26.4, golangci-lint 2.15.0.
- Aucune autre dépendance directe que `utils` et `yaml.v3`. Pas de client Docker.
- Lint de homepage : fonctions de 60 lignes et 40 instructions maximum, complexité cognitive 15,
  imbrication 4. Découper plutôt que désactiver une règle.
- Code en anglais ; commentaires, messages d'erreur et documentation en français.
- Commentaires seulement pour le « pourquoi ».
- Travail sur `release/v3.0.0`. Commits Conventional Commits, terminés par la ligne
  `Co-Authored-By` donnée par la session.
- Ne rien modifier dans `home-monorepo`. Ne rien écrire dans `/mnt/docker-data` ni `/mnt/secrets`.
- Ne jamais afficher la valeur d'un secret.

## Points de vigilance

Entrées que la spec n'illustre pas et qui ont le plus de chances de survenir. Chacune a son test
dans la tâche indiquée.

1. `traefik-conf.port` vide, parce qu'une variable manque dans le compose : avertissement, pas de
   route vers un port vide (tâche 2).
2. Un proxy qui répond 403, 503 ou autre chose que du JSON : traité comme un hôte injoignable, ses
   routes restent (tâche 3).
3. `defaultMiddlewares: ","` ou composé d'espaces : refusé comme s'il était absent (tâche 1).
4. Des conteneurs éphémères sans label `traefik-conf.*` (runners de l'autoscaler) : ils ne
   provoquent pas d'écriture du fichier d'état (tâche 3).
5. Un fichier d'état qui n'a pas pu être écrit : nouvelle tentative à l'appel suivant, même si rien
   n'a changé entre-temps (tâche 3).

## Fichiers

| Fichier                                   | Tâche | Rôle                                                  |
| ----------------------------------------- | ----- | ----------------------------------------------------- |
| `go.mod`, `.tool-versions`, `.golangci.yml`, `.gitignore` | 1 | Outillage                                 |
| `config.go`, `config_test.go`             | 1     | Variables d'environnement, `DOCKER_HOSTS`, `config.yml` |
| `routes.go`, `routes_test.go`             | 2     | Conteneurs et configuration → routes, avertissements  |
| `docker.go`, `docker_test.go`             | 3     | Liste des conteneurs d'un hôte                        |
| `collector.go`, `collector_test.go`       | 3     | Lecture parallèle, dernier état connu, stats          |
| `main.go`, `main_test.go`                 | 4     | Routes HTTP et démarrage                              |
| `Dockerfile`, `.dockerignore`, `taskfile.yml`, `README.md`, `CLAUDE.md`, `.github/workflows/` | 4 | Livraison |

---

### Tâche 1 : configuration

**Fichiers :** créer `go.mod`, `.tool-versions`, `.golangci.yml`, `.gitignore`, `config.go`,
`config_test.go`.

**Interfaces produites :**

```go
type Env struct {
	ServerPort   int      `key:"SERVER_PORT" default-value:"3000"`
	DataFilePath string   `key:"DATA_FILE_PATH" required:"true"`
	DockerHosts  []string `key:"DOCKER_HOSTS" required:"true"`
}

type Host struct {
	Name string // tel qu'écrit dans DOCKER_HOSTS
	URL  string // http://ip:port, sans / final
	IP   string
}

type DefaultTLS struct {
	CertResolver string `yaml:"defaultCertResolver"`
	Options      string `yaml:"defaultOptions"`
}

type Config struct {
	DomainName             string      `yaml:"domainName"`
	DefaultEntrypoints     string      `yaml:"defaultEntrypoints"`
	DefaultMiddlewares     string      `yaml:"defaultMiddlewares"`
	DefaultTLS             *DefaultTLS `yaml:"defaultTls"`
	SablierURL             string      `yaml:"sablierUrl"`
	SablierTheme           string      `yaml:"sablierTheme"`
	SablierSessionDuration string      `yaml:"sablierSessionDuration"`
}

func parseHosts(entries []string) ([]Host, error)
func loadConfig(path string) (*Config, error)
func splitList(value string) []string // découpe sur « , », retire espaces et éléments vides
```

`Env` est rempli dans `main` par `config.GetConfig` de `utils`, qui lit ces tags.

- [ ] **Étape 1 : outillage.** `go mod init`, `go get` des deux dépendances. Copier
  `homepage/backend/.golangci.yml` ; `.tool-versions` avec `golang 1.26.4` et `golangci-lint 2.15.0` ;
  `.gitignore` avec `/bin/`, `.env` et `*.state.json`.

- [ ] **Étape 2 : tests de `parseHosts`.**

```go
func TestParseHosts(t *testing.T) {
	got, err := parseHosts([]string{"apollon=http://100.64.98.99:11008", " atlas = http://100.64.98.98:13000/ "})
	// err == nil, et got vaut :
	// {Name: "apollon", URL: "http://100.64.98.99:11008", IP: "100.64.98.99"}
	// {Name: "atlas", URL: "http://100.64.98.98:13000", IP: "100.64.98.98"}
}

func TestParseHostsInvalid(t *testing.T) {
	// Chacune de ces listes renvoie une erreur qui cite l'entrée fautive :
	// {"apollon"}, {"=http://1.2.3.4:1"}, {"a="}, {"a=1.2.3.4:1"}, {"a=https://1.2.3.4:1"},
	// {"a=http://:1"}, {"a=http://1.2.3.4:1", "A=http://1.2.3.5:1"}
}
```

  Le dernier cas est un nom en double : les routeurs sont nommés en minuscules.

- [ ] **Étape 3 : tests de `loadConfig`**, sur des fichiers écrits dans `t.TempDir()`.

```go
// Copie de config.yml de production, clés ignorées comprises.
const validConfig = `proxies:
  - sourceIP: 100.64.98.100
    destIP: 100.64.98.97
    activated: false
hosts:
  - name: Apollon
    ip: 100.64.98.99
sablierUrl: http://100.64.98.100:12026
sablierTheme: custom
sablierSessionDuration: 1m
domainName: mgarnier11.fr
defaultEntrypoints: https
defaultMiddlewares: ip-wl@file,authelia@file
`

// TestLoadConfig : DomainName == "mgarnier11.fr", SablierTheme == "custom",
//   SablierSessionDuration == "1m", DefaultTLS == nil.
// TestLoadConfigDefaults : sans clé sablier*, SablierTheme == "default" et
//   SablierSessionDuration == "5m".
// TestLoadConfigInvalid : erreur pour un fichier absent, un YAML mal formé ("a: [") et chacune des
//   clés domainName, defaultEntrypoints, defaultMiddlewares absente ; l'erreur cite la clé.
//   Erreur aussi pour defaultMiddlewares valant "," puis " , ".
```

- [ ] **Étape 4 :** `go test ./...` échoue à la compilation (`undefined: parseHosts`).
- [ ] **Étape 5 :** écrire `config.go`. Lire le fichier avec `common.ReadYamlFile`. « Obligatoire »
  veut dire `splitList(valeur)` non vide pour les deux listes.
- [ ] **Étape 6 :** `go test ./... && golangci-lint run ./...` passe.
- [ ] **Étape 7 :** commit `feat: lecture de la configuration`.

---

### Tâche 2 : calcul des routes

**Fichiers :** créer `routes.go`, `routes_test.go`.

**Interfaces consommées :** `Host`, `Config`, `splitList` (tâche 1).

**Interfaces produites :**

```go
type Container struct {
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels"` // clés et valeurs sans espaces autour
}

type HostContainers struct {
	Host       Host
	Containers []Container // triés par nom
}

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

type Routes struct {
	Config      DynamicConfig
	ByHost      map[string]int // Host.Name → nombre de routeurs émis
	Unprotected []string       // triés, jamais nil
	Warnings    []string       // jamais nil
}

func buildRoutes(hosts []HostContainers, cfg *Config) Routes
```

`Service` et `Middleware` sont des structs dont le YAML est exactement celui du test
`TestBuildRoutesYAML`.

**Règles d'implémentation :**

- Pour chaque conteneur, calculer d'abord ses routeurs, services et middlewares, puis les fusionner
  dans le résultat global : même nom et définition identique (`reflect.DeepEqual`), rien à signaler ;
  définition différente, avertissement et le premier est gardé.
- Le routeur par défaut est créé en premier, puis les labels `http.routers.<nom>.*` créent ou
  modifient les routeurs du conteneur. Une liste remplace la précédente, elle ne s'y ajoute pas.
- Parcourir les labels dans l'ordre trié de leurs clés, pour des avertissements stables.

**Texte des avertissements** (`<h>/<c>` : hôte et conteneur) :

| Cas                            | Texte                                                                         |
| ------------------------------ | ----------------------------------------------------------------------------- |
| Label inconnu                  | `<h>/<c> : label inconnu <clé>`                                               |
| Port invalide                  | `<h>/<c> : traefik-conf.port invalide "<valeur>"`                             |
| Aucun nom                      | `<h>/<c> : aucun nom de service, ajouter traefik-conf.name`                    |
| Routeur incomplet              | `<h>/<c> : routeur <nom> ignoré, rule et service sont obligatoires`           |
| Même nom, définition différente | `<h>/<c> : <routeur\|service\|middleware> <nom> déjà défini par <h>/<c>`     |
| Même règle                     | `règle en double <règle> : <routeur> (<h>/<c>), <routeur> (<h>/<c>)`          |

- [ ] **Étape 1 : test de bout en bout du YAML.** Un conteneur `mealie` sur
  `Host{Name: "athena", IP: "100.64.98.100"}`, avec la configuration `validConfig` :

```go
labels := map[string]string{
	"com.docker.compose.service": "mealie",
	"sablier.enable":             "true",
	"sablier.group":              "mealie",
	"sablier.group.strategy":     "dynamic",
	"traefik-conf.port":          "12023",
}
// TestBuildRoutesYAML : yaml.Marshal(routes.Config) vaut exactement :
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
```

- [ ] **Étape 2 : test en table `TestBuildRoutes`**, un cas par ligne. Le préfixe
  `traefik-conf.` est omis dans la colonne des labels ; « compose » désigne
  `com.docker.compose.service` et l'hôte est `apollon` sauf mention contraire.

| Cas                             | Labels                                                                                                  | Attendu                                                                                             |
| ------------------------------- | ------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| Sans Sablier                    | `port: 1`, compose `a`                                                                                  | `Middlewares` nil ; le YAML ne contient pas `middlewares: {}`                                       |
| Sablier sans stratégie          | `sablier.group: a`, `port: 1`                                                                           | `blocking: {timeout: 1m}`, pas de `dynamic`                                                         |
| Nom imposé                      | `name: autoscaler.apollon`, compose `autoscaler`, `port: 1`                                             | routeur `apollon_autoscaler.apollon`, règle ``Host(`autoscaler.apollon.mgarnier11.fr`)``            |
| Majuscules                      | hôte `Apollon`, `name: Web`, `port: 1`                                                                  | routeur `apollon_web`, règle ``Host(`Web.mgarnier11.fr`)``                                          |
| Middlewares avec espaces        | `middlewares: "a@file, b@file,"`                                                                        | `["a@file", "b@file"]`                                                                              |
| Middlewares vides               | `middlewares: ""`                                                                                       | middlewares par défaut                                                                              |
| TLS par défaut                  | `cfg.DefaultTLS = {CertResolver: "r"}`                                                                  | `TLS == {CertResolver: "r"}`                                                                        |
| Surcharge (`apollon_ntfy`)      | compose `ntfy`, `port: 11004`, `http.routers.apollon_ntfy.middlewares: ip-wl@file,geoblock@file`, `.tls.certResolver: tls-resolver` | un seul routeur ; middlewares remplacés, règle par défaut gardée, TLS posé |
| Routeur public                  | `http.routers.pub.rule`, `.service`, `.entrypoints: https`                                              | `Unprotected == ["pub"]`, aucun avertissement                                                       |
| Port vide                       | `port: ""`                                                                                              | aucun routeur ; avertissement « port invalide »                                                     |
| Ports hors bornes               | `0`, `65536`, `12a`, `{{env "X"}}`                                                                      | idem                                                                                                |
| Aucun nom                       | `port: 1` seul                                                                                          | aucun routeur ; avertissement « aucun nom »                                                         |
| Label inconnu                   | `http.services.apollon-ext.middlewares`, `http.routers.x.priority`, `midlewares`                        | trois avertissements « label inconnu »                                                              |
| Routeur incomplet               | `http.routers.x.rule` seul                                                                              | routeur absent ; avertissement                                                                      |

- [ ] **Étape 3 : tests des conflits.**

```go
// TestReplicas : deux conteneurs a-1 et a-2 aux labels identiques → 1 routeur, 0 avertissement.
// TestSameName : a-1 (port 1) et a-2 (port 2), même nom → URL en :1,
//   1 avertissement "h/a-2 : service h_a déjà défini par h/a-1".
// TestSameRule : le cas Authelia de la spec → les deux routeurs sont gardés, 1 avertissement
//   "règle en double Host(`authelia.mgarnier11.fr`) : apollon_authelia (apollon/authelia), authelia-ext (apollon/authelia)".
// TestByHost : 2 routeurs sur apollon, 1 sur atlas → {"apollon": 2, "atlas": 1}.
```

- [ ] **Étape 4 :** `go test ./...` échoue à la compilation (`undefined: buildRoutes`).
- [ ] **Étape 5 :** écrire `routes.go`.
- [ ] **Étape 6 :** `go test -count=20 ./... && golangci-lint run ./...` passe. Les 20 répétitions
  détectent un résultat qui dépendrait de l'ordre d'une map.
- [ ] **Étape 7 :** commit `feat: calcul des routes à partir des labels`.

---

### Tâche 3 : lecture des hôtes et dernier état connu

**Fichiers :** créer `docker.go`, `docker_test.go`, `collector.go`, `collector_test.go`.

**Interfaces consommées :** tâches 1 et 2.

**Interfaces produites :**

```go
func listContainers(ctx context.Context, baseURL string) ([]Container, error)

var errNoRoutes = errors.New("aucune route connue")

type Collector struct {
	Hosts      []Host
	ConfigPath string
	StatePath  string
	Timeout    time.Duration // par hôte
	// champs privés : mutex, état par hôte, état à réécrire, stats
}

func NewCollector(hosts []Host, configPath string) *Collector // Timeout 3 s, charge l'état
func (c *Collector) Collect() (*DynamicConfig, error)
func (c *Collector) Stats() Stats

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
```

**Règles d'implémentation :**

- `listContainers` ne garde que les labels `traefik-conf.*`, `sablier.*` et
  `com.docker.compose.service`, et écarte les conteneurs sans aucun label `traefik-conf.*` ni
  `sablier.*`. Le nom perd son `/` initial ; le résultat est trié par nom, jamais nil.
- Erreurs courtes et sans URL : `timeout` pour un délai dépassé, le statut HTTP (`403 Forbidden`),
  `réponse invalide : …`, sinon l'erreur contenue dans `*url.Error`.
- `Collect` n'utilise pas le contexte de la requête : un client qui raccroche ne doit pas faire
  passer les hôtes pour injoignables.
- Les hôtes sont lus hors du mutex ; celui-ci protège l'application du résultat et `Stats`.
- Fichier d'état : `{"<hôte>": {"lastSuccessAt": "…", "containers": [...]}}`, en 0600, écrit dans
  `<chemin>.tmp` puis renommé. Un indicateur « à réécrire » est levé quand les conteneurs d'un hôte
  changent et n'est baissé qu'après une écriture réussie.
- Journaliser aux transitions seulement : nouvel avertissement, hôte perdu ou retrouvé, erreur de
  configuration apparue ou disparue.
- Dates en UTC, tronquées à la seconde.

- [ ] **Étape 1 : tests de `listContainers`** avec `httptest`.

```go
// TestListContainers : le serveur vérifie le chemin /containers/json?all=1 et renvoie "/b" (exited,
//   avec traefik-conf.port " 2 " et un label "secret"), "/a" (sablier.group) et "/runner"
//   (com.docker.compose.service seul). Attendu : [a, b], "secret" absent, port "2".
// TestListContainersErrors : 403 → "403 Forbidden" ; corps "<html>" → erreur qui commence par
//   "réponse invalide" ; contexte de 20 ms et serveur à 200 ms → "timeout" ; serveur fermé →
//   erreur qui ne contient pas "http://".
```

- [ ] **Étape 2 : tests du `Collector`**, avec deux faux hôtes `a` et `b` dont la réponse peut
  changer pendant le test, et `Timeout` à 100 ms.

```go
// TestCollectKeepsRoutesOfLostHost : a et b répondent ; b passe en 503, puis devient trop lent :
//   les routes de a et b restent. Stats : b {Reachable: false, Error: "timeout", Routers: 1},
//   LastSuccessAt inchangé.
// TestCollectAfterRestart : nouveau Collector avec le même chemin, b éteint → routes de b présentes.
// TestCollectParallel : Timeout à 2 s, deux hôtes à 300 ms → Collect en moins de 500 ms.
// TestCollectForgetsRemovedContainer : b répond sans le conteneur → sa route disparaît.
// TestCollectForgetsRemovedHost : redémarrage sans b dans Hosts → pas de route de b.
// TestCollectInvalidConfig : config.yml cassé → erreur différente de errNoRoutes, ConfigError
//   renseigné, Routers inchangé ; fichier réparé → succès, ConfigError nil.
// TestCollectNoRoutes : tous les hôtes en 503, pas d'état → errNoRoutes.
// TestStateUnreadable : fichier d'état "{" → démarrage normal, puis routes lues sur les hôtes.
// TestStateWrittenOnlyOnChange : effacer le fichier après un Collect, recommencer avec un runner
//   sans label en plus → fichier toujours absent ; changer un port → fichier réécrit.
// TestStateWriteRetried : dossier d'état absent au premier Collect, créé ensuite, rien d'autre ne
//   change → Collect réussit les deux fois et le fichier existe après le second.
// TestStatsBeforeFirstCollect : LastRequestAt nil, hôtes listés avec Reachable false, et le JSON
//   contient "unprotectedRouters":[] et "warnings":[].
```

  `TestStateWriteRetried` place `StatePath` dans un sous-dossier à part ; ailleurs, il est déduit de
  `ConfigPath` (`config.yml` → `config.state.json`).

- [ ] **Étape 3 :** `go test ./...` échoue à la compilation.
- [ ] **Étape 4 :** écrire `docker.go` puis `collector.go`.
- [ ] **Étape 5 :** `go test -race -count=5 ./... && golangci-lint run ./...` passe.
- [ ] **Étape 6 :** commit `feat: lecture des hôtes et dernier état connu`.

---

### Tâche 4 : service HTTP et livraison

**Fichiers :** créer `main.go`, `main_test.go`, `Dockerfile`, `.dockerignore`, `taskfile.yml`,
`README.md`, `CLAUDE.md`, `.github/workflows/test.yml`, `.github/workflows/publish.yml`.

**Interfaces consommées :** `Env`, `parseHosts`, `NewCollector`, `Collect`, `Stats`, `errNoRoutes`.

**Interface produite :** `func newHandler(c *Collector) http.Handler`

- [ ] **Étape 1 : tests de `newHandler`.**

```go
// GET /                → 200, corps "OK"
// GET /dynamic-config  → 200, YAML qui contient "athena_mealie"
// GET /dynamic-config  → 500 si config.yml est invalide, 503 sans aucune route
// GET /stats           → 200, Content-Type application/json, "routers":1 après un appel
// GET /version         → 200
// GET /proxy-enable/0 et GET /dynamic-config/x → 404
```

- [ ] **Étape 2 :** `go test ./...` échoue (`undefined: newHandler`).
- [ ] **Étape 3 :** écrire `main.go` avec un `http.ServeMux` (`GET /{$}` pour la racine),
  `WriteYamlResponse` et `version.Handler` de `utils`. `main` appelle `config.GetConfig`, puis
  `logger.InitAppLogger("TRAEFIK-CONF")`, puis `parseHosts` ; toute erreur est journalisée et le
  programme sort avec le code 1. Serveur avec `ReadHeaderTimeout` de 5 s.
- [ ] **Étape 4 :** `go test -race ./... && golangci-lint run ./...` passe.
- [ ] **Étape 5 : `Dockerfile`.** Étape `golang:1.26.4-alpine` avec `CGO_ENABLED=0`, arguments
  `VERSION`, `COMMIT` et `DATE` injectés dans `utils/buildinfo` comme dans homepage ; image finale
  `alpine:3`, `EXPOSE 3000`, `ENTRYPOINT ["/traefik-conf"]`. `.dockerignore` : `.git`, `bin`,
  `docs`, `.env`.
- [ ] **Étape 6 : `taskfile.yml`**, sur le modèle de homepage : `build` (`bin/traefik-conf`), `test`
  (tests et lint), `docker:build`, `env` et `run`. `env` écrit un `.env` en 0600 avec
  `SERVER_PORT=13000`, `DOCKER_HOSTS` construit depuis `/mnt/secrets/env.env` et `ports.env`, et
  `DATA_FILE_PATH=<repo>/bin/data/config.yml`, où il copie le `config.yml` de production s'il n'y
  est pas. `run` lance `bin/traefik-conf` avec ce `.env`.
- [ ] **Étape 7 : CI.** `test.yml` : job `back` de homepage, à la racine. `publish.yml` : celui de
  homepage, avec l'image `mgarnier11/traefik-conf`.
- [ ] **Étape 8 : documentation.** `README.md` : rôle, labels, variables, `/stats`, et pourquoi un
  bloc vide ne doit jamais être émis (panne du 28/10/2026). `CLAUDE.md`, au format de celui
  d'autoscaler : commandes, fichiers, publication, définition de « terminé » (`task test`).
- [ ] **Étape 9 :** `task docker:build`, puis dans l'image : `wget` est présent et
  `/traefik-conf` sans variable sort avec le code 1 en nommant `DOCKER_HOSTS`.
- [ ] **Étape 10 :** commit `feat: service HTTP, image et CI`.

---

### Tâche 5 : comparaison avec la production et PR

**Fichiers :** aucun dans le repo, sauf correction. Fichiers temporaires dans le scratchpad.

- [ ] **Étape 1 :** `task env && task run`, puis relever au même moment l'ancienne sortie
  (`ssh apollon docker exec traefik-conf wget -qO- http://localhost:3000/dynamic-config`) dans
  `old.yml` et la nouvelle dans `new.yml`.
- [ ] **Étape 2 :** servir les deux fichiers en local et démarrer deux `traefik:v3.8` sur
  dev-vm-home, un par fichier, avec un entrypoint `https`, `--api.insecure=true` et le provider HTTP.
  Comparer avec `diff` les réponses de `/api/http/routers`, `services` et `middlewares`
  (`?per_page=200`), limitées au provider `http` et triées par nom avec `jq`.
  Attendu : seule `apollon-ext@http` disparaît des services, et aucun des deux Traefik ne journalise
  `cannot decode configuration data`.
- [ ] **Étape 3 :** relancer le service avec `DOCKER_HOSTS` sans athena et un dossier de données
  neuf : pas de bloc `middlewares`, et Traefik accepte la configuration.
- [ ] **Étape 4 :** relancer avec une adresse injoignable pour athena, en gardant le fichier d'état
  de l'étape 1 : les 9 routes d'athena sont toujours là, et `/stats` la donne injoignable.
- [ ] **Étape 5 :** lire `/stats` : 39 routeurs et les deux avertissements d'Authelia. Arrêter le
  service et retirer les conteneurs lancés ici.
- [ ] **Étape 6 — demander l'accord du propriétaire** pour créer le repo public
  `mgarnier-home/traefik-conf` et y pousser une branche `main` qui pointe sur le commit de la spec
  (`e00f4b0`), base nécessaire à la PR.
- [ ] **Étape 7 :** pousser `release/v3.0.0`, ouvrir la PR `v3.0.0 : réécriture en Go` vers `main`,
  suivre les checks, corriger jusqu'au vert. Ne pas fusionner. Donner la commande de publication :
  `tag-release 3.0.0`.

---

### Tâche 6 : intégration homepage

Dans `/mnt/dev/homepage`, sur une branche `release/vX.Y.Z` dont le numéro est à demander au
propriétaire (proposition : v1.11.0, la dernière version étant v1.10.0). Peut se faire dès la fin de
la tâche 4.

**Fichiers :** créer `backend/stats/traefikconf.go` et `backend/stats/traefikconf_test.go` ; modifier
`integrations` dans `backend/stats/stats.go` (`"traefik-conf": traefikConf`).

**Interface produite :** `func traefikConf(ctx context.Context, t Target) ([]Stat, error)`

Chips, dans cet ordre :

| Texte                                    | Niveau    | Condition                           | Titre                                                                  |
| ---------------------------------------- | --------- | ----------------------------------- | ---------------------------------------------------------------------- |
| `39 routes` / `1 route`                  | `Neutral` | `lastRequestAt` non null            | `sans middleware : a, b`, absent si la liste est vide                  |
| `plus lu par Traefik`                    | `Bad`     | `lastRequestAt` null ou > 1 min     | `dernier appel il y a <formatAge>` ou `aucun appel depuis le démarrage` |
| `config illisible`                       | `Bad`     | `configError` non null              | le message                                                             |
| `athena injoignable`                     | `Bad`     | par hôte avec `reachable: false`    | `<erreur> · dernier succès il y a <formatAge>` ou `<erreur> · jamais lu` |
| `1 avertissement` / `2 avertissements`   | `Warn`    | liste non vide                      | les avertissements, séparés par ` · `                                  |

`lastRequestAt` null : seule la chip `plus lu par Traefik` est renvoyée.

- [ ] **Étape 1 :** tests sur le modèle de `autoscaler_test.go`, avec `now` remplacé : tout va bien
  (une seule chip), tout va mal (les cinq chips, dans l'ordre, textes et titres exacts), jamais
  appelé, hôte jamais lu, dernier appel à exactement 1 min (pas d'alerte).
- [ ] **Étape 2 :** vérifier l'échec, écrire l'intégration, vérifier que `go test ./...` et
  `golangci-lint run ./...` passent dans `backend/`.
- [ ] **Étape 3 :** commit `feat: stats de traefik-conf`, push, PR, checks verts.

---

### Tâche 7 : orchestrator

Après la publication de traefik-conf 3.0.0 et de homepage. Modification directe des fichiers, sans
commit ni push : le propriétaire s'occupe du reste, et pousser déploie.

- [ ] **Étape 1 : `network/apollon.network.yml`, service `traefik-conf`.** Image
  `docker.io/mgarnier11/traefik-conf:3.0.0@sha256:<digest publié>` ; remplacer `SSH_USER` et
  `SSH_PRIVATE_KEY` par `DOCKER_HOSTS`, avec la valeur de `HOMEPAGE_DOCKER_HOSTS` de
  `monitoring/apollon.monitoring.yml` ; ajouter `homepage.stats: traefik-conf`.
- [ ] **Étape 2 : `mealie/athena.mealie.yml`.** Retirer le commentaire `shortcut:`. Garder ou non les
  labels `sablier.*` : demander au propriétaire.
- [ ] **Étape 3 : service `authelia`.** Appliquer la décision du propriétaire sur l'accès à la page
  de connexion ; sans décision, ne rien changer.
- [ ] **Étape 4 :** `orchestrator-cli lint` passe.
- [ ] **Étape 5, après le déploiement par le propriétaire :** comparer les routeurs `@http` de
  Traefik à ceux d'avant (39, tous `enabled`) et vérifier la carte Traefik Conf de homepage.

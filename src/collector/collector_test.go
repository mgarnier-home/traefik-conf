package collector

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mgarnier-home/traefik-conf/docker"
)

// fakeHost est un docker-socket-proxy dont la réponse peut changer pendant un test.
type fakeHost struct {
	docker.Host
	mu     sync.Mutex
	status int
	body   string
	delay  time.Duration
}

func newFakeHost(t *testing.T, name, body string) *fakeHost {
	t.Helper()
	h := &fakeHost{status: http.StatusOK, body: body}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		status, body, delay := h.status, h.body, h.delay
		h.mu.Unlock()
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	h.Host = docker.Host{Name: name, URL: srv.URL, IP: "1.2.3.4"}
	return h
}

func (h *fakeHost) set(status int, body string, delay time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.status, h.body, h.delay = status, body, delay
}

func container(name string, port int) string {
	return fmt.Sprintf(`{"Names":["/%s"],"Labels":{"traefik-conf.port":"%d","com.docker.compose.service":"%s"}}`, name, port, name)
}

// newTestCollector tolère un hôte lent de 500 ms, pour que la CI ne provoque pas de faux timeout.
func newTestCollector(configPath string, hosts ...*fakeHost) *Collector {
	var list []docker.Host
	for _, h := range hosts {
		list = append(list, h.Host)
	}
	c := New(list, configPath)
	c.Timeout = 500 * time.Millisecond
	return c
}

// mustCollect collecte et vérifie les routeurs obtenus.
func mustCollect(t *testing.T, c *Collector, routers ...string) {
	t.Helper()
	cfg, err := c.Collect()
	if err != nil {
		t.Fatalf("Collect : %v", err)
	}
	if len(cfg.HTTP.Routers) != len(routers) {
		t.Fatalf("routeurs %v, attendu %q", cfg.HTTP.Routers, routers)
	}
	for _, name := range routers {
		if _, ok := cfg.HTTP.Routers[name]; !ok {
			t.Fatalf("routeur %s absent de %v", name, cfg.HTTP.Routers)
		}
	}
}

func TestCollectKeepsRoutesOfLostHost(t *testing.T) {
	a, b := newFakeHost(t, "a", "["+container("x", 1)+"]"), newFakeHost(t, "b", "["+container("y", 2)+"]")
	c := newTestCollector(writeConfig(t), a, b)
	mustCollect(t, c, "a_x", "b_y")
	first := c.Stats().Hosts[1]
	if !first.Reachable || first.Error != nil || first.LastSuccessAt == nil {
		t.Errorf("stats de b en marche : %+v", first)
	}

	b.set(http.StatusServiceUnavailable, "", 0)
	mustCollect(t, c, "a_x", "b_y")
	if got := c.Stats().Hosts[1]; got.Error == nil || *got.Error != "503 Service Unavailable" {
		t.Errorf("stats de b en 503 : %+v", got)
	}

	b.set(http.StatusOK, "[]", 5*time.Second)
	mustCollect(t, c, "a_x", "b_y")
	stats := c.Stats()
	got := stats.Hosts[1]
	if got.Reachable || got.Error == nil || *got.Error != "timeout" || got.Routers != 1 || !got.LastSuccessAt.Equal(*first.LastSuccessAt) {
		t.Errorf("stats de b trop lent : %+v", got)
	}
	if !stats.Hosts[0].Reachable || stats.Routers != 2 || stats.LastRequestAt == nil {
		t.Errorf("stats : %+v", stats)
	}
}

func TestCollectAfterRestart(t *testing.T) {
	a, b := newFakeHost(t, "a", "["+container("x", 1)+"]"), newFakeHost(t, "b", "["+container("y", 2)+"]")
	path := writeConfig(t)
	mustCollect(t, newTestCollector(path, a, b), "a_x", "b_y")

	b.set(http.StatusServiceUnavailable, "", 0)
	restarted := newTestCollector(path, a, b)
	if got := restarted.Stats().Hosts[1]; got.Reachable || got.LastSuccessAt == nil {
		t.Errorf("stats de b avant le premier appel : %+v", got)
	}
	mustCollect(t, restarted, "a_x", "b_y")

	mustCollect(t, newTestCollector(path, a), "a_x")
}

func TestCollectParallel(t *testing.T) {
	a, b := newFakeHost(t, "a", "["+container("x", 1)+"]"), newFakeHost(t, "b", "["+container("y", 2)+"]")
	a.set(http.StatusOK, a.body, 300*time.Millisecond)
	b.set(http.StatusOK, b.body, 300*time.Millisecond)
	c := newTestCollector(writeConfig(t), a, b)
	c.Timeout = 2 * time.Second

	start := time.Now()
	mustCollect(t, c, "a_x", "b_y")
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("collecte en %v, les hôtes sont lus l'un après l'autre", d)
	}
}

func TestCollectForgetsRemovedContainer(t *testing.T) {
	a := newFakeHost(t, "a", "["+container("x", 1)+","+container("y", 2)+"]")
	c := newTestCollector(writeConfig(t), a)
	mustCollect(t, c, "a_x", "a_y")
	a.set(http.StatusOK, "["+container("x", 1)+"]", 0)
	mustCollect(t, c, "a_x")
}

func TestCollectInvalidConfig(t *testing.T) {
	a := newFakeHost(t, "a", "["+container("x", 1)+"]")
	path := writeConfig(t)
	c := newTestCollector(path, a)
	mustCollect(t, c, "a_x")

	write := func(content string) {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a: [")
	if _, err := c.Collect(); err == nil || errors.Is(err, ErrNoRoutes) {
		t.Errorf("erreur %v", err)
	}
	if got := c.Stats(); got.ConfigError == nil || got.Routers != 1 {
		t.Errorf("stats %+v", got)
	}

	write(validConfig)
	mustCollect(t, c, "a_x")
	if got := c.Stats().ConfigError; got != nil {
		t.Errorf("ConfigError %q après réparation", *got)
	}
}

func TestCollectNoRoutes(t *testing.T) {
	a := newFakeHost(t, "a", "")
	a.set(http.StatusServiceUnavailable, "", 0)
	c := newTestCollector(writeConfig(t), a)
	if _, err := c.Collect(); !errors.Is(err, ErrNoRoutes) {
		t.Errorf("erreur %v, attendu ErrNoRoutes", err)
	}
	if got := c.Stats().Hosts[0]; got.Reachable || got.LastSuccessAt != nil || got.Error == nil {
		t.Errorf("stats %+v", got)
	}
}

func TestStateUnreadable(t *testing.T) {
	a := newFakeHost(t, "a", "["+container("x", 1)+"]")
	path := writeConfig(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "config.state.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustCollect(t, newTestCollector(path, a), "a_x")
}

func TestStateWrittenOnlyOnChange(t *testing.T) {
	a := newFakeHost(t, "a", "["+container("x", 1)+"]")
	c := newTestCollector(writeConfig(t), a)
	mustCollect(t, c, "a_x")
	if !strings.HasSuffix(c.StatePath, "/config.state.json") {
		t.Errorf("StatePath %s", c.StatePath)
	}
	if err := os.Remove(c.StatePath); err != nil {
		t.Fatal(err)
	}

	// Un runner de l'autoscaler apparaît : il n'a aucun label qui nous concerne.
	a.set(http.StatusOK, "["+container("x", 1)+`,{"Names":["/runner"],"Labels":{"com.docker.compose.service":"r"}}]`, 0)
	mustCollect(t, c, "a_x")
	if _, err := os.Stat(c.StatePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("état réécrit sans changement (%v)", err)
	}

	a.set(http.StatusOK, "["+container("x", 2)+"]", 0)
	mustCollect(t, c, "a_x")
	if _, err := os.Stat(c.StatePath); err != nil {
		t.Errorf("état non réécrit après un changement : %v", err)
	}
}

func TestStateWriteRetried(t *testing.T) {
	a := newFakeHost(t, "a", "["+container("x", 1)+"]")
	c := newTestCollector(writeConfig(t), a)
	dir := filepath.Join(t.TempDir(), "absent")
	c.StatePath = filepath.Join(dir, "state.json")
	mustCollect(t, c, "a_x")

	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	mustCollect(t, c, "a_x")
	if _, err := os.Stat(c.StatePath); err != nil {
		t.Errorf("écriture non retentée : %v", err)
	}
}

func TestStatsBeforeFirstCollect(t *testing.T) {
	c := newTestCollector(writeConfig(t), newFakeHost(t, "a", "[]"))
	b, err := json.Marshal(c.Stats())
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"lastRequestAt":null,"configError":null,"routers":0,` +
		`"hosts":[{"name":"a","reachable":false,"routers":0,"lastSuccessAt":null,"error":null}],` +
		`"unprotectedRouters":[],"warnings":[]}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

// TestStatsNotBlockedByDisk : le dossier d'état est sur NFS, qui peut se figer pendant une écriture.
func TestStatsNotBlockedByDisk(t *testing.T) {
	c := newTestCollector(writeConfig(t), newFakeHost(t, "a", "["+container("x", 1)+"]"))
	fifo := c.StatePath + ".tmp" // écrire dans un tube sans lecteur bloque
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	collected := make(chan struct{})
	go func() {
		defer close(collected)
		_, _ = c.Collect()
	}()

	got := make(chan Stats)
	go func() {
		for c.Stats().Routers == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		got <- c.Stats()
	}()
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Error("/stats bloqué par l'écriture de l'état")
	}

	if _, err := os.ReadFile(fifo); err != nil { // débloque l'écriture
		t.Fatal(err)
	}
	<-collected
}

// validConfig est une copie du config.yml de production.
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

func writeConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(validConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

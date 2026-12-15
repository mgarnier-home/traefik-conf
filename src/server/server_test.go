package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgarnier-home/traefik-conf/collector"
	"github.com/mgarnier-home/traefik-conf/docker"
)

const config = "domainName: mgarnier11.fr\ndefaultEntrypoints: https\ndefaultMiddlewares: ip-wl@file\n"

// newCollector lit un faux docker-socket-proxy « athena » qui renvoie containers.
func newCollector(t *testing.T, containers string) (*collector.Collector, string) {
	t.Helper()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(containers))
	}))
	t.Cleanup(proxy.Close)
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return collector.New([]docker.Host{{Name: "athena", URL: proxy.URL, IP: "1.2.3.4"}}, path), path
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHandler(t *testing.T) {
	c, _ := newCollector(t, `[{"Names":["/mealie"],"Labels":{"traefik-conf.port":"1","com.docker.compose.service":"mealie"}}]`)
	h := NewHandler(c)

	for _, tt := range []struct {
		path string
		code int
		body string
	}{
		{"/", http.StatusOK, "OK"},
		{"/dynamic-config", http.StatusOK, "athena_mealie:"},
		{"/stats", http.StatusOK, `"routers":1`},
		{"/version", http.StatusOK, `"version"`},
		{"/proxy-enable/0", http.StatusNotFound, ""},
		{"/dynamic-config/x", http.StatusNotFound, ""},
	} {
		rec := get(t, h, tt.path)
		if rec.Code != tt.code || !strings.Contains(rec.Body.String(), tt.body) {
			t.Errorf("%s : %d %q, attendu %d avec %q", tt.path, rec.Code, rec.Body, tt.code, tt.body)
		}
	}
	if got := get(t, h, "/stats").Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type de /stats : %q", got)
	}
}

func TestHandlerDynamicConfigErrors(t *testing.T) {
	c, path := newCollector(t, "[]")
	h := NewHandler(c)
	if rec := get(t, h, "/dynamic-config"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("sans route : %d, attendu 503", rec.Code)
	}
	if err := os.WriteFile(path, []byte("a: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := get(t, h, "/dynamic-config"); rec.Code != http.StatusInternalServerError {
		t.Errorf("configuration illisible : %d, attendu 500", rec.Code)
	}
}

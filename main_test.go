package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHandler(t *testing.T) {
	h := newHandler(newTestCollector(writeConfig(t, validConfig), newFakeHost(t, "athena", "["+container("mealie", 1)+"]")))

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
	path := writeConfig(t, validConfig)
	h := newHandler(newTestCollector(path, newFakeHost(t, "a", "[]")))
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

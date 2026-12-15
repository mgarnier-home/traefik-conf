package docker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestListContainers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/containers/json?all=1" {
			t.Errorf("URL %s", r.URL)
		}
		_, _ = w.Write([]byte(`[
			{"Names":["/b"],"State":"exited","Labels":{" traefik-conf.port ":" 2 ","com.docker.compose.service":"b","secret":"x"}},
			{"Names":["/runner"],"State":"running","Labels":{"com.docker.compose.service":"runner"}},
			{"Names":["/nu"],"State":"running","Labels":null},
			{"Names":["/a"],"State":"running","Labels":{"sablier.group":"g"}}
		]`))
	}))
	defer srv.Close()

	got, err := ListContainers(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	want := []Container{
		{Name: "a", Labels: map[string]string{"sablier.group": "g"}},
		{Name: "b", Labels: map[string]string{"traefik-conf.port": "2", "com.docker.compose.service": "b"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestListContainersErrors(t *testing.T) {
	reply := func(status int, body string, delay time.Duration) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	for _, tt := range []struct {
		name    string
		handler http.HandlerFunc
		prefix  string
	}{
		{"refus", reply(http.StatusForbidden, "", 0), "403 Forbidden"},
		{"pas du JSON", reply(http.StatusOK, "<html>", 0), "réponse invalide"},
		{"null", reply(http.StatusOK, "null", 0), "réponse invalide"},
		{"trop lent", reply(http.StatusOK, "[]", time.Second), "timeout"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			if _, err := ListContainers(ctx, srv.URL); err == nil || !strings.HasPrefix(err.Error(), tt.prefix) {
				t.Errorf("erreur %v, attendu %q", err, tt.prefix)
			}
		})
	}

	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if _, err := ListContainers(context.Background(), srv.URL); err == nil || strings.Contains(err.Error(), "http://") {
		t.Errorf("serveur fermé : erreur %v, attendu une erreur sans URL", err)
	}
}

func TestParseHosts(t *testing.T) {
	got, err := ParseHosts([]string{"apollon=http://100.64.98.99:11008", " atlas = http://100.64.98.98:13000/ "})
	if err != nil {
		t.Fatal(err)
	}
	want := []Host{
		{Name: "apollon", URL: "http://100.64.98.99:11008", IP: "100.64.98.99"},
		{Name: "atlas", URL: "http://100.64.98.98:13000", IP: "100.64.98.98"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseHostsInvalid(t *testing.T) {
	for _, entries := range [][]string{
		{"apollon"},
		{"=http://1.2.3.4:1"},
		{"a="},
		{"a=1.2.3.4:1"},
		{"a=https://1.2.3.4:1"},
		{"a=http://:1"},
		{"a=http://1.2.3.4:1", "A=http://1.2.3.5:1"},
	} {
		_, err := ParseHosts(entries)
		if last := entries[len(entries)-1]; err == nil || !strings.Contains(err.Error(), last) {
			t.Errorf("%q : erreur %v, attendu une erreur qui cite %q", entries, err, last)
		}
	}
}

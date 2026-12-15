// Package server sert la configuration de Traefik et les stats en HTTP.
package server

import (
	"encoding/json"
	"errors"
	"net/http"

	httputils "github.com/mgarnier-home/utils/http"
	"github.com/mgarnier-home/utils/version"

	"github.com/mgarnier-home/traefik-conf/collector"
)

func NewHandler(c *collector.Collector) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		httputils.WriteTextResponse(w, "OK")
	})
	mux.HandleFunc("GET /dynamic-config", func(w http.ResponseWriter, _ *http.Request) {
		cfg, err := c.Collect()
		switch {
		case errors.Is(err, collector.ErrNoRoutes):
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
		case err != nil:
			http.Error(w, err.Error(), http.StatusInternalServerError)
		default:
			httputils.WriteYamlResponse(w, cfg)
		}
	})
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(c.Stats())
	})
	mux.Handle("GET /version", version.Handler())
	return mux
}

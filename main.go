package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/mgarnier-home/utils/config"
	httputils "github.com/mgarnier-home/utils/http"
	"github.com/mgarnier-home/utils/logger"
	"github.com/mgarnier-home/utils/version"
)

func main() {
	// Avant le logger : le .env chargé ici peut définir LOG_LEVEL.
	var env Env
	errs := config.GetConfig(&env)
	logger.InitAppLogger("TRAEFIK-CONF")
	for _, err := range errs {
		logger.Errorf("%v", err)
	}
	if len(errs) > 0 {
		os.Exit(1)
	}
	hosts, err := parseHosts(env.DockerHosts)
	if err != nil {
		logger.Errorf("%v", err)
		os.Exit(1)
	}

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", env.ServerPort),
		Handler:           newHandler(NewCollector(hosts, env.DataFilePath)),
		ReadHeaderTimeout: 5 * time.Second,
	}
	logger.Infof("Écoute sur le port %d", env.ServerPort)
	logger.Errorf("Serveur arrêté : %v", server.ListenAndServe())
	os.Exit(1)
}

func newHandler(c *Collector) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		httputils.WriteTextResponse(w, "OK")
	})
	mux.HandleFunc("GET /dynamic-config", func(w http.ResponseWriter, _ *http.Request) {
		cfg, err := c.Collect()
		switch {
		case errors.Is(err, errNoRoutes):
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

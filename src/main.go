package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	envconfig "github.com/mgarnier-home/utils/config"
	"github.com/mgarnier-home/utils/logger"

	"github.com/mgarnier-home/traefik-conf/collector"
	"github.com/mgarnier-home/traefik-conf/docker"
	"github.com/mgarnier-home/traefik-conf/server"
)

// Env est lu par config.GetConfig de utils.
type Env struct {
	ServerPort   int      `key:"SERVER_PORT" default-value:"3000"`
	DataFilePath string   `key:"DATA_FILE_PATH" required:"true"`
	DockerHosts  []string `key:"DOCKER_HOSTS" required:"true"`
}

func main() {
	// Avant le logger : le .env chargé ici peut définir LOG_LEVEL.
	var env Env
	errs := envconfig.GetConfig(&env)
	logger.InitAppLogger("TRAEFIK-CONF")
	for _, err := range errs {
		logger.Errorf("%v", err)
	}
	if len(errs) > 0 {
		os.Exit(1)
	}
	hosts, err := docker.ParseHosts(env.DockerHosts)
	if err != nil {
		logger.Errorf("%v", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", env.ServerPort),
		Handler:           server.NewHandler(collector.New(hosts, env.DataFilePath)),
		ReadHeaderTimeout: 5 * time.Second,
	}
	logger.Infof("Écoute sur le port %d", env.ServerPort)
	logger.Errorf("Serveur arrêté : %v", srv.ListenAndServe())
	os.Exit(1)
}

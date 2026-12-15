// Package docker lit les conteneurs des hôtes par leur docker-socket-proxy.
package docker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Labels lus sur les conteneurs. Les autres ne sont pas gardés : ils finiraient dans le fichier d'état.
const (
	LabelPrefix   = "traefik-conf."
	SablierPrefix = "sablier."
	ComposeLabel  = "com.docker.compose.service"
)

type Container struct {
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels"` // clés et valeurs sans espaces autour
}

// Host est un hôte Docker, joint via son docker-socket-proxy.
type Host struct {
	Name string
	URL  string
	IP   string // sert aussi à joindre les services de l'hôte
}

// ParseHosts lit DOCKER_HOSTS : « nom=http://ip:port », une entrée par hôte.
func ParseHosts(entries []string) ([]Host, error) {
	var hosts []Host
	seen := map[string]bool{}
	for _, entry := range entries {
		name, rawURL, _ := strings.Cut(entry, "=")
		name, rawURL = strings.TrimSpace(name), strings.TrimRight(strings.TrimSpace(rawURL), "/")
		u, err := url.Parse(rawURL)
		if name == "" || err != nil || u.Scheme != "http" || u.Hostname() == "" {
			return nil, fmt.Errorf("DOCKER_HOSTS : entrée invalide %q (attendu nom=http://ip:port)", entry)
		}
		// Les routeurs sont nommés en minuscules : deux noms qui ne diffèrent que par la casse se mélangeraient.
		key := strings.ToLower(name)
		if seen[key] {
			return nil, fmt.Errorf("DOCKER_HOSTS : hôte en double %q", entry)
		}
		seen[key] = true
		hosts = append(hosts, Host{Name: name, URL: rawURL, IP: u.Hostname()})
	}
	return hosts, nil
}

// ListContainers liste les conteneurs d'un hôte qui portent un label traefik-conf.* ou sablier.*,
// arrêtés compris : Sablier doit pouvoir les démarrer à la demande. Les erreurs sont courtes et sans
// URL, /stats les affiche telles quelles.
func ListContainers(ctx context.Context, baseURL string) ([]Container, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/containers/json?all=1", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, shortError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	var raw []struct {
		Names  []string
		Labels map[string]string
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, shortError(err)
		}
		return nil, fmt.Errorf("réponse invalide : %w", err)
	}

	if raw == nil { // « null » se décode sans erreur et passerait pour un hôte sans conteneur
		return nil, errors.New("réponse invalide : null")
	}

	containers := []Container{}
	for _, r := range raw {
		labels, routed := keepLabels(r.Labels)
		if !routed || len(r.Names) == 0 {
			continue
		}
		containers = append(containers, Container{Name: strings.TrimPrefix(r.Names[0], "/"), Labels: labels})
	}
	slices.SortFunc(containers, func(a, b Container) int { return cmp.Compare(a.Name, b.Name) })
	return containers, nil
}

// keepLabels ne garde que les labels utiles : les autres finiraient dans le fichier d'état. routed est
// faux pour un conteneur qui ne nous concerne pas.
func keepLabels(labels map[string]string) (kept map[string]string, routed bool) {
	kept = map[string]string{}
	for key, value := range labels {
		key = strings.TrimSpace(key)
		ours := strings.HasPrefix(key, LabelPrefix) || strings.HasPrefix(key, SablierPrefix)
		if ours || key == ComposeLabel {
			kept[key] = strings.TrimSpace(value)
		}
		routed = routed || ours
	}
	return kept, routed
}

func shortError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("timeout")
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

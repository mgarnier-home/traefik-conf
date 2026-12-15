package collector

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

// listContainers liste les conteneurs d'un hôte qui portent un label traefik-conf.* ou sablier.*,
// arrêtés compris : Sablier doit pouvoir les démarrer à la demande. Les erreurs sont courtes et sans
// URL, /stats les affiche telles quelles.
func listContainers(ctx context.Context, baseURL string) ([]Container, error) {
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
		ours := strings.HasPrefix(key, labelPrefix) || strings.HasPrefix(key, "sablier.")
		if ours || key == composeLabel {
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

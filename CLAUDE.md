# traefik-conf

Service Go appelé par Traefik toutes les 10 s : il lit les labels des conteneurs des quatre hôtes et
renvoie les routes. Déployé sur apollon par la stack `network` du repo `orchestrator`. Labels,
variables et API : `README.md`. Spec : `docs/superpowers/specs/2026-12-15-traefik-conf-design.md`.

**Une erreur ici coupe tous les services du homelab.** Traefik garde sa dernière configuration valide
sur une erreur HTTP, mais applique telle quelle une configuration incomplète.

## Commandes

| Action                                                          | Commande            |
| --------------------------------------------------------------- | ------------------- |
| Tests et lint                                                   | `task test`         |
| Compiler (`bin/traefik-conf`)                                   | `task build`        |
| Générer `.env` (vrais hôtes, copie du `config.yml` de production) | `task env`        |
| Lancer en local sur le port 13000, en lecture seule             | `task run`          |
| Construire l'image                                              | `task docker:build` |

## Fichiers

- `main.go` : variables d'environnement et routes HTTP
- `config.go` : `DOCKER_HOSTS` et `config.yml`
- `docker.go` : conteneurs d'un hôte, par son `docker-socket-proxy`
- `routes.go` : conteneurs → routes et avertissements, sans entrée-sortie
- `collector.go` : lecture en parallèle, dernier état connu, stats

## Règles

- Le code le plus simple qui marche : pas d'option ni d'abstraction « au cas où ».
- Pas d'autre dépendance directe que `utils` et `yaml.v3`.
- homepage lit `/stats` (`backend/stats/traefikconf.go`) et les labels `traefik-conf.port` et
  `traefik-conf.name` (`backend/collector/docker.go`) : un changement de format se fait des deux côtés.

## Publication

- `test.yml` : `go vet`, tests et lint sur chaque PR vers `main` et chaque push sur `main`.
- `publish.yml`, lancé par un tag `vX.Y.Z` présent sur `main` : image `mgarnier11/traefik-conf`, amd64
  et arm64.

## Définition de « terminé »

`task test` passe. Pour un changement de `routes.go`, comparer aussi la sortie de `task run` à celle de
la production (`/dynamic-config` sur apollon).

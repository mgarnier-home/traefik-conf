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
| Lancer en local avec `.env` (`DOCKER_HOSTS`, `DATA_FILE_PATH`)  | `task run`          |
| Construire l'image                                              | `task docker:build` |

## Fichiers

Le module Go est dans `src/`.

Un package par responsabilité ; chacun n'importe que ceux qui le précèdent :

- `src/config/` : `config.yml`
- `src/docker/` : `DOCKER_HOSTS` et conteneurs d'un hôte, par son `docker-socket-proxy`
- `src/routes/` : conteneurs → routes et avertissements, sans entrée-sortie
- `src/collector/` : lecture en parallèle, dernier état connu, stats
- `src/server/` : routes HTTP
- `src/main.go` : variables d'environnement, démarrage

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

`task test` passe. Pour un changement de `src/routes/`, comparer aussi la sortie de `task run` à celle de
la production (`/dynamic-config` sur apollon).

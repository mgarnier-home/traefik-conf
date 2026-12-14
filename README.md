# traefik-conf

Génère la configuration dynamique de Traefik à partir des labels des conteneurs de plusieurs hôtes
Docker. Le provider Docker de Traefik ne lit qu'un seul hôte : ce service lit les autres par leur
`docker-socket-proxy` et répond au provider HTTP.

```yaml
# static.yml de Traefik
providers:
  http:
    endpoint: http://traefik-conf:3000/dynamic-config
    pollInterval: 10s
```

## Exposer un service

`traefik-conf.port` suffit : le service est servi sur `<nom du service compose>.<domainName>`, avec les
middlewares par défaut.

| Label                                        | Effet                                                                  |
| -------------------------------------------- | ---------------------------------------------------------------------- |
| `traefik-conf.port`                          | Port publié sur l'hôte ; crée le routeur et le service                 |
| `traefik-conf.name`                          | Sous-domaine, à la place du nom du service compose                     |
| `traefik-conf.middlewares`                   | Remplace les middlewares par défaut (vide : ceux par défaut)           |
| `traefik-conf.http.routers.<nom>.<champ>`    | Routeur supplémentaire, ou champ du routeur par défaut `<hôte>_<nom>`  |
| `sablier.group`                              | Ajoute le middleware Sablier du groupe au routeur par défaut           |
| `sablier.group.strategy`                     | `dynamic` : page d'attente ; sinon, blocage d'une minute maximum       |

Champs d'un routeur : `rule`, `service`, `entrypoints`, `middlewares`, `tls.certResolver` et
`tls.options`. Un routeur supplémentaire ne reçoit **aucun** middleware par défaut.

Un label inconnu, un label de routeur vide, un port invalide ou deux routeurs avec la même règle sont signalés dans les logs et
dans `/stats`, sans bloquer les autres routes.

## Configuration

| Variable         | Obligatoire | Rôle                                                       |
| ---------------- | ----------- | ---------------------------------------------------------- |
| `DOCKER_HOSTS`   | oui         | `nom=http://ip:port,…` : le `docker-socket-proxy` par hôte |
| `DATA_FILE_PATH` | oui         | Chemin de `config.yml`                                     |
| `SERVER_PORT`    | non         | 3000 par défaut                                            |
| `LOG_LEVEL`      | non         | `info` par défaut                                          |

`config.yml`, relu à chaque appel :

```yaml
domainName: example.fr # obligatoire
defaultEntrypoints: https # obligatoire
defaultMiddlewares: ip-wl@file,authelia@file # obligatoire
defaultTls: # facultatif
  defaultCertResolver: tls-resolver
  defaultOptions: ca@file
sablierUrl: http://10.0.0.1:10000
sablierTheme: default
sablierSessionDuration: 5m
```

## API

| Route                 | Réponse                                                                       |
| --------------------- | ----------------------------------------------------------------------------- |
| `GET /dynamic-config` | Configuration Traefik en YAML ; 500 si `config.yml` est invalide, 503 sans route |
| `GET /stats`          | État du dernier appel : hôtes, routeurs, routeurs sans middleware, avertissements |
| `GET /version`        | Version, commit et date                                                       |
| `GET /`               | `OK`                                                                          |

## Ne jamais faire disparaître des routes

- Sur une erreur, Traefik garde sa dernière configuration valide : mieux vaut répondre 500 ou 503
  qu'une configuration vide ou partielle.
- Un hôte injoignable garde ses dernières routes connues, conservées dans `config.state.json` à côté de
  `config.yml`.
- Un bloc vide n'est jamais émis. Le 28/10/2026, `middlewares: {}` a fait refuser toute la
  configuration par Traefik (`middlewares cannot be a standalone element`), et tous les services ont
  répondu 502 après son redémarrage.

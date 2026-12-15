# traefik-conf 3.0.0 — réécriture en Go, spec de conception

Date : 15/12/2026.

## Objectif

Remplacer `home-monorepo/apps/traefik-conf` (TypeScript, image 2.5.0) par un service Go dans son
propre repo. Le service garde son rôle : Traefik, sur apollon, l'appelle toutes les 10 s et reçoit
les routes déduites des labels des conteneurs des quatre hôtes.

**Critères de réussite :**

- les routes produites sont les mêmes que celles de la 2.5.0 sur les conteneurs réels, aux
  différences listées dans « Vérification » près ;
- aucune panne d'un hôte, aucun redémarrage et aucune faute dans `config.yml` ne fait disparaître
  des routes qui fonctionnaient ;
- la clé SSH n'est plus donnée au conteneur ;
- une erreur de label, un conflit ou un hôte injoignable se voit dans homepage.

## Hors périmètre

- Interface web, historique, notifications, InfluxDB.
- Toute modification de `home-monorepo` : l'ancienne application y reste telle quelle.
- La restriction des `docker-socket-proxy` à l'interface Tailscale (point 2.2 de l'audit). Ce
  service en dépend désormais : ils peuvent être restreints, mais plus retirés.

## Fonctionnalités supprimées

- `/proxy-enable/:n`, `/proxy-status/:n` et la clé `proxies` de `config.yml`.
- `/dynamic-config/:subDomain`.
- La variable `STACKS_TO_IGNORE`, lue mais jamais utilisée.
- Les labels `traefik-conf.http.services.*`.
- Les ports non numériques (`{{env "…"}}`).
- Le format JSON pour le fichier de configuration.

## Architecture

Un module Go, `github.com/mgarnier-home/traefik-conf`, dans `src/` :

| Fichier                         | Rôle                                                                  |
| ------------------------------- | --------------------------------------------------------------------- |
| `main.go`                       | Variables d'environnement, démarrage                                  |
| `server/server.go`              | Routes HTTP                                                           |
| `collector/config.go`           | Lecture et validation de `config.yml` et de `DOCKER_HOSTS`            |
| `collector/docker.go`           | Liste des conteneurs d'un hôte par son `docker-socket-proxy`          |
| `collector/routes.go`           | Fonction pure : conteneurs + configuration → routes et avertissements |
| `collector/collector.go`        | Lecture des hôtes en parallèle, dernier état connu, fichier d'état, stats |

Dépendances : `github.com/mgarnier-home/utils` (variables d'environnement, logger, `/version`) et
`gopkg.in/yaml.v3`. Pas de client Docker : un simple `GET /containers/json?all=1`, comme homepage.

### Déroulement d'un appel à `/dynamic-config`

1. `config.yml` est relu. S'il est illisible ou invalide, la réponse est une erreur 500.
2. Les hôtes sont interrogés en parallèle, 3 s maximum chacun.
3. Un hôte qui répond remplace son dernier état connu. Un hôte qui échoue garde le précédent.
4. Les routes sont calculées à partir du dernier état de chaque hôte. S'il n'y en a aucune, la
   réponse est une erreur 503.
5. La configuration est renvoyée en YAML.

En cas d'erreur 500 ou 503, Traefik garde sa dernière configuration valide. Il n'y a pas de boucle
en arrière-plan : c'est l'appel de Traefik qui déclenche la lecture.

## Configuration

### Variables d'environnement

| Variable         | Obligatoire | Rôle                                                                     |
| ---------------- | ----------- | ------------------------------------------------------------------------ |
| `DOCKER_HOSTS`   | oui         | `nom=http://ip:port,…`, même format que `HOMEPAGE_DOCKER_HOSTS`           |
| `DATA_FILE_PATH` | oui         | Chemin de `config.yml`                                                   |
| `SERVER_PORT`    | non         | Port d'écoute, 3000 par défaut                                           |
| `LOG_LEVEL`      | non         | Niveau de journalisation de `utils`                                      |

Le nom de l'hôte sert à nommer les routeurs (`athena_mealie`), et l'IP de son proxy sert aussi à
joindre ses services. Une entrée mal formée empêche le démarrage.

`SSH_USER` et `SSH_PRIVATE_KEY` ne sont plus lues. Aucune variable n'est à créer dans
`/mnt/secrets` : `<HÔTE>_IP` et `<HÔTE>_DOCKER_SOCKET_PROXY_PORT` existent déjà.

### `config.yml`

Le fichier actuel reste valide sans modification. Les clés lues sont :

| Clé                                                   | Obligatoire | Défaut    |
| ----------------------------------------------------- | ----------- | --------- |
| `domainName`                                          | oui         |           |
| `defaultEntrypoints`                                  | oui         |           |
| `defaultMiddlewares`                                  | oui         |           |
| `defaultTls.defaultCertResolver` et `.defaultOptions` | non         | absent    |
| `sablierUrl`                                          | non         | vide      |
| `sablierTheme`                                        | non         | `default` |
| `sablierSessionDuration`                              | non         | `5m`      |

`defaultMiddlewares` est obligatoire pour qu'une faute de frappe sur cette clé donne une erreur,
et non des routes sans protection. Les autres clés, dont `hosts` et `proxies`, sont ignorées : le
même fichier sert aux deux versions, ce qui permet de revenir à la 2.5.0.

## Labels

Les labels gardent leur sens actuel. Les espaces autour des clés, des valeurs et des éléments d'une
liste sont retirés, les éléments vides ignorés.

| Label                                            | Effet                                                                      |
| ------------------------------------------------ | -------------------------------------------------------------------------- |
| `traefik-conf.port`                              | Crée le routeur et le service par défaut                                   |
| `traefik-conf.name`                              | Sous-domaine ; sinon `com.docker.compose.service`                          |
| `traefik-conf.middlewares`                       | Remplace `defaultMiddlewares` ; une valeur vide laisse ceux par défaut     |
| `traefik-conf.http.routers.<nom>.rule`           | Règle d'un routeur supplémentaire                                          |
| `traefik-conf.http.routers.<nom>.service`        | Service visé                                                               |
| `traefik-conf.http.routers.<nom>.entrypoints`    | Liste séparée par des virgules                                             |
| `traefik-conf.http.routers.<nom>.middlewares`    | Liste séparée par des virgules                                             |
| `traefik-conf.http.routers.<nom>.tls.<clé>`      | `certResolver` ou `options`                                                |
| `sablier.group`                                  | Crée le middleware `sablier-<groupe>` et l'ajoute au routeur par défaut    |
| `sablier.group.strategy`                         | `dynamic` : page d'attente ; sinon, blocage d'une minute maximum           |

Pour un conteneur `mealie` d'athena avec `traefik-conf.port: 12023` :

- routeur et service `athena_mealie` (`<hôte>_<nom>` en minuscules) ;
- règle ``Host(`mealie.<domainName>`)`` ;
- serveur `http://<ip d'athena>:12023`.

Un routeur `traefik-conf.http.routers.<nom>` qui porte le nom du routeur par défaut de son conteneur
en remplace les champs indiqués, comme aujourd'hui (utilisé par `apollon_ntfy`).

Les conteneurs arrêtés sont routés aussi : Sablier en a besoin pour les démarrer à la demande.

Les labels sont lus par leur nom, jamais dans l'ordre où ils arrivent : le résultat ne dépend pas
de cet ordre.

### Sortie

Les blocs `services`, `routers` et `middlewares` vides ne sont pas émis. Traefik refuse toute la
configuration quand il reçoit `middlewares: {}` (panne du 28/10/2026).

La sortie est déterministe : les hôtes sont traités dans l'ordre de `DOCKER_HOSTS`, les conteneurs
dans l'ordre de leur nom.

### Avertissements

Un avertissement n'empêche jamais les autres routes de fonctionner. Il nomme l'hôte, le conteneur et
le label en cause.

| Cas                                                        | Effet sur les routes                        |
| ---------------------------------------------------------- | ------------------------------------------- |
| Label `traefik-conf.*` inconnu                             | Label ignoré                                |
| `traefik-conf.port` qui n'est pas un entier de 1 à 65535   | Pas de routeur ni de service par défaut     |
| Ni `traefik-conf.name` ni `com.docker.compose.service`     | Pas de routeur ni de service par défaut     |
| Label `traefik-conf.http.routers.*` vide                   | Label ignoré, le routeur garde sa valeur    |
| Routeur supplémentaire sans `rule` ou sans `service`       | Routeur ignoré                              |
| Deux conteneurs qui définissent différemment un même nom   | Le premier dans l'ordre de sortie est gardé |
| Deux routeurs avec la même règle                           | Les deux sont gardés                        |

Deux conteneurs qui donnent une définition identique (réplicas) ne provoquent pas d'avertissement.

Un avertissement est journalisé quand il apparaît, pas à chaque appel.

## Dernier état connu

Le dernier état de chaque hôte est tenu en mémoire et dans un fichier placé à côté de `config.yml`,
dont l'extension est remplacée par `.state.json` (`/traefik-data/config.state.json`).

- Contenu, par hôte : la date du dernier succès et, par conteneur, son nom et ses labels
  `traefik-conf.*`, `sablier.*` et `com.docker.compose.service`. Les autres labels n'y sont pas
  écrits.
- Écrit seulement quand les conteneurs ou leurs labels changent, dans un fichier temporaire ensuite
  renommé. Après un redémarrage, la date du dernier succès est donc celle de la dernière écriture.
- Fichier absent au démarrage : état vide. Illisible : état vide et erreur dans les logs.
- Erreur d'écriture : journalisée, sans effet sur la réponse.
- Un hôte retiré de `DOCKER_HOSTS` est oublié.

**Limite connue.** Le dossier est sur atlas (NFS). Atlas éteinte, le conteneur ne peut pas démarrer,
comme aujourd'hui ; s'il tourne déjà, Traefik garde sa dernière configuration.

## API HTTP

| Route                 | Réponse                                                        |
| --------------------- | -------------------------------------------------------------- |
| `GET /`               | `OK`, pour le healthcheck                                      |
| `GET /dynamic-config` | Configuration Traefik en YAML, ou erreur 500 / 503             |
| `GET /stats`          | État du dernier appel, en JSON                                 |
| `GET /version`        | Version, commit et date, par `utils`                           |

### `GET /stats`

Dates en UTC au format RFC 3339. L'appel ne déclenche aucune lecture des hôtes.

```json
{
  "lastRequestAt": "2026-12-15T10:00:00Z",
  "configError": null,
  "routers": 39,
  "hosts": [
    {
      "name": "athena",
      "reachable": false,
      "routers": 9,
      "lastSuccessAt": "2026-12-15T09:58:10Z",
      "error": "timeout"
    }
  ],
  "unprotectedRouters": ["apollon_potixx_public"],
  "warnings": ["apollon/authelia : label inconnu traefik-conf.http.services.apollon-ext.middlewares"]
}
```

- `lastRequestAt` est la date du dernier appel à `/dynamic-config`, `null` avant le premier. Les
  hôtes sont alors listés avec `reachable: false`.
- `configError` est le message d'erreur de `config.yml`, `null` s'il est valide. Les autres champs
  gardent alors leur dernière valeur.
- `hosts[].routers` compte les routes actives de l'hôte, même s'il est injoignable.
- `hosts[].lastSuccessAt` vaut `null` si l'hôte n'a jamais répondu ; `error` vaut `null` s'il répond.
- `unprotectedRouters` liste les routeurs produits sans aucun middleware.
- Les listes vides valent `[]`.

## Changements dans les autres repos

### homepage (version mineure)

Nouvelle intégration `traefik-conf`, qui lit `/stats` :

| Chip                              | Niveau    | Quand                                      | Au survol                           |
| --------------------------------- | --------- | ------------------------------------------ | ----------------------------------- |
| `39 routes`                       | `neutral` | Toujours                                   | Routeurs sans middleware            |
| `athena injoignable`              | `bad`     | Un chip par hôte injoignable               | Erreur et date du dernier succès    |
| `1 avertissement`                 | `warn`    | Au moins un avertissement                  | Liste des avertissements            |
| `config illisible`                | `bad`     | `configError` renseigné                    | Message d'erreur                    |
| `plus lu par Traefik`             | `bad`     | `lastRequestAt` absent ou de plus d'1 min  | Date du dernier appel               |

Quand `lastRequestAt` est `null`, seul le dernier chip est affiché : le reste n'a pas encore de
valeur.

### orchestrator

- `network/apollon.network.yml`, service `traefik-conf` : image 3.0.0, `DOCKER_HOSTS` à la place de
  `SSH_USER` et `SSH_PRIVATE_KEY`, label `homepage.stats: traefik-conf`.
- `mealie/athena.mealie.yml` : retrait du commentaire sur le contournement de `middlewares: {}`. Les
  labels `sablier.*` ne sont plus nécessaires à Traefik ; les garder ou non est un choix du
  propriétaire.
- `network/apollon.network.yml`, service `authelia` : voir ci-dessous.

### Décision à prendre : accès à la page d'Authelia

Deux routeurs ont la règle ``Host(`authelia.mgarnier11.fr`)`` et la même priorité :
`apollon_authelia` (`ip-wl`, `authelia`) et `authelia-ext`, sans middleware. Le label
`http.services.apollon-ext.middlewares: ip-wl@file,geoblock@file` visait sans doute
`http.routers.authelia-ext.middlewares`. La 3.0.0 garde ce comportement et le signale par deux
avertissements et une entrée de `unprotectedRouters`. La correction se fait dans orchestrator et ne
bloque pas cette version.

## Repo et publication

- `mgarnier-home/traefik-conf`, public comme autoscaler et autosaver.
- Image `mgarnier11/traefik-conf`, amd64 et arm64. La version part de 3.0.0 : l'image existe déjà
  jusqu'à 2.5.0.
- `Dockerfile` : image finale `alpine`, car le healthcheck du compose utilise `wget`.
- CI reprise de homepage, sans la partie front : `test.yml` (`go vet`, `go test -race`,
  golangci-lint) sur chaque PR et sur `main`, `publish.yml` sur un tag `vX.Y.Z`.
- `.tool-versions`, `.golangci.yml` et `taskfile.yml` sur le modèle de homepage, plus un `CLAUDE.md`
  et un `README.md`.

## Vérification

**Tests automatiques**, avec de faux `docker-socket-proxy` (`httptest`) :

- calcul des routes : chaque label, chaque cas du tableau des avertissements, blocs vides absents ;
- hôte en erreur ou trop lent : ses routes restent, celles des autres aussi ;
- redémarrage avec un hôte éteint : ses routes viennent du fichier d'état ;
- `config.yml` invalide ou sans `defaultMiddlewares` : erreur 500, puis retour à la normale une fois
  corrigé ; aucune route : erreur 503 ;
- `/stats` avant le premier appel, en marche normale et avec un hôte injoignable.

**Avant la fusion**, depuis dev-vm-home, avec une copie de `config.yml` et les vrais hôtes :

1. comparer la sortie à celle de la 2.5.0. Seule différence attendue, hors ordre des clés :
   l'absence du service vide `apollon-ext` ;
2. faire lire la sortie à un Traefik 3.8 local et vérifier qu'il l'accepte, avec et sans conteneur
   Sablier.

## Ordre de mise en production

1. Publier traefik-conf 3.0.0.
2. Publier la nouvelle version de homepage : le label `homepage.stats: traefik-conf` y serait
   inconnu avant.
3. Modifier orchestrator, puis vérifier que le nombre de routeurs `@http` de Traefik n'a pas changé
   et qu'ils sont tous actifs.

**Retour arrière :** remettre l'image 2.5.0 et les deux variables SSH. `config.yml` n'a pas changé.

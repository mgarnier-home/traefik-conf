FROM golang:1.26.4-alpine AS build
WORKDIR /src
COPY src/go.mod src/go.sum ./
RUN go mod download
COPY src/ ./
# Après le téléchargement des modules : un commit différent n'invalide pas leur cache.
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown
RUN CGO_ENABLED=0 go build \
    -ldflags="-X 'github.com/mgarnier-home/utils/buildinfo.Version=${VERSION}' -X 'github.com/mgarnier-home/utils/buildinfo.Commit=${COMMIT}' -X 'github.com/mgarnier-home/utils/buildinfo.Date=${DATE}'" \
    -o /traefik-conf .

# alpine et non distroless : le healthcheck du compose utilise wget.
FROM alpine:3
COPY --from=build /traefik-conf /traefik-conf
EXPOSE 3000
ENTRYPOINT ["/traefik-conf"]

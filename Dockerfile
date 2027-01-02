# Corestone server image: web client and plugins built with Node, server built with Go,
# shipped on a minimal Debian base with git (the server drives git plumbing).
#
#   docker build -t corestone .
#   docker run -p 8080:8080 -e CORESTONE_DB=postgres://... -v corestone-data:/data corestone

FROM node:22-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
ENV PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run typecheck && npm run build

# the frontend plugins (plugins/README.md): each builds on its own
FROM node:22-bookworm-slim AS plugins
WORKDIR /src/plugins/admin-ui
COPY plugins/admin-ui/package.json plugins/admin-ui/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY plugins/admin-ui/ ./
RUN npm run typecheck && npm run build

# draw.io for diagrams in rich text (a pinned release)
FROM debian:bookworm-slim AS drawio
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl unzip \
 && rm -rf /var/lib/apt/lists/*
COPY scripts/fetch-drawio.sh /fetch-drawio.sh
RUN /fetch-drawio.sh /out/drawio

FROM golang:1.24-bookworm AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/corestone ./cmd/corestone

FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends git ca-certificates curl \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 --home /data --create-home corestone
COPY --from=server /out/corestone /usr/local/bin/corestone
COPY --from=web /src/web/dist /srv/web
COPY --from=drawio /out/drawio /srv/drawio
# The plugins' built files next to their definition file. To serve your own
# frontends, mount a definition file and point CORESTONE_FRONTENDS at it.
COPY plugins/frontends.json /srv/plugins/frontends.json
COPY --from=plugins /src/plugins/admin-ui/dist /srv/plugins/admin-ui/dist
# CORESTONE_DRAWIO= (empty) turns diagrams off
ENV CORESTONE_REPO=/data/corestone.git \
    CORESTONE_ADDR=0.0.0.0:8080 \
    CORESTONE_WEB=/srv/web \
    CORESTONE_DRAWIO=/srv/drawio \
    CORESTONE_FRONTENDS=/srv/plugins/frontends.json
VOLUME ["/data"]
EXPOSE 8080
USER corestone
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD curl -fsS http://127.0.0.1:8080/api/health || exit 1
ENTRYPOINT ["corestone"]

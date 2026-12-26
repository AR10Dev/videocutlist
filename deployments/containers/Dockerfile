FROM node:26.15.1-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS web
WORKDIR /src/web
RUN npm install --global pnpm@12.30.1
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist /src/internal/web/webassets/dist
RUN CGO_ENABLED=0 go build -tags embed_frontend -trimpath -o /videocutlist ./cmd/videocutlist

FROM debian:bookworm-slim@sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 --home-dir /nonexistent --shell /usr/sbin/nologin videocutlist \
    && mkdir -p /var/lib/videocutlist/data /var/lib/videocutlist/exports /var/cache/videocutlist/previews /srv/videocutlist/media
COPY --from=server /videocutlist /usr/local/bin/videocutlist
RUN chown -R videocutlist:videocutlist /var/lib/videocutlist /var/cache/videocutlist /srv/videocutlist
USER videocutlist
WORKDIR /opt/videocutlist
ENV VIDEOCUTLIST_LISTEN_ADDRESS=0.0.0.0 \
    VIDEOCUTLIST_AUTH_MODE=bearer \
    VIDEOCUTLIST_PORT=8787 \
    VIDEOCUTLIST_DATABASE_PATH=/var/lib/videocutlist/data/videocutlist.db \
    VIDEOCUTLIST_CACHE_DIR=/var/cache/videocutlist/previews \
    VIDEOCUTLIST_EXPORT_DIR=/var/lib/videocutlist/exports \
    VIDEOCUTLIST_MEDIA_ROOTS_JSON='{"media":"/srv/videocutlist/media"}' \
    VIDEOCUTLIST_FFMPEG_PATH=/usr/bin/ffmpeg \
    VIDEOCUTLIST_FFPROBE_PATH=/usr/bin/ffprobe
EXPOSE 8787
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD curl --fail --silent http://127.0.0.1:8787/health || exit 1
ENTRYPOINT ["/usr/local/bin/videocutlist"]

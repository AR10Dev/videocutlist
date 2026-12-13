FROM node:26.15.0-bookworm-slim@sha256:4a5807762790d6e489c993634938788d597859e636be4c5219f4f3690119ba2f AS web
WORKDIR /src/web
RUN npm install --global pnpm@12.29.0
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

FROM golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist /src/internal/web/webassets/dist
RUN CGO_ENABLED=0 go build -tags embed_frontend -trimpath -o /videocutlist ./cmd/videocutlist

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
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

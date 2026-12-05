# One image, two processes: `chat` (public) supervises CLIProxyAPI (127.0.0.1 only).
# Web + chat stages build-verified offline (vendored modules); proxy stage needs network. See docs/deployment.md.

# --- 1. web UI
FROM node:24-alpine AS web
WORKDIR /w
COPY chat/web/package.json chat/web/package-lock.json ./
RUN npm ci
COPY chat/web/ ./
RUN npm run build

# --- 2. chat server (pure Go, CGO off; embeds the UI)
FROM golang:1.26-alpine AS chat
WORKDIR /src
COPY chat/go.mod chat/go.sum ./
RUN go mod download
COPY chat/ ./
COPY --from=web /w/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/chat .

# --- 3. CLIProxyAPI from the pinned submodule
FROM golang:1.26-alpine AS proxy
RUN apk add --no-cache build-base
WORKDIR /src
COPY cliproxyapi/go.mod cliproxyapi/go.sum ./
RUN go mod download
COPY cliproxyapi/ ./
RUN CGO_ENABLED=1 go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/cliproxyapi ./cmd/server/

# --- runtime
FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app \
 && mkdir /data && chown app /data
COPY --from=chat  /out/chat /usr/local/bin/chat
COPY --from=proxy /out/cliproxyapi /usr/local/bin/cliproxyapi
COPY deploy/entrypoint.sh /entrypoint.sh
# CLIProxyAPI may write relative paths (logs); /data is the only writable volume.
WORKDIR /data
USER app
ENV CHAT_DATA_DIR=/data CHAT_ADDR=:8080 CLIPROXY_BIN=/usr/local/bin/cliproxyapi
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/entrypoint.sh"]

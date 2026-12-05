#!/bin/sh
# Renders CLIProxyAPI's config from runtime env (secrets never baked into the image),
# then starts the chat server, which supervises the proxy.
set -eu
: "${UPSTREAM_KEY:?UPSTREAM_KEY must be set}"
umask 077
mkdir -p /data/auths
cat > /data/cliproxy.yaml <<YAML
config-version: 8
server:
  host: "127.0.0.1"   # loopback only: chat is the sole public listener
  port: 8317
oauth:
  auth-dir: "/data/auths"
access:
  api-keys:
    - "${UPSTREAM_KEY}"
YAML
export CLIPROXY_CONFIG=/data/cliproxy.yaml
exec /usr/local/bin/chat

#!/usr/bin/env bash
# Run the desktop shell against a disposable local instance.
#
# Starts a Go instance built from this working tree on a loopback port with a
# database of its own, terminates TLS in front of it (mkcert), then starts the
# Tauri window with the Svelte dev server. The desktop app refuses plain http,
# so the address to enter on the Connect screen is the https one printed at
# startup.
#
# Environment:
#   TURBOIST_DESKTOP_DEV_API_PORT    internal HTTP port (default 8790)
#   TURBOIST_DESKTOP_DEV_HTTPS_PORT  address entered in the app (default 8791)
#   TURBOIST_DESKTOP_DEV_CONFIG      server config; defaults to config.yml,
#                                    then config.example.yml
#
# State (database, certificate, secrets, logs) lives under
# frontend/src-tauri/target/desktop-dev/ and survives restarts. Delete that
# directory for a clean instance.
set -euo pipefail

ROOT=$(cd -- "$(dirname -- "$0")/../../.." && pwd)
STATE="$ROOT/frontend/src-tauri/target/desktop-dev"
API_PORT="${TURBOIST_DESKTOP_DEV_API_PORT:-8790}"
HTTPS_PORT="${TURBOIST_DESKTOP_DEV_HTTPS_PORT:-8791}"

fail() { echo "error: $*" >&2; exit 1; }
ok() { printf 'ok   %s\n' "$*"; }

[ "$(uname -s)" = "Darwin" ] || fail "the desktop app is macOS only"
command -v go >/dev/null 2>&1 || fail "go is required for the local instance"
command -v yarn >/dev/null 2>&1 || fail "yarn is required for the Svelte dev server"
command -v python3 >/dev/null 2>&1 || fail "python3 is required for the TLS terminator"
command -v curl >/dev/null 2>&1 || fail "curl is required to check that the instance is up"
command -v openssl >/dev/null 2>&1 || fail "openssl is required for the local certificate"
command -v mkcert >/dev/null 2>&1 || {
    echo "error: mkcert is required; the desktop app only connects over https." >&2
    echo "  brew install mkcert && mkcert -install" >&2
    exit 1
}

CONFIG="${TURBOIST_DESKTOP_DEV_CONFIG:-}"
if [ -z "$CONFIG" ]; then
    if [ -f "$ROOT/config.yml" ]; then
        CONFIG="$ROOT/config.yml"
    else
        CONFIG="$ROOT/config.example.yml"
    fi
fi
[ -f "$CONFIG" ] || fail "server config not found: $CONFIG"

port_busy() {
    lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1
}
port_busy "$API_PORT" && fail "port $API_PORT is already in use; set TURBOIST_DESKTOP_DEV_API_PORT"
port_busy "$HTTPS_PORT" && fail "port $HTTPS_PORT is already in use; set TURBOIST_DESKTOP_DEV_HTTPS_PORT"

mkdir -p "$STATE/data" "$STATE/logs"

if [ ! -f "$STATE/secrets.env" ]; then
    umask 077
    {
        echo "JWT_SECRET=$(openssl rand -hex 32)"
        echo "API_TOKEN_SALT=$(openssl rand -hex 32)"
        echo "TOTP_SECRET_KEY=$(openssl rand -hex 32)"
    } > "$STATE/secrets.env"
fi
# shellcheck disable=SC1091
set -a
. "$STATE/secrets.env"
set +a

if [ ! -f "$STATE/cert.pem" ] || ! openssl x509 -checkend 86400 -noout -in "$STATE/cert.pem" >/dev/null 2>&1; then
    echo "==> issuing a local certificate with mkcert"
    mkcert -cert-file "$STATE/cert.pem" -key-file "$STATE/key.pem" \
        127.0.0.1 localhost >/dev/null
fi

echo "==> building the server"
cd "$ROOT"
go build -o "$STATE/turboist" ./cmd/turboist

SERVER_PID=""
PROXY_PID=""
cleanup() {
    set +e
    [ -n "$PROXY_PID" ] && kill "$PROXY_PID" 2>/dev/null
    [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null
    [ -n "$PROXY_PID" ] && wait "$PROXY_PID" 2>/dev/null
    [ -n "$SERVER_PID" ] && wait "$SERVER_PID" 2>/dev/null
}
trap cleanup EXIT INT TERM

echo "==> starting the instance on 127.0.0.1:$API_PORT"
# Run from its own directory so the repository .env is not loaded and the
# instance cannot reach a real database.
(
    cd "$STATE/data"
    BIND="127.0.0.1:$API_PORT" \
    BASE_URL="https://127.0.0.1:$HTTPS_PORT" \
    JWT_SECRET="$JWT_SECRET" \
    API_TOKEN_SALT="$API_TOKEN_SALT" \
    TOTP_SECRET_KEY="$TOTP_SECRET_KEY" \
    DATA_PATH="$STATE/data/turboist.db" \
    LOG_LEVEL="info" \
    exec "$STATE/turboist" -config "$CONFIG"
) >"$STATE/logs/server.log" 2>&1 &
SERVER_PID=$!

for _ in $(seq 1 60); do
    if curl -fsS "http://127.0.0.1:$API_PORT/api/config" >/dev/null 2>&1; then
        break
    fi
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
        cat "$STATE/logs/server.log" >&2
        fail "the instance exited on startup"
    fi
    sleep 0.5
done
curl -fsS "http://127.0.0.1:$API_PORT/api/config" >/dev/null 2>&1 \
    || { cat "$STATE/logs/server.log" >&2; fail "the instance never became reachable"; }
ok "instance http://127.0.0.1:$API_PORT (database $STATE/data/turboist.db)"

echo "==> starting the TLS terminator"
python3 "$ROOT/frontend/src-tauri/probe/harness.py" \
    --port "$HTTPS_PORT" --upstream-port "$API_PORT" \
    --cert "$STATE/cert.pem" --key "$STATE/key.pem" \
    --report-file "$STATE/logs/harness.jsonl" \
    >/dev/null 2>"$STATE/logs/harness.log" &
PROXY_PID=$!

for _ in $(seq 1 40); do
    if curl -fsS "https://127.0.0.1:$HTTPS_PORT/api/config" >/dev/null 2>&1; then
        break
    fi
    if ! kill -0 "$PROXY_PID" 2>/dev/null; then
        cat "$STATE/logs/harness.log" >&2
        fail "the TLS terminator exited on startup"
    fi
    sleep 0.25
done
curl -fsS "https://127.0.0.1:$HTTPS_PORT/api/config" >/dev/null 2>&1 \
    || {
        cat "$STATE/logs/harness.log" >&2
        echo "error: https://127.0.0.1:$HTTPS_PORT never became reachable." >&2
        echo "  If the terminator is running, trust its CA first: mkcert -install" >&2
        exit 1
    }
ok "https://127.0.0.1:$HTTPS_PORT"

cat <<EOF

==> connect the app to https://127.0.0.1:$HTTPS_PORT
    The first run creates the user from the setup screen; later runs reuse the
    database in frontend/src-tauri/target/desktop-dev/data.
    System Share needs an installed build: just desktop-build

EOF

cd "$ROOT/frontend"
yarn tauri dev

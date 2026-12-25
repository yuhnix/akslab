#!/usr/bin/env bash
# Runs the registry protocol test against a disposable Azurite container.
set -euo pipefail
cd "$(dirname "$0")/.."
docker=${DOCKER:-docker}
image=${AZURITE:?set AZURITE to the emulator image}
name=akslab-azurite-$$
tmp=$(mktemp -d)
trap '"$docker" rm -f "$name" >/dev/null 2>&1 || true; rm -rf "$tmp"' EXIT

openssl req -x509 -newkey rsa:2048 -nodes -keyout "$tmp/key.pem" -out "$tmp/cert.pem" -days 1 \
  -subj /CN=localhost -addext subjectAltName=IP:127.0.0.1 2>/dev/null
chmod 755 "$tmp"
chmod 644 "$tmp"/*.pem # throwaway key for a local emulator

"$docker" run -d --name "$name" -p 127.0.0.1::10002 -v "$tmp:/certs:ro,Z" "$image" \
  azurite-table --tableHost 0.0.0.0 --oauth basic --cert /certs/cert.pem --key /certs/key.pem --skipApiVersionCheck >/dev/null
port=$("$docker" port "$name" 10002/tcp | head -1 | sed 's/.*://')
for _ in $(seq 30); do
  curl -ks -o /dev/null "https://127.0.0.1:$port/" && break
  sleep 1
done
AKSLAB_TEST_AZURITE="https://127.0.0.1:$port/devstoreaccount1" go test ./test/integration -run TestRegistryProtocol -count=1 -v

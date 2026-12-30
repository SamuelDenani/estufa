#!/usr/bin/env bash
# Starts or updates the greenhouse stack with secrets from Bitwarden Secrets
# Manager. No secret is written to disk by this script.
#
# Needs: docker compose, bws (Bitwarden Secrets Manager CLI), jq.
# Env:   BWS_ACCESS_TOKEN  machine account token (typed when it is not set)
#        BWS_PROJECT_ID    id of the project that holds the secrets
#
# The names it looks for are the ones in the x-homelab block of compose.yaml
# and in x-secrets of the other files, as they are or with ESTUFA__ in front, for a project shared by several apps.
# Settings that are not secret come from the shell or from .env, which compose
# reads by itself (see .env.example). COMPOSE_FILE, there or in the shell, adds
# compose.port.yaml or compose.broker.yaml.
set -euo pipefail

cd "$(dirname "$0")"

for bin in docker bws jq; do
  command -v "$bin" >/dev/null || { echo "missing: $bin" >&2; exit 1; }
done

names=$(docker compose config --no-interpolate --format json |
  jq -r '(."x-homelab" | .secrets + .optional_secrets) + (."x-secrets" // []) | .[]')

if [ -f .env ]; then
  while IFS= read -r name; do
    if grep -qE "^[[:space:]]*(export[[:space:]]+)?${name}[[:space:]]*=" .env; then
      echo "remove the $name line from .env: secrets come from Bitwarden" >&2
      exit 1
    fi
  done <<<"$names"
fi

if [ -z "${BWS_ACCESS_TOKEN:-}" ]; then
  read -r -s -p "BWS_ACCESS_TOKEN: " BWS_ACCESS_TOKEN
  echo
  export BWS_ACCESS_TOKEN
fi
: "${BWS_PROJECT_ID:?set BWS_PROJECT_ID to the id of the project with the secrets}"

secrets_json=$(bws secret list "$BWS_PROJECT_ID" --output json)
while IFS= read -r name; do
  value=$(jq -r --arg name "$name" \
    '[.[] | select(.key == "ESTUFA__" + $name)] + [.[] | select(.key == $name)] | .[0].value // empty' <<<"$secrets_json")
  # A missing one is left to compose, which names it when it is required.
  if [ -n "$value" ]; then export "$name=$value"; fi
done <<<"$names"
unset secrets_json value BWS_ACCESS_TOKEN

if [ "${1:-}" = "--no-build" ]; then
  exec docker compose up -d --wait --no-build
fi
exec docker compose up -d --wait --build

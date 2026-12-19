#!/usr/bin/env bash
# Starts the greenhouse stack with secrets from Bitwarden Secrets Manager.
#
# Needs: docker compose, bws (Bitwarden Secrets Manager CLI), jq.
# Env:   BWS_ACCESS_TOKEN  machine account token (type it or export it in the
#                          shell; it is never written by this script)
#        BWS_PROJECT_ID    id of the "estufa" project in Secrets Manager
#
# Secrets are read into this process environment and handed to compose. No
# secret file is written to disk by this script.
set -euo pipefail

cd "$(dirname "$0")"

for bin in docker bws jq; do
  command -v "$bin" >/dev/null || { echo "missing: $bin" >&2; exit 1; }
done

if [ -z "${BWS_ACCESS_TOKEN:-}" ]; then
  read -r -s -p "BWS_ACCESS_TOKEN: " BWS_ACCESS_TOKEN
  echo
  export BWS_ACCESS_TOKEN
fi
: "${BWS_PROJECT_ID:?set BWS_PROJECT_ID to the estufa project id}"

secrets_json=$(bws secret list "$BWS_PROJECT_ID" --output json)

# Every secret key becomes an environment variable of the same name.
while IFS=$'\t' read -r key value; do
  [[ "$key" =~ ^[A-Z][A-Z0-9_]*$ ]] || { echo "skipping secret with invalid key: $key" >&2; continue; }
  export "$key=$value"
done < <(jq -r '.[] | [.key, .value] | @tsv' <<<"$secrets_json")
unset secrets_json

# MQTT_PASSWORD_<NAME> becomes user <name> (lowercase, _ -> -) in Mosquitto.
# MQTT_PASSWORD_CORE -> core, MQTT_PASSWORD_BENCH_1 -> bench-1.
MQTT_USERS=""
while IFS= read -r var; do
  name=${var#MQTT_PASSWORD_}
  user=$(tr '[:upper:]_' '[:lower:]-' <<<"$name")
  MQTT_USERS+="${user}:${!var} "
done < <(compgen -e | grep '^MQTT_PASSWORD_' || true)
export MQTT_USERS="${MQTT_USERS% }"

# CAMERA_TOKEN_<NAME> becomes "<name>:<token>" pairs for the core.
CAMERA_TOKENS=""
while IFS= read -r var; do
  name=${var#CAMERA_TOKEN_}
  node=$(tr '[:upper:]_' '[:lower:]-' <<<"$name")
  CAMERA_TOKENS+="${node}:${!var} "
done < <(compgen -e | grep '^CAMERA_TOKEN_' || true)
export CAMERA_TOKENS="${CAMERA_TOKENS% }"

# ntfy: phone user (bcrypt hash) and core user, plus the core access token.
: "${NTFY_PHONE_PASSWORD_HASH:?missing secret NTFY_PHONE_PASSWORD_HASH}"
: "${NTFY_CORE_PASSWORD_HASH:?missing secret NTFY_CORE_PASSWORD_HASH}"
: "${NTFY_CORE_TOKEN:?missing secret NTFY_CORE_TOKEN}"
export NTFY_AUTH_USERS="phone:${NTFY_PHONE_PASSWORD_HASH}:user,core:${NTFY_CORE_PASSWORD_HASH}:user"
export NTFY_AUTH_TOKENS="core:${NTFY_CORE_TOKEN}:greenhouse-core"

: "${NTFY_BASE_URL:?missing secret or variable NTFY_BASE_URL}"
: "${CORE_PUBLIC_BASE_URL:?missing secret or variable CORE_PUBLIC_BASE_URL}"

unset BWS_ACCESS_TOKEN

if [ "${1:-}" = "--no-build" ]; then
  exec docker compose up -d --no-build
fi
exec docker compose up -d --build

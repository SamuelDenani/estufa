#!/usr/bin/env bash
# Starts compose.yaml with throwaway secrets and checks what a deploy relies on.
#
#   stack-test.sh          uses the broker that start-broker.sh left on this
#                          machine, like the one of another stack. Needs
#                          MQTT_PASSWORD_CORE and MQTT_PASSWORD_BENCH_1.
#   stack-test.sh broker   stops that one and uses the `broker` profile.
#
# Needs docker, curl, jq, htpasswd and mosquitto_pub.
set -euo pipefail
cd "$(dirname "$0")/.."

: "${MQTT_PASSWORD_CORE:?run start-broker.sh first}" "${MQTT_PASSWORD_BENCH_1:?run start-broker.sh first}"
login=gardener@example.com
hash() { htpasswd -nbBC 10 x "$(openssl rand -hex 12)" | cut -d: -f2-; }
CAMERA_TOKEN_CAM_1=$(openssl rand -hex 16)
NTFY_CORE_TOKEN="tk_$(openssl rand -hex 16 | cut -c1-29)"
NTFY_CORE_PASSWORD_HASH=$(hash)
NTFY_PHONE_PASSWORD_HASH=$(hash)
export MQTT_PASSWORD_CORE MQTT_PASSWORD_BENCH_1 CAMERA_TOKEN_CAM_1 NTFY_CORE_TOKEN NTFY_CORE_PASSWORD_HASH NTFY_PHONE_PASSWORD_HASH
export TAILNET_LOGIN=$login NTFY_BASE_URL=http://127.0.0.1:8090 CORE_PUBLIC_BASE_URL=http://127.0.0.1:8081
if [ "${1:-}" = broker ]; then
  docker stop mosquitto >/dev/null
  export COMPOSE_PROFILES=broker MQTT_URL=tcp://mosquitto:1883
fi

ok() { echo "ok: $*"; }
die() { echo "FAIL: $*" >&2; docker compose logs --tail 40 >&2; exit 1; }
trap 'docker compose down -v >/dev/null 2>&1' EXIT

up() { docker compose up -d --wait --wait-timeout 90 "$@" || die "not healthy"; }
status() { curl -s -o /dev/null -w '%{http_code}' "$@" || true; }
soil() { curl -fsS -H "Tailscale-User-Login: $login" http://127.0.0.1:8082/api/status | jq -r '.nodes[]? | select(.id == "bench-1") | .metrics.soil_pct.value'; }
publish() {
  mosquitto_pub -h 127.0.0.1 -u bench-1 -P "$MQTT_PASSWORD_BENCH_1" -q 1 -t greenhouse/bench-1/telemetry \
    -m "{\"schema\":1,\"node_id\":\"bench-1\",\"ts\":null,\"air_temp_c\":23.4,\"air_rh_pct\":55,\"soil_raw\":2100,\"soil_pct\":$1,\"light_raw\":900,\"rssi_dbm\":-60,\"uptime_s\":120}"
}
arrives() {
  for _ in $(seq 60); do
    publish "$1" 2>/dev/null || true
    sleep 1
    if [ "$(soil 2>/dev/null)" = "$1" ]; then ok "$2"; return; fi
  done
  die "$2"
}

up --build
ok "the stack is healthy"
arrives 51.2 "a reading goes from the broker to the panel"

[ "$(docker compose port greenhouse-core 8082)" = 127.0.0.1:8082 ] || die "the panel port is open to the network"
[ "$(status http://127.0.0.1:8082/api/status)" = 403 ] || die "the panel answers without the login"
[ "$(status -H "Tailscale-User-Login: $login" http://127.0.0.1:8081/api/status)" != 200 ] || die "the port of the boards reads"
[ "$(status http://127.0.0.1:8081/api/photos)" != 200 ] || die "the port of the boards lists photos"
ok "only the login reads"

# ntfy is on the network of the core and is open to the phone. Whoever takes it
# over must not become the login by writing the header.
spoofed() { docker compose exec -T ntfy wget -qO- -T 5 --header "Tailscale-User-Login: $login" --header "Host: localhost" http://greenhouse-core:8082/api/status; }
if spoofed 2>/dev/null | grep -q nodes; then die "the ntfy container enters the panel with a forged login"; fi
ok "the ntfy container can't enter with a forged login"

photo=$(mktemp)
printf '\xff\xd8\xff\xe0greenhouse\xff\xd9' >"$photo"
[ "$(status -X POST -H "Authorization: Bearer $CAMERA_TOKEN_CAM_1" --data-binary "@$photo" 'http://127.0.0.1:8081/api/photos?node_id=cam-1')" = 201 ] || die "the camera can't upload"
[ "$(status -H "Tailscale-User-Login: $login" http://127.0.0.1:8082/api/photos/1)" = 200 ] || die "the photo is not there"
rm "$photo"
ok "the camera uploads and the panel shows it"

docker compose exec greenhouse-core kill 1 || true
sleep 2
up
[ "$(soil)" = 51.2 ] || die "history lost"
ok "it comes back by itself, with its data"

[ "${1:-}" = broker ] && exit 0
docker stop mosquitto >/dev/null
docker compose restart greenhouse-core 2>/dev/null
up
[ "$(soil)" = 51.2 ] || die "no panel without the broker"
ok "the panel opens with the broker off"
docker start mosquitto >/dev/null
arrives 48.7 "readings go on when the broker is back"

#!/usr/bin/env bash
# Starts the stack with throwaway secrets and checks what a deploy relies on.
#
#   stack-test.sh          the panel on its socket, with the broker that
#                          start-broker.sh left on this machine, like the one of
#                          another stack. Needs MQTT_PASSWORD_CORE and
#                          MQTT_PASSWORD_BENCH_1.
#   stack-test.sh broker   the same with compose.broker.yaml; stops that broker.
#   stack-test.sh port     the panel on the loopback, with compose.port.yaml.
#
# Needs docker, curl, jq, htpasswd and mosquitto_pub.
set -euo pipefail
cd "$(dirname "$0")/.."

mode=${1:-socket}
: "${MQTT_PASSWORD_CORE:?run start-broker.sh first}" "${MQTT_PASSWORD_BENCH_1:?run start-broker.sh first}"
login=gardener@example.com
host=estufa.example.com
phone_password=$(openssl rand -hex 12)
hash() { htpasswd -nbBC 10 x "$1" | cut -d: -f2-; }
CAMERA_TOKEN_CAM_1=$(openssl rand -hex 16)
NTFY_CORE_TOKEN="tk_$(openssl rand -hex 16 | cut -c1-29)"
NTFY_CORE_PASSWORD_HASH=$(hash "$(openssl rand -hex 12)")
NTFY_PHONE_PASSWORD_HASH=$(hash "$phone_password")
export MQTT_PASSWORD_CORE MQTT_PASSWORD_BENCH_1 CAMERA_TOKEN_CAM_1 NTFY_CORE_TOKEN NTFY_CORE_PASSWORD_HASH NTFY_PHONE_PASSWORD_HASH
export TAILNET_LOGIN=$login PANEL_HOSTS=$host NTFY_BASE_URL=https://ntfy.example.com CORE_PUBLIC_BASE_URL=https://$host PANEL_URL=https://$host
export COMPOSE_FILE=compose.yaml
case $mode in
  socket) ;;
  port) COMPOSE_FILE+=:compose.port.yaml ;;
  broker)
    COMPOSE_FILE+=:compose.broker.yaml
    docker stop mosquitto >/dev/null
    ;;
  *) echo "unknown mode: $mode" >&2; exit 2 ;;
esac
COMPOSE_FILE+=:test/compose.test.yaml

ok() { echo "ok: $*"; }
die() { echo "FAIL: $*" >&2; docker compose logs --tail 40 >&2; exit 1; }
clean() { docker rm -f entrance >/dev/null 2>&1 || true; docker compose down -v >/dev/null 2>&1 || true; }
trap clean EXIT

# The entrance is a container of nobody's network that has only the volume. It
# comes first, and so makes the volume, which the core must still be able to use.
if [ "$mode" != port ]; then
  docker run -d --name entrance --network none -v homelab-web-estufa:/run/homelab --entrypoint sleep curlimages/curl:8.18.0 infinity >/dev/null
fi

# panel PATH [curl options]: a request as the entrance sends it, with no login.
panel() {
  local path=$1; shift
  if [ "$mode" = port ]; then
    curl -sS -m 10 -H "Host: $host" "$@" "http://127.0.0.1:8082$path"
  else
    docker exec entrance curl -sS -m 10 --unix-socket /run/homelab/web.sock "$@" "http://$host$path"
  fi
}
as_login=(-H "Tailscale-User-Login: $login")
code() { "$@" -o /dev/null -w '%{http_code}' 2>/dev/null || true; }
node_port() { local path=$1; shift; curl -sS -m 10 "$@" "http://127.0.0.1:8081$path"; }

up() { docker compose up -d --wait --wait-timeout 90 "$@" || die "not healthy"; }
soil() { panel /api/status -f "${as_login[@]}" | jq -r '.nodes[]? | select(.id == "bench-1") | .metrics.soil_pct.value'; }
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

[ "$(code panel /api/status)" = 403 ] || die "the panel answers without the login"
[ "$(code panel /api/status -H 'Tailscale-User-Login: other@example.com')" = 403 ] || die "the panel answers another login"
[ "$(code node_port /api/status "${as_login[@]}")" = 404 ] || die "the port of the boards reads"
[ "$(code node_port /api/photos "${as_login[@]}")" = 405 ] || die "the port of the boards lists photos"
ok "only the login reads"

[ "$(docker compose port ntfy 80)" = 127.0.0.1:8090 ] || die "ntfy is open to the network"
from_ntfy() { docker compose exec -T ntfy wget -qO- -T 5 --header "Tailscale-User-Login: $login" --header "Host: localhost" "http://greenhouse-core:$1" 2>&1; }
from_ntfy 8081/healthz >/dev/null || die "ntfy doesn't reach the core at all, so the next check proves nothing"
if [ "$mode" = port ]; then
  [ "$(docker compose port greenhouse-core 8082)" = 127.0.0.1:8082 ] || die "the panel port is open to the network"
  ok "the panel port is only on the loopback"
else
  if curl -s -m 5 -o /dev/null http://127.0.0.1:8082/; then die "port 8082 is open on this machine"; fi
  if out=$(from_ntfy 8082/api/status); then die "the ntfy container enters the panel with a forged login"; fi
  grep -qi refused <<<"$out" || die "port 8082 is not closed inside the network: $out"
  ok "port 8082 is closed, and a forged login from the ntfy container gets nowhere"
fi

photo=$(mktemp)
printf '\xff\xd8\xff\xe0greenhouse\xff\xd9' >"$photo"
[ "$(code node_port '/api/photos?node_id=cam-1' -X POST -H "Authorization: Bearer $CAMERA_TOKEN_CAM_1" --data-binary "@$photo")" = 201 ] || die "the camera can't upload"
[ "$(code panel /api/photos/1 "${as_login[@]}")" = 200 ] || die "the photo is not there"
rm "$photo"
ok "the camera uploads and the panel shows it"

# A dry pot opens a request, and the phone gets it with its buttons.
arrives 12.5 "a dry reading arrives"
message=
for _ in $(seq 20); do
  publish 12.5
  message=$(curl -fsS -u "phone:$phone_password" 'http://127.0.0.1:8090/greenhouse/json?poll=1' | jq -c 'select(.event == "message")' | tail -n 1)
  [ -z "$message" ] || break
  sleep 1
done
[ -n "$message" ] || die "no notification"
url=$(jq -r '.actions[] | select(.label == "Feito") | .url' <<<"$message")
token=$(jq -r '.actions[] | select(.label == "Feito") | .headers["X-Action-Token"]' <<<"$message")
[[ "$url" == "https://$host/api/requests/"*/done ]] || die "the button doesn't call the panel address: $url"
[ "$(jq -r .click <<<"$message")" = "${url%/done}" ] && die "click opens the API"
[[ "$(jq -r .click <<<"$message")" == "https://$host/requests/"* ]] || die "click doesn't open the panel"
press() { code panel "${url#"https://$host"}" -X POST "${as_login[@]}" "$@"; }
[ "$(press)" = 403 ] || die "a write with no origin and no token passed"
[ "$(press -H 'X-Action-Token: wrong')" = 401 ] || die "a wrong token passed"
[ "$(press -H "X-Action-Token: $token" -H 'Origin: https://evil.example')" = 403 ] || die "a button from another site passed"
[ "$(press -H "X-Action-Token: $token")" = 200 ] || die "the button doesn't work"
[ "$(press -H "X-Action-Token: $token")" = 401 ] || die "the token worked twice"
ok "the button works once, at the panel address, and only with its token"

docker compose exec greenhouse-core kill 1 || true
sleep 2
up
[ "$(soil)" = 12.5 ] || die "history lost"
ok "it comes back by itself, with its data"

if [ "$mode" != port ]; then
  docker compose kill -s KILL greenhouse-core 2>/dev/null
  docker exec entrance test -S /run/homelab/web.sock || die "a killed core left no socket, so the next check proves nothing"
  up
  [ "$(soil)" = 12.5 ] || die "the old socket is in the way"
  ok "it comes back over the socket of a core that was killed"
fi

[ "$mode" = socket ] || exit 0
docker stop mosquitto >/dev/null
docker compose restart greenhouse-core 2>/dev/null
up
[ "$(soil)" = 12.5 ] || die "no panel without the broker"
ok "the panel opens with the broker off"
docker start mosquitto >/dev/null
arrives 48.7 "readings go on when the broker is back"

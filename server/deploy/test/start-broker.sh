#!/usr/bin/env bash
# Starts Mosquitto with the deploy config for tests. Generates throwaway
# passwords for greenhouse-core and bench-1 and prints them as KEY=value lines.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../../.." && pwd)
core_pw=$(openssl rand -hex 16)
node_pw=$(openssl rand -hex 16)

docker run -d --name mosquitto -p 1883:1883 \
  -e MQTT_USERS="greenhouse-core:$core_pw bench-1:$node_pw" \
  -v "$repo/server/deploy/mosquitto/mosquitto.conf:/mosquitto/config/mosquitto.conf:ro" \
  -v "$repo/server/deploy/mosquitto/acl:/mosquitto/config/acl:ro" \
  -v "$repo/server/deploy/mosquitto/entrypoint.sh:/mosquitto/config/entrypoint.sh:ro" \
  --tmpfs /run/mosquitto:mode=0700 \
  --entrypoint /bin/sh eclipse-mosquitto:2.0.22 /mosquitto/config/entrypoint.sh >/dev/null

for _ in $(seq 1 30); do
  if docker exec mosquitto mosquitto_pub -h 127.0.0.1 -u greenhouse-core -P "$core_pw" -t greenhouse/ping -m up -q 1 2>/dev/null; then
    echo "MQTT_PASSWORD_CORE=$core_pw"
    echo "MQTT_PASSWORD_BENCH_1=$node_pw"
    exit 0
  fi
  sleep 1
done
docker logs mosquitto >&2
exit 1

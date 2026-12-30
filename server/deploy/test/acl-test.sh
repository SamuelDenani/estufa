#!/usr/bin/env bash
# Checks the Mosquitto setup from compose.yaml: anonymous login is refused and
# a node can only publish to its own topics. Runs in CI and against the real one.
#   MQTT_HOST (default 127.0.0.1), MQTT_PASSWORD_CORE, MQTT_PASSWORD_BENCH_1
set -euo pipefail

host=${MQTT_HOST:-127.0.0.1}
core_pw=${MQTT_PASSWORD_CORE:?}
node_pw=${MQTT_PASSWORD_BENCH_1:?}
fail=0

check() {
  if "$@"; then echo "ok: $label"; else echo "FAIL: $label" >&2; fail=1; fi
}

label="anonymous connection is refused"
check bash -c "! mosquitto_pub -h $host -t greenhouse/x/telemetry -m hi -q 1 2>/dev/null"

label="wrong password is refused"
check bash -c "! mosquitto_pub -h $host -u bench-1 -P wrong -t greenhouse/bench-1/telemetry -m hi -q 1 2>/dev/null"

out=$(mktemp)
mosquitto_sub -h "$host" -u greenhouse-core -P "$core_pw" -t 'greenhouse/#' -v -W 6 >"$out" 2>/dev/null &
sub=$!
sleep 1
mosquitto_pub -h "$host" -u bench-1 -P "$node_pw" -q 1 -t greenhouse/bench-1/telemetry -m own-topic
mosquitto_pub -h "$host" -u bench-1 -P "$node_pw" -q 1 -t greenhouse/bench-2/telemetry -m other-node || true
mosquitto_pub -h "$host" -u bench-1 -P "$node_pw" -q 1 -t greenhouse/bench-1/cmd -m own-cmd || true
mosquitto_pub -h "$host" -u greenhouse-core -P "$core_pw" -q 1 -t greenhouse/bench-1/cmd -m core-cmd
wait "$sub" || true

label="node publishes to its own telemetry"
check grep -q "^greenhouse/bench-1/telemetry own-topic$" "$out"
label="node cannot publish to another node's topic"
check bash -c "! grep -q other-node $out"
label="node cannot publish commands to itself"
check bash -c "! grep -q own-cmd $out"
label="core can publish commands"
check grep -q "^greenhouse/bench-1/cmd core-cmd$" "$out"
rm -f "$out"

exit $fail

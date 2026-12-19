# greenhouse-core

One Go service on the Pi: subscribes to MQTT, validates, stores in SQLite,
runs the rules, opens requests and serves a small HTTP API.

## Settings (environment)

| Variable | Default | What |
|---|---|---|
| `MQTT_URL` | required | e.g. `tcp://mosquitto:1883` |
| `MQTT_USERNAME` | `core` | |
| `MQTT_PASSWORD` | required | from Bitwarden Secrets Manager via `up.sh` |
| `DB_PATH` | `greenhouse.db` | SQLite file, WAL mode |
| `HTTP_ADDR` | `:8081` | |

## Data

- `nodes(id, last_seen, status)`: `last_seen` is the arrival time of the last
  message; `status` is `online` or `offline` from the status topic.
- `readings(node_id, ts, metric, value)`: one row per metric per message. A
  `null` field in the payload stores nothing for that metric.
- `readings_hourly(node_id, hour, metric, count, sum, min, max)`: raw readings
  older than 30 days are folded here once a day and deleted.

Invalid payloads (bad JSON, wrong schema, `node_id` not matching the topic,
wrong types, unknown fields) are logged with the reason and not stored. A
value outside physical limits (for example 250 °C) drops only that metric.

## API

- `GET /api/status`: every node with `status`, `last_seen` and the latest
  value of each metric.
- `GET /healthz`

## Tests

```sh
go test ./...
# with a broker (CI does this with the deploy config):
MQTT_TEST_URL=tcp://127.0.0.1:1883 MQTT_PASSWORD_CORE=... MQTT_PASSWORD_BENCH_1=... go test ./...
```

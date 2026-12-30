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
| `API_TOKEN` | required | bearer token for reads and writes (`CORE_API_TOKEN` in bws) |
| `RULES_PATH` | built-in `rules.yaml` | path to another rules file |
| `NTFY_URL` | empty (off) | e.g. `http://ntfy:80` |
| `NTFY_TOPIC` | `greenhouse` | |
| `NTFY_TOKEN` | required with `NTFY_URL` | core access token in ntfy (`NTFY_CORE_TOKEN` in bws) |
| `PUBLIC_BASE_URL` | required with `NTFY_URL` | core address as the phone sees it, for the buttons |
| `PHOTOS_DIR` | `photos` | where camera photos are written |
| `CAMERA_TOKENS` | empty | `cam-1:<token> cam-2:<token>`, built by `up.sh` from `CAMERA_TOKEN_<NODE>` |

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

## Rules and requests

`rules.yaml` lists the rules. Range rules (soil dry or wet, air hot or cold,
air dry or humid) take their limit from the plant profile of the pot; the file
only sets the hysteresis, how long the value must stay out of range (`for`)
and the text in Portuguese. `node_silent` opens a request when a node sends
nothing for 10 minutes.

- Each node gets a pot with the `generic` profile the first time it is seen.
- At most one open request per rule and node.
- Back in range (past the limit plus the hysteresis) closes the request as
  `done` by itself.
- `done` from the phone restarts the `for` timer; `dismissed` stays quiet
  until the value goes back in range.

Tables: `plant_profiles`, `pots(id, node_id, profile_id)`,
`requests(id, rule, node_id, opened_at, closed_at, state, text)` and
`rule_state` (when each rule went out of range).

## API

Every call needs `Authorization: Bearer $CORE_API_TOKEN`, reads included. The
exceptions are `GET /healthz`, the photo upload, which takes the token of its
camera, and the phone buttons, which take a one-time token.

- `GET /api/requests?state=open` (also `done`, `dismissed` or no filter)
- `POST /api/requests/{id}/done`, `POST /api/requests/{id}/dismiss`: also
  accept the one-time button token in `X-Action-Token` (one per request,
  single use, 7 days, stored only as SHA-256)
- `GET /api/pots`, `PUT /api/pots/{id}/profile` with `{"profile_id":"generic"}`
- `GET /api/profiles`
- `POST /api/photos?node_id=cam-1&ts=<epoch s>`: raw JPEG body,
  `Authorization: Bearer <camera token>`, up to 2 MB
- `GET /api/photos?node_id=cam-1&before=<photo id>&limit=100`, newest first;
  `GET /api/photos/{id}`
- `GET /api/readings?node_id=bench-1&metric=soil_pct&from=&to=` (epoch
  seconds; the default is the last 24 h, and `from=0` is since the first
  reading): at most 400 points with `avg`, `min` and `max`. The bucket size
  (`step_s`) grows with the range, and older days come from `readings_hourly`.
- `GET /api/events`: server-sent events `reading`, `node`, `request` and
  `photo`, sent after the commit, plus `ready` on connect. It keeps no history:
  read the state again after each reconnect.

Photos older than 30 days are deleted by the same daily job that folds the
readings.

- `GET /api/status`: every node with `status`, `last_seen` and the latest
  value of each metric.
- `GET /healthz`

## Tests

```sh
go test ./...
# with a broker (CI does this with the deploy config):
MQTT_TEST_URL=tcp://127.0.0.1:1883 MQTT_PASSWORD_CORE=... MQTT_PASSWORD_BENCH_1=... go test ./...
```

# greenhouse-core

One Go service: subscribes to MQTT, validates, stores in SQLite,
runs the rules, opens requests and serves a small HTTP API.

## Settings (environment)

| Variable | Default | What |
|---|---|---|
| `MQTT_URL` | required | e.g. `tcp://mosquitto:1883` |
| `MQTT_USERNAME` | `greenhouse-core` | |
| `MQTT_PASSWORD` | required | from Bitwarden Secrets Manager via `up.sh` |
| `DB_PATH` | `greenhouse.db` | SQLite file, WAL mode |
| `HTTP_ADDR` | `:8081` | for the boards and the phone buttons |
| `PANEL_ADDR` | `:8082` | for the panel; publish it on the loopback only, and know that containers of the same network reach it |
| `PANEL_SOCKET` | empty | unix socket for the panel; with it the port doesn't open |
| `TAILNET_LOGIN` | empty (refuses everyone) | the one tailnet login the panel accepts |
| `PANEL_HOSTS` | empty | names the panel answers to, separated by commas; `*.ts.net` and the loopback always work |
| `RULES_PATH` | built-in `rules.yaml` | path to another rules file |
| `NTFY_URL` | empty (off) | e.g. `http://ntfy:80` |
| `NTFY_TOPIC` | `greenhouse` | |
| `NTFY_TOKEN` | required with `NTFY_URL` | core access token in ntfy (`NTFY_CORE_TOKEN` in bws) |
| `PUBLIC_BASE_URL` | required with `NTFY_URL` | address the phone buttons call: the panel, or the core on port 8081 |
| `PANEL_URL` | empty | where the panel opens on the phone; a tap on a notification opens the request there |
| `PHOTOS_DIR` | `photos` | where camera photos are written |
| `CAMERA_TOKENS` | empty | `cam-1:<token> cam-2:<token>`, one pair per camera, from `compose.yaml`; a camera with no token is left out |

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

## The panel

`web/static` is the panel: HTML, CSS and JavaScript modules built into the
binary. The drawing is the reading: the soil darkens up to where the water is,
the glass fogs with the humidity and the light of the scene is the light
sensor (`js/scene.js`).

- It installs as a PWA and opens with no network, with the last answer of each
  read and the time it is from (`js/api.js`). Photos already seen are kept too.
- Feito and Ignorar change the screen only after the core answered. Offline
  they are refused; there is no queue.
- A reading older than 10 minutes says when it is from.
- Every file under `static` goes into the offline copy, and any change makes a
  new version of it. Nothing to bump by hand.

`go run ./cmd/demo -scenario thirsty` (or `fine`, `silent`, `two`, `empty`)
opens it on a simulated greenhouse. The demo has no login and listens on the
loopback only.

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

Two ports, because two kinds of client talk to the core.

**Boards and phone buttons (`HTTP_ADDR`)**, open on the local network. It never
reads anything back:

- `GET /healthz`
- `POST /api/photos?node_id=cam-1&ts=<epoch s>`: raw JPEG body,
  `Authorization: Bearer <camera token>`, up to 2 MB
- `POST /api/requests/{id}/done`, `POST /api/requests/{id}/dismiss` with the
  one-time button token in `X-Action-Token` (one per request, single use, 7
  days, stored only as SHA-256)

**Panel (`PANEL_SOCKET` or `PANEL_ADDR`)**, behind the HTTPS entrance of the tailnet, which sets
`Tailscale-User-Login` on what it forwards. Every request needs that header
equal to `TAILNET_LOGIN`. Names out of `PANEL_HOSTS`, other pages and writes
without the panel's own `Origin` are refused. The one exception is a phone
button, which has no `Origin` and must have a good `X-Action-Token`.

- `GET /api/requests?state=open` (also `done`, `dismissed` or no filter)
- `POST /api/requests/{id}/done`, `POST /api/requests/{id}/dismiss`
- `GET /api/pots`, `PUT /api/pots/{id}/profile` with `{"profile_id":"generic"}`
- `GET /api/profiles`
- `GET /api/photos?node_id=cam-1&before=<photo id>&limit=100`, newest first;
  `GET /api/photos/{id}` is the picture and `GET /api/photos/{id}/about` says
  when it was taken and which come before and after it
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

## Tests

```sh
go test ./...
# with a broker (CI does this with the deploy config):
MQTT_TEST_URL=tcp://127.0.0.1:1883 MQTT_PASSWORD_CORE=... MQTT_PASSWORD_BENCH_1=... go test ./...
```

# estufa

Automated greenhouse with a closed water loop. The system measures air and soil,
keeps history on a small server at home and asks for things on the phone when something
leaves its range. Design and decisions: RFC in issue #1.

| Folder | What it is |
|---|---|
| `firmware/sensor-node` | ESP32 that reads air and soil and publishes over MQTT (PlatformIO, Arduino) |
| `firmware/camera-node` | ESP32-CAM that takes one photo per hour and uploads it to the core |
| `server/core` | `greenhouse-core` in Go: MQTT ingest, SQLite, rules, requests, HTTP API and the panel (`web/`, a PWA with no build step) |
| `server/panel-test` | The panel in a real browser, against a simulated greenhouse |
| `server/deploy` | Docker Compose stack: core, ntfy and, when there is none yet, an MQTT broker |
| `docs/` | Hardware wiring, calibration, phone setup |

No secrets in this repo. Node credentials are entered through a configuration
portal and stored in the chip NVS. Server secrets come from Bitwarden Secrets Manager
at startup.

## Local checks

```sh
# firmware
cd firmware/sensor-node && pio run -e esp32dev && pio test -e native
cd firmware/camera-node && pio run -e esp32cam
# core
cd server/core && go test ./...
# panel, with made up readings and photos: http://127.0.0.1:8090
cd server/core && go run ./cmd/demo
# panel in a browser
go build -C server/core -o /tmp/greenhouse-demo ./cmd/demo
cd server/panel-test && npm ci && DEMO=/tmp/greenhouse-demo npm test
```

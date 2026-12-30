# Deploy on the Pi 3

Three containers: `mosquitto` (MQTT broker), `ntfy` (phone notifications) and
`greenhouse-core`. Nothing is exposed to the internet: the ports listen on the
local network and on Tailscale only. Do not forward them on the router.

| Service | Port | Who talks to it |
|---|---|---|
| mosquitto | 1883 | ESP32 nodes, core |
| ntfy | 8090 | phone (ntfy app over Tailscale), core |
| greenhouse-core | 8081 | camera-node, phone buttons; reads nothing back |
| panel | 8082, this machine only | you, through the HTTPS entrance of the tailnet |

## Secrets

All secrets live in Bitwarden Secrets Manager, in one project (for example
`estufa`). `up.sh` reads them with `bws` into its own environment and hands them
to `docker compose`. It never writes a secret file. Mosquitto builds its
password file and ntfy its user database inside a tmpfs (memory) at every
start.

Note: Docker keeps each container environment in its own state under
`/var/lib/docker` (root only). That is Docker, not this repo, and it is the
same for any env-based setup.

| Secret key | What it is | How to make it |
|---|---|---|
| `MQTT_PASSWORD_CORE` | MQTT password of the core | `openssl rand -hex 24` |
| `MQTT_PASSWORD_BENCH_1` | MQTT password of node `bench-1` (one per node: `MQTT_PASSWORD_<NODE_ID>`, uppercase, `-` as `_`) | `openssl rand -hex 24` |
| `NTFY_CORE_TOKEN` | ntfy access token the core uses to publish | `docker run --rm binwiederhier/ntfy:v2.38.4 token generate` |
| `NTFY_CORE_PASSWORD_HASH` | bcrypt hash for the ntfy `core` user (the token is what the core uses; the password is never used) | `docker run --rm -it binwiederhier/ntfy:v2.38.4 user hash` |
| `NTFY_PHONE_PASSWORD_HASH` | bcrypt hash of the password the phone uses | same command; keep the plain password in your password manager |
| `CAMERA_TOKEN_CAM_1` | upload token of camera node `cam-1` (one per camera) | `openssl rand -hex 24` |
| `NTFY_BASE_URL` | ntfy address the phone uses, e.g. `http://pi.tailnet-name.ts.net:8090` | not secret, but kept here so the Pi has one source |
| `CORE_PUBLIC_BASE_URL` | core address the phone buttons call, e.g. `http://pi.tailnet-name.ts.net:8081` | same |

`TAILNET_LOGIN` (your tailnet login) and `PANEL_HOSTS` (the name the panel opens
at) are settings, not secrets. Without the first, the panel refuses everyone.

Create a machine account in Secrets Manager with read access to that project
and keep its access token in your password manager. `up.sh` asks for it if
`BWS_ACCESS_TOKEN` is not set.

## First start on a clean Pi

1. Install Docker (with the compose plugin), `jq` and `bws`
   (Bitwarden Secrets Manager CLI, arm64 build from Bitwarden releases).
2. Clone this repo on the Pi.
3. Build the core image on the Mac and send it to the Pi (the Pi 3 is slow to
   compile Go with SQLite):

   ```sh
   cd server/core
   docker buildx build --platform linux/arm64 -t estufa-core:local --load .
   docker save estufa-core:local | ssh pi docker load
   ```

   Use `linux/arm/v7` if the Pi runs a 32-bit OS (`uname -m` prints `armv7l`).

4. On the Pi:

   ```sh
   cd server/deploy
   export BWS_PROJECT_ID=<project id>
   ./up.sh --no-build
   ```

   Without `--no-build` the Pi builds the core itself, which works but takes a
   while.

5. Check: `docker compose ps` shows three services `running`.

## Check the broker

```sh
# anonymous must fail
mosquitto_pub -h <pi> -t greenhouse/x/telemetry -m hi -q 1   # Connection Refused: not authorised

# same checks as CI, against the running broker
MQTT_HOST=<pi> MQTT_PASSWORD_CORE=... MQTT_PASSWORD_BENCH_1=... ./test/acl-test.sh
```

## Broker rules

- No anonymous access.
- The core (`core`) reads and writes everything under `greenhouse/`.
- A node logs in with its `node_id` and can only write
  `greenhouse/<node_id>/telemetry`, `status` and `ack`, and read
  `greenhouse/<node_id>/cmd`.

## Memory

Limits per container: mosquitto 64 MB, ntfy 96 MB, core 128 MB. The Pi 3 has
1 GB.

# Deploy

Two containers on any machine with Docker: `greenhouse-core`, which has the
panel in it, and `ntfy`, for phone notifications. There are two ways to open the
panel, and the MQTT broker is one that already runs or one that comes along:

| Files | When |
|---|---|
| `compose.yaml` | the machine has an HTTPS entrance that reaches the panel by a socket, and a broker |
| and `compose.port.yaml` | there is no such entrance; the panel goes on `127.0.0.1:8082` |
| and `compose.broker.yaml` | there is no broker yet |

The extra ones go in `COMPOSE_FILE`, in the shell or in `.env`:
`COMPOSE_FILE=compose.yaml:compose.port.yaml:compose.broker.yaml`.

Nothing is exposed to the internet. Do not forward these ports on the router.

| Service | Where | Who talks to it |
|---|---|---|
| greenhouse-core | port 8081 | camera-node; reads nothing back |
| panel | socket `web.sock` in the volume `homelab-web-estufa` | you and the phone buttons, through the HTTPS entrance |
| ntfy | port 8090, this machine only | phone (ntfy app) through the HTTPS entrance, core |
| mosquitto (`compose.broker.yaml`) | port 1883 | ESP32 nodes, core |

Every service has a health check and comes back by itself after a restart of
the machine. The core also starts with the broker off: the panel opens with the
history it has, and readings go on when the broker answers.

## Secrets

All of them live in Bitwarden Secrets Manager. `up.sh` reads them into its own
environment and hands them to `docker compose`; it writes no secret to disk. In
a project shared by several apps, put `ESTUFA__` in front of each name.

| Name | What it is | Where the value comes from |
|---|---|---|
| `MQTT_PASSWORD_CORE` | password of the user `greenhouse-core` in the broker | the same value the broker has; `openssl rand -hex 24` when new |
| `NTFY_CORE_TOKEN` | ntfy access token the core publishes with | `docker run --rm binwiederhier/ntfy:v2.38.4 token generate` |
| `NTFY_CORE_PASSWORD_HASH` | bcrypt hash for the ntfy user `core`, whose password nobody uses | `docker run --rm -it binwiederhier/ntfy:v2.38.4 user hash` |
| `NTFY_PHONE_PASSWORD_HASH` | bcrypt hash of the password the phone uses | same command; keep the plain password in your password manager |
| `CAMERA_TOKEN_CAM_1` (optional) | upload token of camera `cam-1` | `openssl rand -hex 24`; the same goes into the camera portal |
| `MQTT_PASSWORD_BENCH_1` (optional) | password of the node `bench-1`, only for `compose.broker.yaml` | `openssl rand -hex 24`; the same goes into the board portal |

Docker keeps each container environment in its own state under
`/var/lib/docker` (root only). That is Docker, not this repo, and it is the
same for any env-based setup.

Another camera or node is one more pair in `CAMERA_TOKENS` or `MQTT_USERS`, and
one more name under `optional_secrets`, in `compose.yaml`.

## Settings

Not secret, in the shell or in `.env` (copy `.env.example`).

| Name | What it is |
|---|---|
| `TAILNET_LOGIN` | the one tailnet login that opens the panel |
| `NTFY_BASE_URL` | where the phone reaches ntfy |
| `CORE_PUBLIC_BASE_URL` | the address of the panel, which the buttons of a notification call |
| `PANEL_HOSTS` | the name in that address; `*.ts.net` is always accepted |
| `PANEL_URL` (optional) | the address of the panel again; a tap on a notification opens its request |
| `MQTT_URL` (optional) | the broker, when it is not on port 1883 of this machine |

## The broker

`MQTT_URL` says where it is; without it, port 1883 of this machine. It needs one
user for the core and one per node, named after its `node_id`, and these lines
in its ACL:

```
user greenhouse-core
topic readwrite greenhouse/#

pattern write greenhouse/%u/telemetry
pattern write greenhouse/%u/status
pattern write greenhouse/%u/ack
pattern read greenhouse/%u/cmd
```

The pattern lines give a user only the topics under its own name, so they are
harmless to the other users of a shared broker. A broker without persistence is
fine: nodes publish every minute and say `online` when they connect.

`compose.broker.yaml` brings one along with that same ACL (`mosquitto/acl`).

## Start

Needs Docker with compose, `jq` and `bws` (Bitwarden Secrets Manager CLI), plus
a machine account in Secrets Manager with read access to the project.

```sh
cd server/deploy
cp .env.example .env    # then fill it in
export BWS_PROJECT_ID=<project id>
./up.sh
```

It asks for the machine account token when `BWS_ACCESS_TOKEN` is not set, builds
the core and returns when both services are healthy.

## Open the panel

The panel believes the header `Tailscale-User-Login`, which the HTTPS entrance
of the tailnet writes. So what matters is who can reach the panel.

**By socket (`compose.yaml`).** The panel has no port. It listens on
`/run/homelab/web.sock`, in the volume `homelab-web-estufa`, and whoever mounts
that volume is let in: mount it in the entrance and nowhere else. The entrance
must take away any `Tailscale-User-Login` that came with the request, write its
own, and keep the `Host`.

**By port (`compose.port.yaml`).** The panel is on `127.0.0.1:8082`. With
Tailscale on the machine:

```sh
tailscale serve --bg --https=<free port> http://127.0.0.1:8082
tailscale serve --bg --https=<other free port> http://127.0.0.1:8090
```

This way is weaker. The loopback keeps the local network out, but any container
of the same Docker network reaches the port, and any program of this machine
too, and can write the login header itself. Here that is ntfy: whoever takes it
over enters the panel.

The phone buttons call the panel address. They come with no `Origin`, which only
passes together with `X-Action-Token`, and that token works once, for its own
request.

## Coming from an older version

- **The broker left `compose.yaml`.** If you used the `broker` profile, put
  `compose.yaml:compose.broker.yaml` in `COMPOSE_FILE` before the next `up.sh`.
  It is the same volume, `estufa_mosquitto-data`, so nothing is lost. Without
  that file, `up.sh` doesn't stop the old broker and doesn't delete its volume:
  both stay until you remove them.
- **The panel left port 8082.** Without an entrance for the socket, add
  `compose.port.yaml`.
- **ntfy left the local network.** The phone needs an HTTPS address for it, in
  `NTFY_BASE_URL` and in the subscription of the app.
- **`CORE_PUBLIC_BASE_URL` is now the address of the panel.** Buttons of
  notifications sent before the change keep calling the old one, which still
  answers on port 8081.

## Checks

```sh
# the ACL, against the broker in use
MQTT_HOST=<broker> MQTT_PASSWORD_CORE=... MQTT_PASSWORD_BENCH_1=... ./test/acl-test.sh
```

`test/stack-test.sh` starts all of it with throwaway secrets, as CI does, in the
three forms. CI also runs `homelab check` on `compose.yaml` with a made up app
list that allows only port 8081 and the name of the volume.

# Deploy

Two containers on any machine with Docker: `greenhouse-core`, which has the
panel in it, and `ntfy`, for phone notifications. The MQTT broker is one that
already runs, usually in another stack of the same machine; the `broker`
profile brings one along when there is none.

Nothing is exposed to the internet. Do not forward these ports on the router.

| Service | Port | Who talks to it |
|---|---|---|
| greenhouse-core | 8081 | camera-node and the phone buttons; reads nothing back |
| panel | 8082, this machine only | you, through the HTTPS entrance of the tailnet |
| ntfy | 8090 | phone (ntfy app), core |
| mosquitto (profile `broker`) | 1883 | ESP32 nodes, core |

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
| `MQTT_PASSWORD_BENCH_1` (optional) | password of the node `bench-1`, only for the `broker` profile | `openssl rand -hex 24`; the same goes into the board portal |

Docker keeps each container environment in its own state under
`/var/lib/docker` (root only). That is Docker, not this repo, and it is the
same for any env-based setup.

Another camera or node is one more pair in `CAMERA_TOKENS` or `MQTT_USERS`, and
one more name under `optional_secrets`, in `compose.yaml`.

## Settings

Not secret, in the shell or in `.env` (copy `.env.example`). `TAILNET_LOGIN`,
`NTFY_BASE_URL` and `CORE_PUBLIC_BASE_URL` are required. `PANEL_URL` makes a tap
on a notification open its request in the panel, and `PANEL_HOSTS` is the name in
that address.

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

To bring a broker along, with that same ACL (`mosquitto/acl`):
`COMPOSE_PROFILES=broker` and `MQTT_URL=tcp://mosquitto:1883`.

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

The panel wants the login header that the HTTPS entrance of the tailnet adds,
and it is published on `127.0.0.1` for that reason. With Tailscale on the
machine:

```sh
tailscale serve --bg --https=<free port> http://127.0.0.1:8082
```

Never put another proxy in front of it that passes on a `Tailscale-User-Login`
sent by the client.

## Checks

```sh
# the ACL, against the broker in use
MQTT_HOST=<broker> MQTT_PASSWORD_CORE=... MQTT_PASSWORD_BENCH_1=... ./test/acl-test.sh
```

`test/stack-test.sh` starts all of it with throwaway secrets, as CI does.

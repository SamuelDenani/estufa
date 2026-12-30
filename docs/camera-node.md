# camera-node

ESP32-CAM (AI-Thinker, OV2640) that takes one JPEG (800x600) at the top of
every hour from 6h to 19h (São Paulo time) and uploads it to the core. Photo
review by AI comes in phase 5.

## Flash

Power from a 5 V supply of 2 A or more (see `docs/hardware/phase-1.md`).

```sh
cd firmware/camera-node
pio run -e esp32cam -t upload     # with the ESP32-CAM-MB, or IO0 to GND on a USB-serial
pio device monitor
```

## Configure

On first boot the board opens the Wi-Fi network `estufa-cam-XXXX`. Join it and
fill:

- Wi-Fi network and password.
- `node_id`: for example `cam-1`.
- `core_url`: `http://<server address>:8081`.
- `token`: the value of `CAMERA_TOKEN_CAM_1` in Bitwarden Secrets Manager
  (one per camera, see `server/deploy/README.md`). Empty later keeps it.
- `deep_sleep`: 1 to sleep between photos (default), 0 to stay awake with the
  camera powered down. Use 0 if waking from deep sleep turns out unstable on
  your board or supply.

Everything is stored in NVS. The portal opens again by itself if the core
refuses the token three times in a row. To start over, erase the flash:
`pio run -e esp32cam -t erase`.

## On the server

Photos land in the `core-photos` volume as
`<node_id>/<yyyy>/<mm>/<dd>/<node_id>-<yyyymmdd>T<hhmmss>Z.jpg` and in the
`photos` table. They are deleted after 30 days.

Reading them takes the panel port, on the machine the core runs on:

- `GET /api/photos?node_id=cam-1`: newest 100.
- `GET /api/photos/{id}`: the JPEG.

## Check it works

Leave it on for 24 h, then:

```sh
curl -s -H "Tailscale-User-Login: $TAILNET_LOGIN" 'http://127.0.0.1:8082/api/photos?node_id=cam-1' | jq '.photos | length'   # 14 per day
```

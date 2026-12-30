# sensor-node

ESP32 that reads air (DHT22 or DHT11), soil and light every 60 s and publishes
to the core over MQTT. Wiring: `docs/hardware/phase-1.md`.

## Flash

```sh
cd firmware/sensor-node
pio run -e esp32dev -t upload
pio device monitor
```

## Configure (first boot, or BOOT held 5 s)

1. The node opens a Wi-Fi network named `estufa-XXXX` and the on-board LED
   turns on. Join it from the phone; the portal opens (or go to 192.168.4.1).
2. Pick the home Wi-Fi and type its password.
3. Fill the node fields:
   - `node_id`: for example `bench-1`. It is also the MQTT user.
   - `mqtt_host`: the broker address on the local network.
   - `mqtt_port`: 1883.
   - `mqtt_user`: leave empty to use the node id.
   - `mqtt_pass`: the node password from Bitwarden Secrets Manager
     (`MQTT_PASSWORD_<NODE_ID>`, see `server/deploy/README.md`). Leaving it
     empty later keeps the stored one.
   - `dht_type`: 22 or 11.
   - `has_light`: 1 if the LDR is wired, 0 otherwise.
4. Save. Everything is stored in the chip NVS, nothing in the firmware.

The portal closes by itself after 5 minutes and the node restarts.

## Topics

| Topic | Direction | Content |
|---|---|---|
| `greenhouse/<node_id>/telemetry` | node to core, QoS 1 | JSON below, every 60 s |
| `greenhouse/<node_id>/status` | node to core, retained | `online` on connect, `offline` as last will |
| `greenhouse/<node_id>/cmd` | core to node, QoS 1 | commands, see `docs/soil-calibration.md` |
| `greenhouse/<node_id>/ack` | node to core, QoS 1 | answer to each command |

```json
{"schema":1,"node_id":"bench-1","ts":1766150000,"air_temp_c":24.1,"air_rh_pct":61.0,
 "soil_raw":2310,"soil_pct":42.5,"light_raw":1800,"rssi_dbm":-63,"uptime_s":3600}
```

- `ts` is `null` until NTP syncs; the core then uses the arrival time.
- A failed DHT read sends `null` for that field and the rest still goes out.
- `light_raw` is `null` when `has_light` is 0.

## Check it works

```sh
mosquitto_sub -h <broker> -u greenhouse-core -P "$MQTT_PASSWORD_CORE" -t 'greenhouse/#' -v
```

You should see `greenhouse/bench-1/status online` and one telemetry message per
minute. Pull the power and the status turns `offline` after the keepalive.

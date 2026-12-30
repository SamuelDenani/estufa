# Soil probe calibration

The ESP32 ADC is not linear and every probe reads a bit differently, so
`soil_pct` is a straight line between two points measured on your probe:
`dry` (0%) and `wet` (100%). Readings outside the two points are clamped to
0..100.

Until you calibrate, the node uses `soil_dry_raw = 3000` and
`soil_wet_raw = 1300`, a rough guess for a capacitive v1.2 probe at 3.3 V.

## Steps

1. Dry point: hold the probe in the air (or in completely dry soil), clean and
   dry, up to the line printed on it. Then send:

   ```sh
   mosquitto_pub -h <broker> -u greenhouse-core -P "$MQTT_PASSWORD_CORE" -q 1 \
     -t greenhouse/bench-1/cmd -m '{"cmd":"calibrate_soil","point":"dry"}'
   ```

2. Wet point: put the probe in a glass of water (or freshly soaked soil, which
   is closer to real use), up to the line, and send:

   ```sh
   mosquitto_pub -h <broker> -u greenhouse-core -P "$MQTT_PASSWORD_CORE" -q 1 \
     -t greenhouse/bench-1/cmd -m '{"cmd":"calibrate_soil","point":"wet"}'
   ```

3. Watch the answer on the ack topic:

   ```sh
   mosquitto_sub -h <broker> -u greenhouse-core -P "$MQTT_PASSWORD_CORE" -t greenhouse/bench-1/ack
   ```

   `{"cmd":"calibrate_soil","point":"dry","ok":true,"raw":2950}` means the point
   was saved. `ok:false` comes with an `error`, for example
   `too close to the other point` when the probe was not moved between steps.

Each point is the mean of 10 reads. Each telemetry reading is the mean of 5.
Both points are stored in the chip NVS (`soil` namespace, keys `soil_dry_raw`
and `soil_wet_raw`), so they survive a restart and a new flash. Erasing the
flash (`pio run -t erase`) resets them to the defaults.

## Probe power

The probe gets power from GPIO25 only while it is being read (about 100 ms of
settling plus the reads), then GPIO25 goes low. This is the TCC idea of
switching the sensor through a transistor, and it matters most for resistive
probes, which corrode quickly under constant current.

## Check

`soil_pct` in the telemetry should read close to 0 with the probe in the air
and close to 100 in water. If the probe is in soil you just watered, expect
something between 60 and 90.

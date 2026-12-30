# Hardware, phase 1

Bench setup (phase 0 and 1): one pot with soil on an indoor bench, one ESP32
`sensor-node`, one ESP32-CAM `camera-node` and a server at home as the central.
Nothing switches power in this phase, there is no pump and no relay.

Pin constants live in `firmware/sensor-node/include/pins.h`. If you change a
wire, change that file and this table together.

## sensor-node wiring (ESP32 DevKit)

| ESP32 pin | Goes to | Wire | Voltage | Notes |
|---|---|---|---|---|
| 3V3 | DHT VCC | red | 3.3 V | DHT22 and DHT11 both run at 3.3 V |
| GND | DHT GND, soil GND, LDR divider GND | black | 0 V | common ground |
| GPIO4 | DHT data | yellow | 3.3 V logic | 10 kOhm pull-up to 3V3 if the DHT is a bare 4-pin part |
| GPIO25 | soil VCC and LDR divider top | orange | 3.3 V, only while reading | the firmware turns it on for about 100 ms per sample |
| GPIO34 | soil AOUT | green | 0 to 3.3 V | ADC1, input only |
| GPIO35 | LDR divider midpoint | blue | 0 to 3.3 V | ADC1, input only |
| GPIO0 | BOOT button (on board) | none | | hold 5 s to open the config portal |

LDR divider: GPIO25 to LDR, LDR to GPIO35, GPIO35 to a 10 kOhm resistor, the
resistor to GND. More light gives a higher reading.

Soil probe: power it from GPIO25, not from 3V3, so it only carries current
while the firmware reads it. This is the same idea as the transistor on D5 and
D6 in the TCC board. If you want to keep the transistor (NPN or a P-channel
high-side switch), drive its base or gate from GPIO25 instead.

### Why only ADC1

The ESP32 has two ADCs. ADC2 (GPIO0, 2, 4, 12 to 15, 25 to 27) cannot be read
while Wi-Fi is on, and the node keeps Wi-Fi on. ADC1 is GPIO32 to GPIO39, so
every analog sensor goes there. GPIO34 to 39 are input only, which is fine for
sensors.

The ADC is also not linear near 0 V and near 3.3 V, so `soil_pct` comes from a
two-point calibration (dry and wet), see `docs/soil-calibration.md`.

## camera-node power (ESP32-CAM)

- Feed 5 V into the 5V pin from a supply of at least 2 A. A weak supply or a
  long thin USB cable makes the board reboot when Wi-Fi and the camera draw
  current together (brownout).
- Do not power it from the 3.3 V pin.
- To flash it you need the ESP32-CAM-MB board or a USB-serial adapter with IO0
  tied to GND during upload.
- The module gets warm. Leave air around it.

## To confirm

These are assumptions until you check the parts on the bench. The firmware
handles both options where noted, through the config portal.

| Item | Assumed | To confirm | Firmware impact |
|---|---|---|---|
| ESP32 board | DevKit v1 (esp32dev) | exact model | none if it is a plain ESP32 |
| Air sensor | DHT22 (AM2302) | DHT22 or DHT11 | `dht_type` field in the portal (22 or 11) |
| DHT form | module with pull-up | module or bare part | add the 10 kOhm pull-up if bare |
| Soil probe | capacitive v1.2 | capacitive or resistive (LM393 module) | none, calibration covers both; resistive corrodes faster |
| LDR | present (from the TCC) | still there and working | `has_light` field in the portal; off sends `light_raw: null` |
| ESP32-CAM programmer | ESP32-CAM-MB | MB board or USB-serial | none |
| 5 V supply | 2 A or more | rating | none |

## Safety

- Only low voltage in this phase: 5 V from a USB supply and 3.3 V from the
  board. No mains wiring, no relay, no pump.
- Keep the supply and the boards off the soil and away from the watering can.
  Water the pot away from the electronics and let it drain before putting the
  probe back.
- The soil probe is the only part that touches wet soil. Push it in up to the
  line printed on it, never past the electronics at the top.
- Mains near water comes back only in phase 2, with the rules from the RFC
  (residual current device, drip loop, sealed box above the water level).

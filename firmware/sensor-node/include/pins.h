// Pin map for the sensor-node (ESP32 DevKit v1, 30 or 38 pins).
// Keep in sync with docs/hardware/phase-1.md.
#pragma once

#include <stdint.h>

namespace pins {

// DHT22 (AM2302) or DHT11 data line. Needs a 10 kOhm pull-up to 3.3 V
// when the sensor is a bare 4-pin part (modules usually have it).
constexpr uint8_t kAirSensorData = 4;

// Soil moisture analog output. ADC1 only: ADC2 does not work with Wi-Fi on.
constexpr uint8_t kSoilAnalog = 34;

// LDR voltage divider midpoint. ADC1 only.
constexpr uint8_t kLightAnalog = 35;

// Powers the soil probe and the LDR divider only while reading, to slow
// down corrosion of resistive probes. Drive directly (both draw under
// 10 mA) or through a transistor as in the TCC board.
constexpr uint8_t kSensorPower = 25;

// BOOT button on the DevKit. Held for 5 s at runtime opens the config portal.
constexpr uint8_t kConfigButton = 0;

// On-board LED, used to show portal mode.
constexpr uint8_t kStatusLed = 2;

}  // namespace pins

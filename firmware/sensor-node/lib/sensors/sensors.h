// Sensor interfaces. Each hardware model gets its own implementation so a
// different part only changes the driver, never the rest of the node.
#pragma once

#include <optional>

namespace sensors {

struct AirReading {
  std::optional<float> temp_c;
  std::optional<float> rh_pct;
};

class AirSensor {
 public:
  virtual ~AirSensor() = default;
  virtual void begin() = 0;
  virtual AirReading read() = 0;
};

class SoilSensor {
 public:
  virtual ~SoilSensor() = default;
  virtual void begin() = 0;
  // Raw ADC counts (0..4095 on the ESP32), empty when the read failed.
  virtual std::optional<int> readRaw() = 0;
};

class LightSensor {
 public:
  virtual ~LightSensor() = default;
  virtual void begin() = 0;
  virtual std::optional<int> readRaw() = 0;
};

}  // namespace sensors

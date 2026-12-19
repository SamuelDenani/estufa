// Arduino implementations of the sensor interfaces.
#pragma once

#include <Arduino.h>
#include <DHT.h>

#include "sensors.h"

// Switches the sensor supply pin. Soil probe and LDR divider share it and
// only get power while the node reads them.
class SensorPower {
 public:
  explicit SensorPower(uint8_t pin) : pin_(pin) {}
  void begin();
  void on();
  void off();

 private:
  uint8_t pin_;
};

class DhtAirSensor : public sensors::AirSensor {
 public:
  // type is 22 (DHT22 / AM2302) or 11 (DHT11).
  DhtAirSensor(uint8_t pin, uint8_t type) : dht_(pin, type) {}
  void begin() override;
  sensors::AirReading read() override;

 private:
  DHT dht_;
};

class AnalogSoilSensor : public sensors::SoilSensor {
 public:
  explicit AnalogSoilSensor(uint8_t pin) : pin_(pin) {}
  void begin() override;
  std::optional<int> readRaw() override;

 private:
  uint8_t pin_;
};

class AnalogLightSensor : public sensors::LightSensor {
 public:
  explicit AnalogLightSensor(uint8_t pin) : pin_(pin) {}
  void begin() override;
  std::optional<int> readRaw() override;

 private:
  uint8_t pin_;
};

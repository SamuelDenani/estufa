#include "drivers.h"

#include "telemetry.h"

namespace {
// Time for the probe and the divider to settle after power comes on.
constexpr uint32_t kSettleMs = 100;
constexpr int kAdcMax = 4095;

void setupAdcPin(uint8_t pin) {
  analogReadResolution(12);
  // 11 dB attenuation reads up to about 3.1 V, enough for 3.3 V sensors.
  analogSetPinAttenuation(pin, ADC_11db);
}

std::optional<int> readAdc(uint8_t pin) {
  const int raw = analogRead(pin);
  if (raw < 0 || raw > kAdcMax) return std::nullopt;
  return raw;
}
}  // namespace

void SensorPower::begin() {
  pinMode(pin_, OUTPUT);
  off();
}

void SensorPower::on() {
  digitalWrite(pin_, HIGH);
  delay(kSettleMs);
}

void SensorPower::off() { digitalWrite(pin_, LOW); }

void DhtAirSensor::begin() { dht_.begin(); }

sensors::AirReading DhtAirSensor::read() {
  sensors::AirReading reading;
  reading.temp_c = telemetry::finiteOrEmpty(dht_.readTemperature());
  reading.rh_pct = telemetry::finiteOrEmpty(dht_.readHumidity());
  return reading;
}

void AnalogSoilSensor::begin() { setupAdcPin(pin_); }

std::optional<int> AnalogSoilSensor::readRaw() { return readAdc(pin_); }

void AnalogLightSensor::begin() { setupAdcPin(pin_); }

std::optional<int> AnalogLightSensor::readRaw() { return readAdc(pin_); }

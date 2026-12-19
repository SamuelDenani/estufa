#include "telemetry.h"

#include <ArduinoJson.h>

#include <cmath>

namespace telemetry {
namespace {

// One decimal is enough for these sensors and keeps the payload short.
double roundTenth(float value) { return std::round(static_cast<double>(value) * 10.0) / 10.0; }

template <typename T>
void setOrNull(JsonDocument& doc, const char* key, const std::optional<T>& value) {
  if (value.has_value()) {
    doc[key] = *value;
  } else {
    doc[key] = nullptr;
  }
}

void setTenthOrNull(JsonDocument& doc, const char* key, const std::optional<float>& value) {
  if (value.has_value()) {
    doc[key] = roundTenth(*value);
  } else {
    doc[key] = nullptr;
  }
}

}  // namespace

std::optional<float> finiteOrEmpty(float value) {
  if (std::isfinite(value)) return value;
  return std::nullopt;
}

std::string toJson(const Sample& sample) {
  JsonDocument doc;
  doc["schema"] = kSchemaVersion;
  doc["node_id"] = sample.node_id;
  setOrNull(doc, "ts", sample.ts);
  setTenthOrNull(doc, "air_temp_c", sample.air_temp_c);
  setTenthOrNull(doc, "air_rh_pct", sample.air_rh_pct);
  setOrNull(doc, "soil_raw", sample.soil_raw);
  setTenthOrNull(doc, "soil_pct", sample.soil_pct);
  setOrNull(doc, "light_raw", sample.light_raw);
  doc["rssi_dbm"] = sample.rssi_dbm;
  doc["uptime_s"] = sample.uptime_s;

  std::string out;
  serializeJson(doc, out);
  return out;
}

}  // namespace telemetry

// Telemetry payload for greenhouse/<node_id>/telemetry. Pure C++ so it can be
// tested on the host with `pio test -e native`.
#pragma once

#include <stdint.h>

#include <optional>
#include <string>

namespace telemetry {

constexpr int kSchemaVersion = 1;

struct Sample {
  std::string node_id;
  std::optional<int64_t> ts;  // epoch seconds, empty when NTP is not synced
  std::optional<float> air_temp_c;
  std::optional<float> air_rh_pct;
  std::optional<int> soil_raw;
  std::optional<float> soil_pct;
  std::optional<int> light_raw;  // empty when there is no LDR
  int rssi_dbm = 0;
  uint32_t uptime_s = 0;
};

// Returns an empty optional for NaN or infinity, the value otherwise.
std::optional<float> finiteOrEmpty(float value);

// Serializes a sample. Empty fields become JSON null, never dropped.
std::string toJson(const Sample& sample);

}  // namespace telemetry

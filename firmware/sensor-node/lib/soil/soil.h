// Soil moisture math. Pure C++ for host tests.
#pragma once

namespace soil {

// Raw ADC readings at the two calibration points. Capacitive probes read
// higher when dry; resistive modules usually too. The mapping works either
// way because it only uses the two points.
struct Calibration {
  int dry_raw = 3000;
  int wet_raw = 1300;
};

// Linear map from raw to percent, 0 at dry and 100 at wet, clamped to 0..100.
// Uses floating point on purpose: the TCC firmware did (raw / 1024) * 100 with
// integers and always got 0.
float toPercent(int raw, const Calibration& calibration);

}  // namespace soil

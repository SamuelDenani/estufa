// Soil moisture math. Pure C++ for host tests.
#pragma once

#include <vector>

namespace soil {

// Raw ADC readings at the two calibration points. Capacitive probes read
// higher when dry; resistive modules usually too. The mapping works either
// way because it only uses the two points.
struct Calibration {
  int dry_raw = 3000;
  int wet_raw = 1300;
};

// Smallest distance between the dry and wet points that still gives a usable
// percent. Closer than this means the probe was not moved between points.
constexpr int kMinSpan = 200;

// Samples averaged per telemetry reading and per calibration point.
constexpr int kSamplesPerReading = 5;
constexpr int kSamplesPerCalibration = 10;

// Linear map from raw to percent, 0 at dry and 100 at wet, clamped to 0..100.
// Uses floating point on purpose: the TCC firmware did (raw / 1024) * 100 with
// integers and always got 0.
float toPercent(int raw, const Calibration& calibration);

// Rounded mean. Returns -1 for an empty list.
int average(const std::vector<int>& values);

// Returns true when the two points are far enough apart.
bool isUsable(const Calibration& calibration);

}  // namespace soil

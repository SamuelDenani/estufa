#include "soil.h"

#include <cstdlib>

namespace soil {

float toPercent(int raw, const Calibration& calibration) {
  const float span = static_cast<float>(calibration.wet_raw - calibration.dry_raw);
  if (span == 0.0f) return 0.0f;
  const float pct = (static_cast<float>(raw - calibration.dry_raw) / span) * 100.0f;
  if (pct < 0.0f) return 0.0f;
  if (pct > 100.0f) return 100.0f;
  return pct;
}

int average(const std::vector<int>& values) {
  if (values.empty()) return -1;
  long sum = 0;
  for (int v : values) sum += v;
  const long n = static_cast<long>(values.size());
  return static_cast<int>((sum + n / 2) / n);
}

bool isUsable(const Calibration& calibration) {
  return std::abs(calibration.dry_raw - calibration.wet_raw) >= kMinSpan;
}

}  // namespace soil

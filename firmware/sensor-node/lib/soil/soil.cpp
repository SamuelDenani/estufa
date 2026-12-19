#include "soil.h"

namespace soil {

float toPercent(int raw, const Calibration& calibration) {
  const float span = static_cast<float>(calibration.wet_raw - calibration.dry_raw);
  if (span == 0.0f) return 0.0f;
  const float pct = (static_cast<float>(raw - calibration.dry_raw) / span) * 100.0f;
  if (pct < 0.0f) return 0.0f;
  if (pct > 100.0f) return 100.0f;
  return pct;
}

}  // namespace soil

#include "soil_store.h"

#include <Preferences.h>

namespace {
constexpr const char* kNamespace = "soil";
}

soil::Calibration loadSoilCalibration() {
  soil::Calibration defaults;
  Preferences prefs;
  prefs.begin(kNamespace, true);
  soil::Calibration calibration;
  calibration.dry_raw = prefs.getInt("soil_dry_raw", defaults.dry_raw);
  calibration.wet_raw = prefs.getInt("soil_wet_raw", defaults.wet_raw);
  prefs.end();
  return calibration;
}

void saveSoilCalibration(const soil::Calibration& calibration) {
  Preferences prefs;
  prefs.begin(kNamespace, false);
  prefs.putInt("soil_dry_raw", calibration.dry_raw);
  prefs.putInt("soil_wet_raw", calibration.wet_raw);
  prefs.end();
}

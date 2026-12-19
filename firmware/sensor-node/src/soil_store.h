// Soil calibration points kept in NVS so they survive a restart.
#pragma once

#include "soil.h"

soil::Calibration loadSoilCalibration();
void saveSoilCalibration(const soil::Calibration& calibration);

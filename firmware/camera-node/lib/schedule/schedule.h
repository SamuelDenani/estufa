// When the camera-node takes pictures. Pure C++ for host tests.
#pragma once

#include <stdint.h>

namespace schedule {

// One photo at the top of every hour from kFirstHour to kLastHour, local time.
constexpr int kFirstHour = 6;
constexpr int kLastHour = 19;

// A wake-up this many minutes after the hour still takes that hour's photo,
// to absorb deep sleep timer drift.
constexpr int kLateMinutes = 5;

// Woken a little after the hour, never before it.
constexpr uint32_t kWakeMarginS = 5;

// True when hour:minute (local) is a photo slot.
bool isShotTime(int hour, int minute);

// Seconds from hour:minute:second (local) until the next slot plus the wake
// margin. When called inside a slot, returns the time to the following one.
uint32_t secondsUntilNextShot(int hour, int minute, int second);

}  // namespace schedule

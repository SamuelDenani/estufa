#include "schedule.h"

namespace schedule {

bool isShotTime(int hour, int minute) {
  return hour >= kFirstHour && hour <= kLastHour && minute >= 0 && minute < kLateMinutes;
}

uint32_t secondsUntilNextShot(int hour, int minute, int second) {
  const int now = hour * 3600 + minute * 60 + second;
  int nextHour = hour + 1;
  if (nextHour < kFirstHour) nextHour = kFirstHour;
  int target;
  if (nextHour > kLastHour) {
    target = 24 * 3600 + kFirstHour * 3600;  // first slot tomorrow
  } else {
    target = nextHour * 3600;
  }
  return static_cast<uint32_t>(target - now) + kWakeMarginS;
}

}  // namespace schedule

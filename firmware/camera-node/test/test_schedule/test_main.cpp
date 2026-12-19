#include <unity.h>

#include "schedule.h"

using schedule::isShotTime;
using schedule::secondsUntilNextShot;

void setUp() {}
void tearDown() {}

void test_slots() {
  TEST_ASSERT_TRUE(isShotTime(6, 0));
  TEST_ASSERT_TRUE(isShotTime(12, 4));
  TEST_ASSERT_TRUE(isShotTime(19, 0));
  TEST_ASSERT_FALSE(isShotTime(12, 5));
  TEST_ASSERT_FALSE(isShotTime(5, 0));
  TEST_ASSERT_FALSE(isShotTime(20, 0));
  TEST_ASSERT_FALSE(isShotTime(5, 59));
}

void test_next_within_day() {
  // 12:00:30 after a photo -> 13:00:05.
  TEST_ASSERT_EQUAL_UINT32(3600 - 30 + 5, secondsUntilNextShot(12, 0, 30));
  // Woke early at 12:59:30 -> 13:00:05.
  TEST_ASSERT_EQUAL_UINT32(35, secondsUntilNextShot(12, 59, 30));
}

void test_after_last_slot_waits_until_morning() {
  // 19:00:10 -> 06:00:05 next day.
  const uint32_t expected = (24 * 3600 + 6 * 3600) - (19 * 3600 + 10) + 5;
  TEST_ASSERT_EQUAL_UINT32(expected, secondsUntilNextShot(19, 0, 10));
  // 23:30 -> 06:00:05.
  TEST_ASSERT_EQUAL_UINT32((6 * 3600 + 30 * 60) + 5, secondsUntilNextShot(23, 30, 0));
}

void test_before_first_slot() {
  // 02:00 -> 06:00:05.
  TEST_ASSERT_EQUAL_UINT32(4 * 3600 + 5, secondsUntilNextShot(2, 0, 0));
  // 05:59:59 -> 06:00:05.
  TEST_ASSERT_EQUAL_UINT32(6, secondsUntilNextShot(5, 59, 59));
}

int main() {
  UNITY_BEGIN();
  RUN_TEST(test_slots);
  RUN_TEST(test_next_within_day);
  RUN_TEST(test_after_last_slot_waits_until_morning);
  RUN_TEST(test_before_first_slot);
  return UNITY_END();
}

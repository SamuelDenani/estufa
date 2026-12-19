#include <unity.h>

#include "soil.h"

void setUp() {}
void tearDown() {}

static const soil::Calibration kCal{3000, 1300};

void test_dry_is_zero() { TEST_ASSERT_EQUAL_FLOAT(0.0f, soil::toPercent(3000, kCal)); }

void test_wet_is_hundred() { TEST_ASSERT_EQUAL_FLOAT(100.0f, soil::toPercent(1300, kCal)); }

void test_midpoint_is_fifty() { TEST_ASSERT_FLOAT_WITHIN(0.01f, 50.0f, soil::toPercent(2150, kCal)); }

void test_small_steps_are_not_truncated() {
  // The TCC bug: integer division turned every reading into 0.
  TEST_ASSERT_FLOAT_WITHIN(0.01f, 1.0f, soil::toPercent(2983, kCal));
}

void test_out_of_range_is_clamped() {
  TEST_ASSERT_EQUAL_FLOAT(0.0f, soil::toPercent(4095, kCal));
  TEST_ASSERT_EQUAL_FLOAT(100.0f, soil::toPercent(0, kCal));
}

void test_inverted_probe_works() {
  soil::Calibration inverted{800, 2800};
  TEST_ASSERT_EQUAL_FLOAT(0.0f, soil::toPercent(800, inverted));
  TEST_ASSERT_EQUAL_FLOAT(100.0f, soil::toPercent(2800, inverted));
  TEST_ASSERT_FLOAT_WITHIN(0.01f, 25.0f, soil::toPercent(1300, inverted));
}

void test_degenerate_calibration_is_safe() {
  soil::Calibration same{2000, 2000};
  TEST_ASSERT_EQUAL_FLOAT(0.0f, soil::toPercent(2000, same));
}

void test_average_rounds() {
  TEST_ASSERT_EQUAL(2, soil::average({1, 2, 3}));
  TEST_ASSERT_EQUAL(3, soil::average({2, 3}));
  TEST_ASSERT_EQUAL(-1, soil::average({}));
}

void test_usable_span() {
  TEST_ASSERT_TRUE(soil::isUsable(kCal));
  TEST_ASSERT_FALSE(soil::isUsable(soil::Calibration{2000, 1900}));
}

int main() {
  UNITY_BEGIN();
  RUN_TEST(test_dry_is_zero);
  RUN_TEST(test_wet_is_hundred);
  RUN_TEST(test_midpoint_is_fifty);
  RUN_TEST(test_small_steps_are_not_truncated);
  RUN_TEST(test_out_of_range_is_clamped);
  RUN_TEST(test_inverted_probe_works);
  RUN_TEST(test_degenerate_calibration_is_safe);
  RUN_TEST(test_average_rounds);
  RUN_TEST(test_usable_span);
  return UNITY_END();
}

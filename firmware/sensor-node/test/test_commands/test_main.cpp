#include <ArduinoJson.h>
#include <unity.h>

#include "commands.h"

using commands::Point;
using commands::Type;

void setUp() {}
void tearDown() {}

void test_dry() {
  auto c = commands::parse(R"({"cmd":"calibrate_soil","point":"dry"})");
  TEST_ASSERT_TRUE(c.type == Type::kCalibrateSoil);
  TEST_ASSERT_TRUE(c.point == Point::kDry);
  TEST_ASSERT_TRUE(c.error.empty());
}

void test_wet() {
  auto c = commands::parse(R"({"cmd":"calibrate_soil","point":"wet"})");
  TEST_ASSERT_TRUE(c.point == Point::kWet);
}

void test_bad_point() {
  auto c = commands::parse(R"({"cmd":"calibrate_soil","point":"soggy"})");
  TEST_ASSERT_TRUE(c.type == Type::kUnknown);
  TEST_ASSERT_FALSE(c.error.empty());
}

void test_unknown_cmd() {
  auto c = commands::parse(R"({"cmd":"reboot"})");
  TEST_ASSERT_TRUE(c.type == Type::kUnknown);
  TEST_ASSERT_EQUAL_STRING("unknown cmd", c.error.c_str());
}

void test_invalid_json() {
  auto c = commands::parse("not json");
  TEST_ASSERT_EQUAL_STRING("invalid json", c.error.c_str());
}

void test_ack() {
  JsonDocument doc;
  deserializeJson(doc, commands::ackJson("calibrate_soil", "dry", true, 2950, ""));
  TEST_ASSERT_TRUE(doc["ok"].as<bool>());
  TEST_ASSERT_EQUAL(2950, doc["raw"].as<int>());
  TEST_ASSERT_TRUE(doc["error"].isUnbound());

  deserializeJson(doc, commands::ackJson("calibrate_soil", "wet", false, -1, "too close"));
  TEST_ASSERT_FALSE(doc["ok"].as<bool>());
  TEST_ASSERT_TRUE(doc["raw"].isNull());
  TEST_ASSERT_EQUAL_STRING("too close", doc["error"].as<const char*>());
}

int main() {
  UNITY_BEGIN();
  RUN_TEST(test_dry);
  RUN_TEST(test_wet);
  RUN_TEST(test_bad_point);
  RUN_TEST(test_unknown_cmd);
  RUN_TEST(test_invalid_json);
  RUN_TEST(test_ack);
  return UNITY_END();
}

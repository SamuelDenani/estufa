#include <ArduinoJson.h>
#include <unity.h>

#include <cmath>
#include <string>

#include "telemetry.h"

using telemetry::Sample;

void setUp() {}
void tearDown() {}

static Sample fullSample() {
  Sample s;
  s.node_id = "bench-1";
  s.ts = 1766150000;
  s.air_temp_c = 24.13f;
  s.air_rh_pct = 61.0f;
  s.soil_raw = 2310;
  s.soil_pct = 42.47f;
  s.light_raw = 1800;
  s.rssi_dbm = -63;
  s.uptime_s = 3600;
  return s;
}

static JsonDocument parse(const std::string& json) {
  JsonDocument doc;
  DeserializationError err = deserializeJson(doc, json);
  TEST_ASSERT_FALSE_MESSAGE(err, err.c_str());
  return doc;
}

void test_all_fields_present() {
  JsonDocument doc = parse(telemetry::toJson(fullSample()));
  const char* keys[] = {"schema",  "node_id",  "ts",        "air_temp_c", "air_rh_pct",
                        "soil_raw", "soil_pct", "light_raw", "rssi_dbm",   "uptime_s"};
  for (const char* key : keys) {
    TEST_ASSERT_TRUE_MESSAGE(doc[key].is<JsonVariantConst>() && !doc[key].isUnbound(), key);
  }
  TEST_ASSERT_EQUAL(10, doc.as<JsonObjectConst>().size());
}

void test_values() {
  JsonDocument doc = parse(telemetry::toJson(fullSample()));
  TEST_ASSERT_EQUAL(1, doc["schema"].as<int>());
  TEST_ASSERT_EQUAL_STRING("bench-1", doc["node_id"].as<const char*>());
  TEST_ASSERT_EQUAL_INT64(1766150000, doc["ts"].as<int64_t>());
  TEST_ASSERT_FLOAT_WITHIN(0.001, 24.1, doc["air_temp_c"].as<float>());
  TEST_ASSERT_FLOAT_WITHIN(0.001, 61.0, doc["air_rh_pct"].as<float>());
  TEST_ASSERT_EQUAL(2310, doc["soil_raw"].as<int>());
  TEST_ASSERT_FLOAT_WITHIN(0.001, 42.5, doc["soil_pct"].as<float>());
  TEST_ASSERT_EQUAL(1800, doc["light_raw"].as<int>());
  TEST_ASSERT_EQUAL(-63, doc["rssi_dbm"].as<int>());
  TEST_ASSERT_EQUAL(3600, doc["uptime_s"].as<int>());
}

void test_invalid_dht_reading_becomes_null() {
  Sample s = fullSample();
  s.air_temp_c = telemetry::finiteOrEmpty(NAN);
  s.air_rh_pct = telemetry::finiteOrEmpty(INFINITY);
  JsonDocument doc = parse(telemetry::toJson(s));
  TEST_ASSERT_TRUE(doc["air_temp_c"].isNull());
  TEST_ASSERT_FALSE(doc["air_temp_c"].isUnbound());
  TEST_ASSERT_TRUE(doc["air_rh_pct"].isNull());
  TEST_ASSERT_EQUAL(2310, doc["soil_raw"].as<int>());
}

void test_missing_ts_and_light_are_null() {
  Sample s = fullSample();
  s.ts.reset();
  s.light_raw.reset();
  s.soil_raw.reset();
  s.soil_pct.reset();
  JsonDocument doc = parse(telemetry::toJson(s));
  TEST_ASSERT_TRUE(doc["ts"].isNull());
  TEST_ASSERT_TRUE(doc["light_raw"].isNull());
  TEST_ASSERT_TRUE(doc["soil_raw"].isNull());
  TEST_ASSERT_TRUE(doc["soil_pct"].isNull());
  TEST_ASSERT_EQUAL(10, doc.as<JsonObjectConst>().size());
}

void test_finite_passthrough() {
  auto v = telemetry::finiteOrEmpty(12.5f);
  TEST_ASSERT_TRUE(v.has_value());
  TEST_ASSERT_EQUAL_FLOAT(12.5f, *v);
}

int main() {
  UNITY_BEGIN();
  RUN_TEST(test_all_fields_present);
  RUN_TEST(test_values);
  RUN_TEST(test_invalid_dht_reading_becomes_null);
  RUN_TEST(test_missing_ts_and_light_are_null);
  RUN_TEST(test_finite_passthrough);
  return UNITY_END();
}

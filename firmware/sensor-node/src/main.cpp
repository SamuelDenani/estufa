// sensor-node: reads air, soil and light every 60 s and publishes JSON to
// greenhouse/<node_id>/telemetry. No credentials in this file: Wi-Fi and MQTT
// settings come from the config portal and live in NVS.
#include <Arduino.h>
#include <MQTT.h>
#include <WiFi.h>
#include <esp_task_wdt.h>
#include <time.h>

#include <memory>
#include <vector>

#include "commands.h"
#include "drivers.h"
#include "node_config.h"
#include "pins.h"
#include "soil.h"
#include "soil_store.h"
#include "telemetry.h"

namespace {

constexpr uint32_t kSampleIntervalMs = 60UL * 1000UL;
constexpr uint32_t kButtonHoldMs = 5000;
constexpr uint32_t kWatchdogTimeoutS = 30;
constexpr uint32_t kMqttBackoffMaxMs = 60UL * 1000UL;
constexpr uint32_t kWifiRetryMs = 10UL * 1000UL;
constexpr uint32_t kBetweenAdcReadsMs = 20;
constexpr time_t kMinValidEpoch = 1700000000;  // anything earlier means NTP did not sync

NodeConfig config;
WiFiClient net;
MQTTClient mqtt(512);
SensorPower sensorPower(pins::kSensorPower);
std::unique_ptr<sensors::AirSensor> airSensor;
std::unique_ptr<sensors::SoilSensor> soilSensor;
std::unique_ptr<sensors::LightSensor> lightSensor;
soil::Calibration soilCalibration;

String topicTelemetry;
String topicStatus;
String topicCmd;
String topicAck;

// Commands arrive inside mqtt.loop(); the MQTT library must not publish from
// that callback, so the payload waits here and loop() handles it.
String pendingCommand;
bool hasPendingCommand = false;

uint32_t lastSampleMs = 0;
bool sampledOnce = false;
uint32_t nextMqttAttemptMs = 0;
uint32_t mqttBackoffMs = 1000;
uint32_t lastWifiRetryMs = 0;
uint32_t buttonDownSinceMs = 0;

void onMessage(String& topic, String& payload) {
  Serial.printf("cmd on %s: %s\n", topic.c_str(), payload.c_str());
  pendingCommand = payload;
  hasPendingCommand = true;
}

// Powers the probe once and returns the rounded mean of `count` reads.
std::optional<int> readSoilAveraged(int count) {
  std::vector<int> values;
  values.reserve(count);
  sensorPower.on();
  for (int i = 0; i < count; ++i) {
    const std::optional<int> raw = soilSensor->readRaw();
    if (raw.has_value()) values.push_back(*raw);
    delay(kBetweenAdcReadsMs);
  }
  sensorPower.off();
  if (values.empty()) return std::nullopt;
  return soil::average(values);
}

void handlePendingCommand() {
  if (!hasPendingCommand) return;
  hasPendingCommand = false;

  const commands::Command command = commands::parse(pendingCommand.c_str());
  if (command.type != commands::Type::kCalibrateSoil) {
    const std::string ack = commands::ackJson("", "", false, -1, command.error);
    mqtt.publish(topicAck.c_str(), ack.c_str(), false, 1);
    return;
  }

  const bool dry = command.point == commands::Point::kDry;
  const char* pointName = dry ? "dry" : "wet";
  const std::optional<int> raw = readSoilAveraged(soil::kSamplesPerCalibration);
  if (!raw.has_value()) {
    const std::string ack = commands::ackJson("calibrate_soil", pointName, false, -1, "soil read failed");
    mqtt.publish(topicAck.c_str(), ack.c_str(), false, 1);
    return;
  }

  soil::Calibration next = soilCalibration;
  if (dry) {
    next.dry_raw = *raw;
  } else {
    next.wet_raw = *raw;
  }
  if (!soil::isUsable(next)) {
    const std::string ack =
        commands::ackJson("calibrate_soil", pointName, false, *raw, "too close to the other point");
    mqtt.publish(topicAck.c_str(), ack.c_str(), false, 1);
    return;
  }

  soilCalibration = next;
  saveSoilCalibration(soilCalibration);
  Serial.printf("soil calibration: dry=%d wet=%d\n", soilCalibration.dry_raw, soilCalibration.wet_raw);
  const std::string ack = commands::ackJson("calibrate_soil", pointName, true, *raw, "");
  mqtt.publish(topicAck.c_str(), ack.c_str(), false, 1);
}

void connectMqtt() {
  const uint32_t now = millis();
  if (static_cast<int32_t>(now - nextMqttAttemptMs) < 0) return;

  Serial.printf("mqtt: connecting to %s:%u as %s\n", config.mqtt_host.c_str(), config.mqtt_port,
                config.mqttUser().c_str());
  if (mqtt.connect(config.node_id.c_str(), config.mqttUser().c_str(), config.mqtt_pass.c_str())) {
    mqtt.publish(topicStatus.c_str(), "online", true, 1);
    mqtt.subscribe(topicCmd.c_str(), 1);
    mqttBackoffMs = 1000;
    Serial.println("mqtt: connected");
  } else {
    Serial.printf("mqtt: failed (%d), retry in %lu ms\n", mqtt.lastError(),
                  static_cast<unsigned long>(mqttBackoffMs));
    nextMqttAttemptMs = now + mqttBackoffMs;
    mqttBackoffMs = min(mqttBackoffMs * 2, kMqttBackoffMaxMs);
  }
}

telemetry::Sample takeSample() {
  telemetry::Sample sample;
  sample.node_id = config.node_id.c_str();

  const time_t now = time(nullptr);
  if (now >= kMinValidEpoch) sample.ts = static_cast<int64_t>(now);

  const sensors::AirReading air = airSensor->read();
  sample.air_temp_c = air.temp_c;
  sample.air_rh_pct = air.rh_pct;

  sample.soil_raw = readSoilAveraged(soil::kSamplesPerReading);
  if (lightSensor) {
    sensorPower.on();
    sample.light_raw = lightSensor->readRaw();
    sensorPower.off();
  }

  if (sample.soil_raw.has_value()) {
    sample.soil_pct = soil::toPercent(*sample.soil_raw, soilCalibration);
  }

  sample.rssi_dbm = WiFi.RSSI();
  sample.uptime_s = millis() / 1000;
  return sample;
}

void publishSample() {
  const std::string json = telemetry::toJson(takeSample());
  const bool ok = mqtt.publish(topicTelemetry.c_str(), json.c_str(), false, 1);
  Serial.printf("telemetry %s: %s\n", ok ? "sent" : "FAILED", json.c_str());
}

void checkConfigButton() {
  if (digitalRead(pins::kConfigButton) != LOW) {
    buttonDownSinceMs = 0;
    return;
  }
  if (buttonDownSinceMs == 0) {
    buttonDownSinceMs = millis();
    return;
  }
  if (millis() - buttonDownSinceMs < kButtonHoldMs) return;

  Serial.println("config portal requested");
  esp_task_wdt_delete(nullptr);
  digitalWrite(pins::kStatusLed, HIGH);
  mqtt.disconnect();
  runConfigPortal(config, true);
  ESP.restart();
}

void createSensors() {
  airSensor.reset(new DhtAirSensor(pins::kAirSensorData, config.dht_type));
  soilSensor.reset(new AnalogSoilSensor(pins::kSoilAnalog));
  if (config.has_light) lightSensor.reset(new AnalogLightSensor(pins::kLightAnalog));

  sensorPower.begin();
  airSensor->begin();
  soilSensor->begin();
  if (lightSensor) lightSensor->begin();
}

}  // namespace

void setup() {
  Serial.begin(115200);
  pinMode(pins::kConfigButton, INPUT_PULLUP);
  pinMode(pins::kStatusLed, OUTPUT);
  digitalWrite(pins::kStatusLed, LOW);

  loadConfig(config);
  WiFi.mode(WIFI_STA);

  const bool force = !config.isComplete() || digitalRead(pins::kConfigButton) == LOW;
  if (force) digitalWrite(pins::kStatusLed, HIGH);
  if (!runConfigPortal(config, force) || !config.isComplete()) {
    Serial.println("not configured, restarting");
    delay(1000);
    ESP.restart();
  }
  digitalWrite(pins::kStatusLed, LOW);
  WiFi.setAutoReconnect(true);

  configTime(0, 0, "pool.ntp.org", "time.google.com");

  topicTelemetry = "greenhouse/" + config.node_id + "/telemetry";
  topicStatus = "greenhouse/" + config.node_id + "/status";
  topicCmd = "greenhouse/" + config.node_id + "/cmd";
  topicAck = "greenhouse/" + config.node_id + "/ack";

  mqtt.begin(config.mqtt_host.c_str(), config.mqtt_port, net);
  mqtt.setWill(topicStatus.c_str(), "offline", true, 1);
  mqtt.onMessage(onMessage);

  soilCalibration = loadSoilCalibration();
  createSensors();

  esp_task_wdt_init(kWatchdogTimeoutS, true);
  esp_task_wdt_add(nullptr);
}

void loop() {
  esp_task_wdt_reset();
  checkConfigButton();

  if (WiFi.status() != WL_CONNECTED) {
    if (millis() - lastWifiRetryMs > kWifiRetryMs) {
      lastWifiRetryMs = millis();
      Serial.println("wifi: reconnecting");
      WiFi.reconnect();
    }
    delay(50);
    return;
  }

  if (!mqtt.connected()) connectMqtt();
  mqtt.loop();
  if (mqtt.connected()) handlePendingCommand();

  if (mqtt.connected() && (!sampledOnce || millis() - lastSampleMs >= kSampleIntervalMs)) {
    lastSampleMs = millis();
    sampledOnce = true;
    publishSample();
  }
  delay(10);
}

// camera-node: one JPEG (SVGA) at the top of every hour from 6h to 19h,
// uploaded to the core with POST /api/photos. Wi-Fi, core URL, node id and
// upload token come from the config portal and live in NVS.
#include <Arduino.h>
#include <HTTPClient.h>
#include <Preferences.h>
#include <WiFi.h>
#include <WiFiManager.h>
#include <esp_camera.h>
#include <esp_sleep.h>
#include <esp_task_wdt.h>
#include <time.h>

#include "camera_pins.h"
#include "schedule.h"

namespace {

constexpr const char* kNamespace = "cam";
constexpr const char* kTimeZone = "<-03>3";  // America/Sao_Paulo, no DST
constexpr time_t kMinValidEpoch = 1700000000;
constexpr uint16_t kPortalTimeoutS = 180;
constexpr uint32_t kRetrySleepS = 10 * 60;
constexpr uint32_t kWatchdogTimeoutS = 60;
constexpr int kMaxAuthFailures = 3;

struct CameraConfig {
  String node_id;
  String core_url;  // http://server.local:8081
  String token;
  bool deep_sleep = true;

  bool isComplete() const { return node_id.length() && core_url.length() && token.length(); }
};

// Survives deep sleep, not power loss.
RTC_DATA_ATTR int authFailures = 0;
RTC_DATA_ATTR int lastShotHour = -1;
RTC_DATA_ATTR int lastShotDay = -1;

CameraConfig config;

void loadConfig() {
  Preferences prefs;
  prefs.begin(kNamespace, true);
  config.node_id = prefs.getString("node_id", "");
  config.core_url = prefs.getString("core_url", "");
  config.token = prefs.getString("token", "");
  config.deep_sleep = prefs.getBool("deep_sleep", true);
  prefs.end();
}

void saveConfig() {
  Preferences prefs;
  prefs.begin(kNamespace, false);
  prefs.putString("node_id", config.node_id);
  prefs.putString("core_url", config.core_url);
  prefs.putString("token", config.token);
  prefs.putBool("deep_sleep", config.deep_sleep);
  prefs.end();
}

bool connectWifi(bool forcePortal) {
  WiFiManager wm;
  wm.setConfigPortalTimeout(kPortalTimeoutS);
  wm.setTitle("estufa camera-node");

  WiFiManagerParameter pNode("node_id", "Node id (cam-1)", config.node_id.c_str(), 32);
  WiFiManagerParameter pUrl("core_url", "Core URL (http://server:8081)", config.core_url.c_str(), 96);
  WiFiManagerParameter pToken("token", "Upload token (empty = keep)", "", 96, " type='password'");
  WiFiManagerParameter pSleep("deep_sleep", "Deep sleep between photos, 1 or 0", config.deep_sleep ? "1" : "0", 1);
  wm.addParameter(&pNode);
  wm.addParameter(&pUrl);
  wm.addParameter(&pToken);
  wm.addParameter(&pSleep);

  bool saved = false;
  wm.setSaveParamsCallback([&saved]() { saved = true; });
  wm.setSaveConfigCallback([&saved]() { saved = true; });

  char ap[24];
  snprintf(ap, sizeof(ap), "estufa-cam-%04X", static_cast<unsigned>(ESP.getEfuseMac() & 0xFFFF));
  const bool ok = forcePortal ? wm.startConfigPortal(ap) : wm.autoConnect(ap);

  if (saved) {
    config.node_id = pNode.getValue();
    config.node_id.trim();
    config.core_url = pUrl.getValue();
    config.core_url.trim();
    while (config.core_url.endsWith("/")) config.core_url.remove(config.core_url.length() - 1);
    if (strlen(pToken.getValue()) > 0) config.token = pToken.getValue();
    config.deep_sleep = strcmp(pSleep.getValue(), "0") != 0;
    saveConfig();
    authFailures = 0;
  }
  return ok;
}

bool syncTime() {
  configTzTime(kTimeZone, "pool.ntp.org", "time.google.com");
  for (int i = 0; i < 40 && time(nullptr) < kMinValidEpoch; ++i) delay(250);
  return time(nullptr) >= kMinValidEpoch;
}

bool startCamera() {
  camera_config_t c = {};
  c.pin_pwdn = CAM_PIN_PWDN;
  c.pin_reset = CAM_PIN_RESET;
  c.pin_xclk = CAM_PIN_XCLK;
  c.pin_sccb_sda = CAM_PIN_SIOD;
  c.pin_sccb_scl = CAM_PIN_SIOC;
  c.pin_d7 = CAM_PIN_D7;
  c.pin_d6 = CAM_PIN_D6;
  c.pin_d5 = CAM_PIN_D5;
  c.pin_d4 = CAM_PIN_D4;
  c.pin_d3 = CAM_PIN_D3;
  c.pin_d2 = CAM_PIN_D2;
  c.pin_d1 = CAM_PIN_D1;
  c.pin_d0 = CAM_PIN_D0;
  c.pin_vsync = CAM_PIN_VSYNC;
  c.pin_href = CAM_PIN_HREF;
  c.pin_pclk = CAM_PIN_PCLK;
  c.xclk_freq_hz = 20000000;
  c.ledc_timer = LEDC_TIMER_0;
  c.ledc_channel = LEDC_CHANNEL_0;
  c.pixel_format = PIXFORMAT_JPEG;
  c.frame_size = FRAMESIZE_SVGA;
  c.jpeg_quality = 12;
  if (psramFound()) {
    c.fb_count = 2;
    c.fb_location = CAMERA_FB_IN_PSRAM;
    c.grab_mode = CAMERA_GRAB_LATEST;
  } else {
    c.fb_count = 1;
    c.fb_location = CAMERA_FB_IN_DRAM;
    c.grab_mode = CAMERA_GRAB_WHEN_EMPTY;
  }
  const esp_err_t err = esp_camera_init(&c);
  if (err != ESP_OK) {
    Serial.printf("camera init failed: 0x%x\n", err);
    return false;
  }
  return true;
}

void stopCamera() {
  esp_camera_deinit();
  pinMode(CAM_PIN_PWDN, OUTPUT);
  digitalWrite(CAM_PIN_PWDN, HIGH);  // power the sensor down
}

// Returns the HTTP status, or a negative HTTPClient error.
int uploadPhoto(time_t now) {
  if (!startCamera()) return -1000;
  // Let auto exposure settle on a few frames before the real one.
  for (int i = 0; i < 3; ++i) {
    camera_fb_t* warm = esp_camera_fb_get();
    if (warm) esp_camera_fb_return(warm);
    delay(100);
  }
  camera_fb_t* fb = esp_camera_fb_get();
  if (!fb) {
    stopCamera();
    return -1001;
  }

  HTTPClient http;
  String url = config.core_url + "/api/photos?node_id=" + config.node_id + "&ts=" + String(static_cast<long>(now));
  http.begin(url);
  http.setTimeout(15000);
  http.addHeader("Content-Type", "image/jpeg");
  http.addHeader("Authorization", "Bearer " + config.token);
  const int code = http.POST(fb->buf, fb->len);
  Serial.printf("upload %u bytes: %d\n", static_cast<unsigned>(fb->len), code);
  http.end();

  esp_camera_fb_return(fb);
  stopCamera();
  return code;
}

void sleepFor(uint32_t seconds) {
  Serial.printf("sleeping %lu s\n", static_cast<unsigned long>(seconds));
  Serial.flush();
  WiFi.disconnect(true);
  WiFi.mode(WIFI_OFF);
  esp_sleep_enable_timer_wakeup(static_cast<uint64_t>(seconds) * 1000000ULL);
  esp_deep_sleep_start();
}

// Takes this hour's photo if it is a slot and it was not taken yet.
void maybeShoot() {
  const time_t now = time(nullptr);
  struct tm local;
  localtime_r(&now, &local);
  if (!schedule::isShotTime(local.tm_hour, local.tm_min)) return;
  if (lastShotHour == local.tm_hour && lastShotDay == local.tm_yday) return;

  int code = uploadPhoto(now);
  if (code != 201 && code != 401) {
    delay(5000);
    code = uploadPhoto(now);
  }
  if (code == 201) {
    lastShotHour = local.tm_hour;
    lastShotDay = local.tm_yday;
    authFailures = 0;
  } else if (code == 401) {
    authFailures++;
  }
}

uint32_t secondsToNextShot() {
  const time_t now = time(nullptr);
  struct tm local;
  localtime_r(&now, &local);
  return schedule::secondsUntilNextShot(local.tm_hour, local.tm_min, local.tm_sec);
}

}  // namespace

void setup() {
  Serial.begin(115200);
  pinMode(CAM_PIN_FLASH, OUTPUT);
  digitalWrite(CAM_PIN_FLASH, LOW);

  loadConfig();
  WiFi.mode(WIFI_STA);
  // Portal on first boot, or after the core refused the token several times.
  const bool force = !config.isComplete() || authFailures >= kMaxAuthFailures;
  if (!connectWifi(force) || !config.isComplete()) {
    Serial.println("no Wi-Fi or not configured");
    sleepFor(kRetrySleepS);
  }

  if (!syncTime()) {
    Serial.println("no NTP time");
    sleepFor(kRetrySleepS);
  }

  esp_task_wdt_init(kWatchdogTimeoutS, true);
  esp_task_wdt_add(nullptr);

  maybeShoot();
  if (config.deep_sleep) sleepFor(secondsToNextShot());
}

void loop() {
  // Only reached with deep_sleep off: stay connected, camera powered down
  // between photos.
  esp_task_wdt_reset();
  if (WiFi.status() != WL_CONNECTED) WiFi.reconnect();
  maybeShoot();
  for (int i = 0; i < 30; ++i) {
    esp_task_wdt_reset();
    delay(1000);
  }
}

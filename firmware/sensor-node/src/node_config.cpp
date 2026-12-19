#include "node_config.h"

#include <Preferences.h>
#include <WiFiManager.h>

namespace {
constexpr const char* kNamespace = "node";
constexpr uint16_t kPortalTimeoutS = 300;

String apName() {
  char name[24];
  snprintf(name, sizeof(name), "estufa-%04X", static_cast<unsigned>(ESP.getEfuseMac() & 0xFFFF));
  return String(name);
}
}  // namespace

void loadConfig(NodeConfig& config) {
  Preferences prefs;
  prefs.begin(kNamespace, true);
  config.node_id = prefs.getString("node_id", "");
  config.mqtt_host = prefs.getString("mqtt_host", "");
  config.mqtt_port = prefs.getUShort("mqtt_port", 1883);
  config.mqtt_user = prefs.getString("mqtt_user", "");
  config.mqtt_pass = prefs.getString("mqtt_pass", "");
  config.dht_type = prefs.getUChar("dht_type", 22);
  config.has_light = prefs.getBool("has_light", true);
  prefs.end();
}

void saveConfig(const NodeConfig& config) {
  Preferences prefs;
  prefs.begin(kNamespace, false);
  prefs.putString("node_id", config.node_id);
  prefs.putString("mqtt_host", config.mqtt_host);
  prefs.putUShort("mqtt_port", config.mqtt_port);
  prefs.putString("mqtt_user", config.mqtt_user);
  prefs.putString("mqtt_pass", config.mqtt_pass);
  prefs.putUChar("dht_type", config.dht_type);
  prefs.putBool("has_light", config.has_light);
  prefs.end();
}

bool runConfigPortal(NodeConfig& config, bool force) {
  WiFiManager wm;
  wm.setConfigPortalTimeout(kPortalTimeoutS);
  wm.setTitle("estufa sensor-node");

  char port[6];
  snprintf(port, sizeof(port), "%u", config.mqtt_port);
  char dht[3];
  snprintf(dht, sizeof(dht), "%u", config.dht_type);

  WiFiManagerParameter pNode("node_id", "Node id (bench-1)", config.node_id.c_str(), 32);
  WiFiManagerParameter pHost("mqtt_host", "MQTT host", config.mqtt_host.c_str(), 64);
  WiFiManagerParameter pPort("mqtt_port", "MQTT port", port, 5);
  WiFiManagerParameter pUser("mqtt_user", "MQTT user (empty = node id)", config.mqtt_user.c_str(), 32);
  // Never prefilled: leaving it empty keeps the stored password.
  WiFiManagerParameter pPass("mqtt_pass", "MQTT password (empty = keep)", "", 64, " type='password'");
  WiFiManagerParameter pDht("dht_type", "DHT type, 22 or 11", dht, 2);
  WiFiManagerParameter pLight("has_light", "LDR present, 1 or 0", config.has_light ? "1" : "0", 1);
  wm.addParameter(&pNode);
  wm.addParameter(&pHost);
  wm.addParameter(&pPort);
  wm.addParameter(&pUser);
  wm.addParameter(&pPass);
  wm.addParameter(&pDht);
  wm.addParameter(&pLight);

  bool saved = false;
  wm.setSaveParamsCallback([&saved]() { saved = true; });
  wm.setSaveConfigCallback([&saved]() { saved = true; });

  const String ap = apName();
  const bool connected = force ? wm.startConfigPortal(ap.c_str()) : wm.autoConnect(ap.c_str());

  if (saved) {
    config.node_id = pNode.getValue();
    config.mqtt_host = pHost.getValue();
    const long parsedPort = strtol(pPort.getValue(), nullptr, 10);
    config.mqtt_port = (parsedPort > 0 && parsedPort <= 65535) ? static_cast<uint16_t>(parsedPort) : 1883;
    config.mqtt_user = pUser.getValue();
    if (strlen(pPass.getValue()) > 0) config.mqtt_pass = pPass.getValue();
    config.dht_type = strtol(pDht.getValue(), nullptr, 10) == 11 ? 11 : 22;
    config.has_light = strcmp(pLight.getValue(), "0") != 0;
    config.node_id.trim();
    config.mqtt_host.trim();
    config.mqtt_user.trim();
    saveConfig(config);
  }
  return connected;
}

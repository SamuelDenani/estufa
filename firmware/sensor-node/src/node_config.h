// Node settings kept in NVS. Wi-Fi credentials are stored by the ESP32 Wi-Fi
// stack itself; everything else lives in the "node" Preferences namespace.
#pragma once

#include <Arduino.h>

struct NodeConfig {
  String node_id;
  String mqtt_host;
  uint16_t mqtt_port = 1883;
  String mqtt_user;  // defaults to node_id, which the broker ACL expects
  String mqtt_pass;
  uint8_t dht_type = 22;
  bool has_light = true;

  bool isComplete() const { return node_id.length() > 0 && mqtt_host.length() > 0; }
  const String& mqttUser() const { return mqtt_user.length() > 0 ? mqtt_user : node_id; }
};

void loadConfig(NodeConfig& config);
void saveConfig(const NodeConfig& config);

// Runs WiFiManager. With force=true the portal opens even if Wi-Fi works;
// otherwise it opens only when the stored network cannot be joined.
// Returns true when Wi-Fi is connected afterwards.
bool runConfigPortal(NodeConfig& config, bool force);

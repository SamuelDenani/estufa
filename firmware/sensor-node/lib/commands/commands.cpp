#include "commands.h"

#include <ArduinoJson.h>

namespace commands {

Command parse(const std::string& payload) {
  Command command;
  JsonDocument doc;
  if (deserializeJson(doc, payload)) {
    command.error = "invalid json";
    return command;
  }
  const char* cmd = doc["cmd"] | "";
  if (std::string(cmd) != "calibrate_soil") {
    command.error = "unknown cmd";
    return command;
  }
  const std::string point = doc["point"] | "";
  if (point == "dry") {
    command.point = Point::kDry;
  } else if (point == "wet") {
    command.point = Point::kWet;
  } else {
    command.error = "point must be dry or wet";
    return command;
  }
  command.type = Type::kCalibrateSoil;
  return command;
}

std::string ackJson(const std::string& cmd, const std::string& point, bool ok, int raw,
                    const std::string& error) {
  JsonDocument doc;
  doc["cmd"] = cmd;
  doc["point"] = point;
  doc["ok"] = ok;
  if (raw >= 0) {
    doc["raw"] = raw;
  } else {
    doc["raw"] = nullptr;
  }
  if (!error.empty()) doc["error"] = error;
  std::string out;
  serializeJson(doc, out);
  return out;
}

}  // namespace commands

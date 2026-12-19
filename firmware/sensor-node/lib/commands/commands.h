// Commands received on greenhouse/<node_id>/cmd. Pure C++ for host tests.
#pragma once

#include <string>

namespace commands {

enum class Type { kUnknown, kCalibrateSoil };
enum class Point { kNone, kDry, kWet };

struct Command {
  Type type = Type::kUnknown;
  Point point = Point::kNone;
  std::string error;  // filled when the payload is rejected
};

// {"cmd":"calibrate_soil","point":"dry"} or "wet".
Command parse(const std::string& payload);

// Reply published on greenhouse/<node_id>/ack.
std::string ackJson(const std::string& cmd, const std::string& point, bool ok, int raw,
                    const std::string& error);

}  // namespace commands

#include <Arduino.h>

void setup() {
  Serial.begin(115200);
  Serial.println("camera-node boot");
}

void loop() {
  delay(1000);
}

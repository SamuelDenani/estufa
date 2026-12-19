#!/bin/sh
# Builds the password file in tmpfs from MQTT_USERS and starts Mosquitto.
# MQTT_USERS is a space-separated list of user:password pairs.
set -eu

passwd_file=/run/mosquitto/passwd

if [ -z "${MQTT_USERS:-}" ]; then
  echo "MQTT_USERS is empty, refusing to start without users" >&2
  exit 1
fi

umask 077
: > "$passwd_file"
for pair in $MQTT_USERS; do
  user=${pair%%:*}
  pass=${pair#*:}
  if [ -z "$user" ] || [ "$user" = "$pair" ] || [ -z "$pass" ]; then
    echo "bad entry in MQTT_USERS (expected user:password)" >&2
    exit 1
  fi
  mosquitto_passwd -b "$passwd_file" "$user" "$pass"
done
chown mosquitto:mosquitto /run/mosquitto "$passwd_file"
chmod 0700 "$passwd_file"
unset MQTT_USERS

exec mosquitto -c /mosquitto/config/mosquitto.conf

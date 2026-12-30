#!/bin/sh
# Builds the password file in tmpfs from MQTT_USERS and starts Mosquitto.
# MQTT_USERS is a space-separated list of user:password pairs. A user with no
# password yet is left out, so it can't log in.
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
  if [ -z "$user" ] || [ "$user" = "$pair" ]; then
    echo "bad entry in MQTT_USERS (expected user:password)" >&2
    exit 1
  fi
  if [ -z "$pass" ]; then
    echo "no password for $user, left out" >&2
    continue
  fi
  mosquitto_passwd -b "$passwd_file" "$user" "$pass"
done
if [ ! -s "$passwd_file" ]; then
  echo "no user has a password, refusing to start" >&2
  exit 1
fi
chown mosquitto:mosquitto /run/mosquitto "$passwd_file"
chmod 0700 "$passwd_file"
unset MQTT_USERS

exec mosquitto -c /mosquitto/config/mosquitto.conf

#!/usr/bin/env bash
# Starts ntfy with the same auth setup as compose.yaml (declared users, ACL,
# token, deny-all) for tests. Prints NTFY_TEST_* lines with throwaway values.
set -euo pipefail

phone_pw=$(openssl rand -hex 12)
core_pw=$(openssl rand -hex 12)
phone_hash=$(htpasswd -nbBC 10 phone "$phone_pw" | cut -d: -f2-)
core_hash=$(htpasswd -nbBC 10 core "$core_pw" | cut -d: -f2-)
token="tk_$(openssl rand -hex 16 | cut -c1-29)"

docker run -d --name ntfy -p 8090:80 \
  -e NTFY_BASE_URL=http://127.0.0.1:8090 \
  -e NTFY_LISTEN_HTTP=:80 \
  -e NTFY_CACHE_FILE=/var/cache/ntfy/cache.db \
  -e NTFY_AUTH_FILE=/run/ntfy/user.db \
  -e NTFY_AUTH_DEFAULT_ACCESS=deny-all \
  -e NTFY_AUTH_USERS="phone:${phone_hash}:user,core:${core_hash}:user" \
  -e NTFY_AUTH_ACCESS="core:greenhouse:wo,phone:greenhouse:ro" \
  -e NTFY_AUTH_TOKENS="core:${token}:greenhouse-core" \
  --tmpfs /run/ntfy:mode=0777 --tmpfs /var/cache/ntfy:mode=0777 \
  binwiederhier/ntfy:v2.38.4 serve >/dev/null

for _ in $(seq 1 30); do
  if curl -fsS http://127.0.0.1:8090/v1/health >/dev/null 2>&1; then
    echo "NTFY_TEST_URL=http://127.0.0.1:8090"
    echo "NTFY_TEST_TOKEN=$token"
    echo "NTFY_TEST_PHONE_PASSWORD=$phone_pw"
    exit 0
  fi
  sleep 1
done
docker logs ntfy >&2
exit 1

#!/usr/bin/env bash
# Starts PostgreSQL and Mosquitto in Docker, runs the tests, removes both.
set -euo pipefail
cd "$(dirname "$0")/.."
trap 'docker rm -f ds-pg ds-mqtt >/dev/null 2>&1' EXIT
printf 'listener 18830 127.0.0.1\nallow_anonymous true\n' > /tmp/ds-mosquitto.conf  # local test only
docker run -d --name ds-pg --network host -e POSTGRES_PASSWORD=test -e PGPORT=15432 postgres:18-alpine >/dev/null
docker run -d --name ds-mqtt --network host -v /tmp/ds-mosquitto.conf:/mosquitto/config/mosquitto.conf:ro eclipse-mosquitto:2 >/dev/null
export DATABASE_URL='postgres://postgres:test@127.0.0.1:15432/postgres' MQTT_URL='tcp://127.0.0.1:18830'
for _ in $(seq 60); do docker exec -i ds-pg psql -h 127.0.0.1 -U postgres -qc 'SELECT 1' >/dev/null 2>&1 && break; sleep 1; done
docker exec -i ds-pg psql -h 127.0.0.1 -U postgres -q -v ON_ERROR_STOP=1 < schema.sql
go test -race -count=1 -v ./...
docker exec ds-pg postgres --version; docker exec ds-mqtt mosquitto -h | sed -n 1p || true

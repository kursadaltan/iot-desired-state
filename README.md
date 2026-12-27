# iot-desired-state

Keeps device settings in sync over MQTT without a command queue: the backend stores the desired state with a version, the device reports the last version it processed, and the backend resends when they differ.

Companion to **"IoT Backend Architecture: What to Add at 1,000, 100,000 and 1 Million Devices"** — https://www.iotmer.com/en/blog/iot-backend-architecture/

> **Status (2026-12-27):** backend tests pass with the race detector against PostgreSQL 18.7 and Mosquitto 2.1.4, using a simulated device. The firmware in `device/` compiles for ESP32-C3 on ESP-IDF v6.0.3 with IOTMER SDK 0.3.7. It has not been run on a board.

- `schema.sql`, `state.go` — table and backend logic (Go)
- `state_test.go`, `test/run.sh` — end-to-end tests; needs Docker and Go
- `device/` — ESP-IDF project using the [IOTMER SDK](https://github.com/iotmertech/iotmer-sdk-esp-idf)

| Topic | Direction | Payload |
|---|---|---|
| `{tenant}/{device}/cmd` | backend to device | `{"v":7,"desired":{"setpoint":21.5}}` |
| `{tenant}/{device}/state` | device to backend | `{"v":7,"reported":{"setpoint":21.5}}` |

Run the tests: `bash test/run.sh`

Limits: for settings, not one-time actions. Messages from one device must be processed in order. The test broker allows anonymous clients on localhost; a real one needs TLS and per-device access rules.

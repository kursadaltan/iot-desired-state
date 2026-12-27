# iot-desired-state

Keeps device settings in sync over MQTT without a command queue: the backend stores the desired state with a version, the device reports the last version it processed, and the backend resends when they differ.

Companion to **"IoT Backend Architecture: What to Add at 1,000, 100,000 and 1 Million Devices"** — https://www.iotmer.com/en/blog/iot-backend-architecture/

Tested with PostgreSQL 18 and Mosquitto 2.1, using a simulated device.

The firmware in `device/` builds for ESP32-C3 with ESP-IDF v6.0 and IOTMER SDK 0.3.7.

- `schema.sql`, `state.go` — table and backend logic (Go)
- `state_test.go`, `test/run.sh` — end-to-end tests; needs Docker and Go
- `device/` — ESP-IDF project using the [IOTMER SDK](https://github.com/iotmertech/iotmer-sdk-esp-idf)

| Topic | Direction | Payload |
|---|---|---|
| `{tenant}/{device}/cmd` | backend to device | `{"v":7,"desired":{"setpoint":21.5}}` |
| `{tenant}/{device}/state` | device to backend | `{"v":7,"reported":{"setpoint":21.5}}` |

Run the tests: `bash test/run.sh`

Limits: for settings, not one-time actions. Messages from one device must be processed in order. The test broker allows anonymous clients on localhost; a real one needs TLS and per-device access rules.

## Use it with IOTMER

This example is the settings part of an IoT backend. [IOTMER](https://www.iotmer.com/en/) provides the rest: a managed MQTT broker, per-device credentials, telemetry storage, and firmware updates with staged rollout. The firmware in `device/` already uses the [IOTMER SDK](https://github.com/iotmertech/iotmer-sdk-esp-idf), which adds TLS, broker failover and random reconnect delays.

Free for up to 100 devices, then pay as you go or dedicated infrastructure: [plans](https://www.iotmer.com/en/pricing/).

![Overview of an IoT backend: what to add from the first device, around 100,000 and around 1 million devices, and the IOTMER plans](docs/architecture-overview.png)

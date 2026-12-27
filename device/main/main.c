/*
 * Device side of the desired-state pattern, on the IOTMER ESP-IDF SDK.
 * State lives in RAM on purpose: after a reboot the device reports v=0 and the
 * backend sends the current settings again.
 */
#include <inttypes.h>
#include <stdio.h>

#include "cJSON.h"
#include "esp_log.h"
#include "freertos/FreeRTOS.h"
#include "freertos/semphr.h"
#include "freertos/task.h"
#include "nvs_flash.h"

#include "iotmer_client.h"

static const char *TAG = "desired_state";

static SemaphoreHandle_t s_lock;
static int64_t s_version; /* last desired version processed */
static double s_setpoint = 20.0;

static void report_state(iotmer_client_t *client)
{
    char json[96];
    xSemaphoreTake(s_lock, portMAX_DELAY);
    snprintf(json, sizeof(json), "{\"v\":%" PRId64 ",\"reported\":{\"setpoint\":%.1f}}",
             s_version, s_setpoint);
    xSemaphoreGive(s_lock);
    (void)iotmer_state_publish(client, json);
}

static void on_command(const char *topic, const char *payload, int len, void *ctx)
{
    (void)topic;
    cJSON *msg = cJSON_ParseWithLength(payload, len);
    const cJSON *v = cJSON_GetObjectItem(msg, "v");
    const cJSON *sp = cJSON_GetObjectItem(cJSON_GetObjectItem(msg, "desired"), "setpoint");

    if (cJSON_IsNumber(v)) {
        xSemaphoreTake(s_lock, portMAX_DELAY);
        if ((int64_t)v->valuedouble >= s_version) { /* an older version is stale: skip it */
            s_version = (int64_t)v->valuedouble;
            if (cJSON_IsNumber(sp) && sp->valuedouble >= 5 && sp->valuedouble <= 30) {
                s_setpoint = sp->valuedouble; /* the device enforces its own limits */
            }
        }
        xSemaphoreGive(s_lock);
        report_state(ctx);
    }
    cJSON_Delete(msg);
}

static void on_connected(iotmer_client_t *client, void *user_ctx)
{
    (void)user_ctx;
    report_state(client);
}

void app_main(void)
{
    static iotmer_client_t client;

    ESP_ERROR_CHECK(nvs_flash_init());
    s_lock = xSemaphoreCreateMutex();

    iotmer_config_t cfg = IOTMER_CONFIG_DEFAULT();
    cfg.on_connected = on_connected;
    cfg.presence_lwt_enable = true;

    ESP_ERROR_CHECK(iotmer_init(&client, &cfg));
    ESP_ERROR_CHECK(iotmer_subscribe_commands(&client, on_command, &client));
    ESP_ERROR_CHECK(iotmer_connect(&client));
    ESP_LOGI(TAG, "started");

    for (;;) {
        vTaskDelay(pdMS_TO_TICKS(5 * 60 * 1000));
        report_state(&client); /* repairs a command lost while online */
    }
}

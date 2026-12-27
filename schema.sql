CREATE TABLE device_state (
    tenant           text        NOT NULL,
    device           text        NOT NULL,
    desired          jsonb       NOT NULL DEFAULT '{}',
    desired_version  bigint      NOT NULL DEFAULT 0,
    reported         jsonb       NOT NULL DEFAULT '{}',
    reported_version bigint      NOT NULL DEFAULT 0,
    reported_at      timestamptz,
    PRIMARY KEY (tenant, device)
);

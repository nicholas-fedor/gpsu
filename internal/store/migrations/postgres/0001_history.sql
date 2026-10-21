-- Every control tick, one row per server and tick. Temperatures, power, and
-- the decision are NULL when the sensors could not be read. command_percent is
-- NULL unless the mode is manual. In observe mode, the command never reached
-- the fans, so command_percent says nothing about the measured temperatures.
CREATE TABLE samples (
    server          TEXT             NOT NULL,
    time_ms         BIGINT           NOT NULL,
    cpu_max         DOUBLE PRECISION,
    cpu_avg         DOUBLE PRECISION,
    inlet           DOUBLE PRECISION,
    exhaust         DOUBLE PRECISION,
    power_watts     DOUBLE PRECISION,
    fan_rpm         DOUBLE PRECISION,
    control_temp    DOUBLE PRECISION,
    policy_percent  DOUBLE PRECISION,
    command_percent INTEGER,
    mode            TEXT             NOT NULL,
    reason          TEXT             NOT NULL,
    read_ok         BOOLEAN          NOT NULL,
    send_ok         BOOLEAN          NOT NULL,
    sent            BOOLEAN          NOT NULL,
    observe         BOOLEAN          NOT NULL,
    PRIMARY KEY (server, time_ms)
);

-- Five-minute summaries of samples, kept longer than the samples.
-- bucket_ms is the start of the bucket. Averages and the maximum skip NULLs.
CREATE TABLE sample_rollups (
    server          TEXT             NOT NULL,
    bucket_ms       BIGINT           NOT NULL,
    samples         INTEGER          NOT NULL,
    cpu_max         DOUBLE PRECISION,
    cpu_avg         DOUBLE PRECISION,
    inlet           DOUBLE PRECISION,
    exhaust         DOUBLE PRECISION,
    power_watts     DOUBLE PRECISION,
    fan_rpm         DOUBLE PRECISION,
    command_percent DOUBLE PRECISION,
    manual_ticks    INTEGER          NOT NULL,
    failed_ticks    INTEGER          NOT NULL,
    PRIMARY KEY (server, bucket_ms)
);

-- What happened and who did it: the daemon starting and stopping, and the
-- actions of signed-in users.
CREATE TABLE audit (
    id      BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    time_ms BIGINT NOT NULL,
    actor   TEXT   NOT NULL,
    action  TEXT   NOT NULL,
    server  TEXT   NOT NULL DEFAULT '',
    detail  TEXT   NOT NULL DEFAULT ''
);

CREATE INDEX audit_time ON audit (time_ms);

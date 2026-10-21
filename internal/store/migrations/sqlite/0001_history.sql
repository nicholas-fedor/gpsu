-- Every control tick, one row per server and tick. Temperatures, power, and
-- the decision are NULL when the sensors could not be read. command_percent is
-- NULL unless the mode is manual. In observe mode, the command never reached
-- the fans, so command_percent says nothing about the measured temperatures.
CREATE TABLE samples (
    server          TEXT    NOT NULL,
    time_ms         INTEGER NOT NULL,
    cpu_max         REAL,
    cpu_avg         REAL,
    inlet           REAL,
    exhaust         REAL,
    power_watts     REAL,
    fan_rpm         REAL,
    control_temp    REAL,
    policy_percent  REAL,
    command_percent INTEGER,
    mode            TEXT    NOT NULL,
    reason          TEXT    NOT NULL,
    read_ok         INTEGER NOT NULL,
    send_ok         INTEGER NOT NULL,
    sent            INTEGER NOT NULL,
    observe         INTEGER NOT NULL,
    PRIMARY KEY (server, time_ms)
) STRICT, WITHOUT ROWID;

-- Five-minute summaries of samples, kept longer than the samples.
-- bucket_ms is the start of the bucket. Averages and the maximum skip NULLs.
CREATE TABLE sample_rollups (
    server          TEXT    NOT NULL,
    bucket_ms       INTEGER NOT NULL,
    samples         INTEGER NOT NULL,
    cpu_max         REAL,
    cpu_avg         REAL,
    inlet           REAL,
    exhaust         REAL,
    power_watts     REAL,
    fan_rpm         REAL,
    command_percent REAL,
    manual_ticks    INTEGER NOT NULL,
    failed_ticks    INTEGER NOT NULL,
    PRIMARY KEY (server, bucket_ms)
) STRICT, WITHOUT ROWID;

-- What happened and who did it: the daemon starting and stopping, and the
-- actions of signed-in users.
CREATE TABLE audit (
    id      INTEGER PRIMARY KEY,
    time_ms INTEGER NOT NULL,
    actor   TEXT    NOT NULL,
    action  TEXT    NOT NULL,
    server  TEXT    NOT NULL DEFAULT '',
    detail  TEXT    NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX audit_time ON audit (time_ms);

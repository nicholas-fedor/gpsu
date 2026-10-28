-- Every control tick, one row per server and tick. Temperatures, power, and
-- the decision are NULL when the sensors could not be read. command_percent is
-- NULL unless the mode is manual. In passive mode, the command never reached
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
    passive         BOOLEAN          NOT NULL,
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

-- Web sessions. value is the session middleware's encoded data. expires_ms is
-- when the session expires, or 0 for never.
CREATE TABLE sessions (
    key        TEXT   PRIMARY KEY,
    value      BYTEA  NOT NULL,
    expires_ms BIGINT NOT NULL
);

CREATE INDEX sessions_expiry ON sessions (expires_ms);

-- Each server's active override, so it survives a restart until it expires.
CREATE TABLE overrides (
    server     TEXT             PRIMARY KEY,
    kind       TEXT             NOT NULL,
    percent    DOUBLE PRECISION NOT NULL,
    expires_ms BIGINT           NOT NULL,
    actor      TEXT             NOT NULL
);

-- Everyone who has signed in. group_role is the role the identity provider's
-- groups gave at the last sign-in or token. role_override is the role an
-- admin set in gpsu, and it wins when set. Either is '' for none.
-- not_before_ms ends every login and token issued before it.
CREATE TABLE users (
    subject       TEXT    PRIMARY KEY,
    name          TEXT    NOT NULL,
    email         TEXT    NOT NULL,
    group_role    TEXT    NOT NULL DEFAULT '',
    role_override TEXT    NOT NULL DEFAULT '',
    disabled      BOOLEAN NOT NULL DEFAULT FALSE,
    not_before_ms BIGINT  NOT NULL DEFAULT 0,
    created_ms    BIGINT  NOT NULL,
    last_seen_ms  BIGINT  NOT NULL
);

-- Each browser session and command-line sign-in. id is random and is not the
-- session cookie, so reading this table never yields a usable session.
-- login_key groups a command-line sign-in's refreshed tokens.
CREATE TABLE logins (
    id           TEXT    PRIMARY KEY,
    subject      TEXT    NOT NULL REFERENCES users (subject) ON DELETE CASCADE,
    kind         TEXT    NOT NULL,
    issuer       TEXT    NOT NULL,
    login_key    TEXT    NOT NULL DEFAULT '',
    user_agent   TEXT    NOT NULL DEFAULT '',
    address      TEXT    NOT NULL DEFAULT '',
    created_ms   BIGINT  NOT NULL,
    last_seen_ms BIGINT  NOT NULL,
    expires_ms   BIGINT  NOT NULL,
    revoked      BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE INDEX logins_subject ON logins (subject);
CREATE UNIQUE INDEX logins_cli ON logins (subject, issuer, login_key) WHERE kind = 'cli' AND login_key <> '';

-- Personal API tokens. Only the SHA-256 of each token's secret is kept.
CREATE TABLE api_tokens (
    id           TEXT   PRIMARY KEY,
    subject      TEXT   NOT NULL REFERENCES users (subject) ON DELETE CASCADE,
    name         TEXT   NOT NULL,
    secret_hash  BYTEA  NOT NULL,
    created_ms   BIGINT NOT NULL,
    expires_ms   BIGINT NOT NULL,
    last_used_ms BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX api_tokens_subject ON api_tokens (subject);

-- Local accounts made in the web UI. Accounts from the configuration file are
-- not kept here. password_hash is an Argon2id PHC string. It is '' until the
-- user sets a password through a setup link.
CREATE TABLE local_accounts (
    subject       TEXT   PRIMARY KEY REFERENCES users (subject) ON DELETE CASCADE,
    username      TEXT   NOT NULL UNIQUE,
    password_hash TEXT   NOT NULL DEFAULT '',
    created_by    TEXT   NOT NULL,
    created_ms    BIGINT NOT NULL,
    changed_ms    BIGINT NOT NULL DEFAULT 0
);

-- One-time links that set a local account's password. Only the SHA-256 of
-- each link's secret is kept. An account has at most one link.
CREATE TABLE setup_links (
    subject     TEXT   PRIMARY KEY REFERENCES local_accounts (subject) ON DELETE CASCADE,
    secret_hash BYTEA  NOT NULL UNIQUE,
    created_ms  BIGINT NOT NULL,
    expires_ms  BIGINT NOT NULL
);

-- Every chartable series. A series is one sensor or fan of a server, or a
-- value the controller computed for the whole server. series_key is the
-- sensor number, such as 0x0e. It is '' for a value of the whole server.
-- label is the sensor's name as the BMC reports it.
CREATE TABLE series (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    server     TEXT   NOT NULL,
    metric     TEXT   NOT NULL,
    series_key TEXT   NOT NULL,
    label      TEXT   NOT NULL,
    UNIQUE (server, metric, series_key)
);

-- Each tick's value of every series that read.
CREATE TABLE readings (
    series_id BIGINT           NOT NULL REFERENCES series (id),
    time_ms   BIGINT           NOT NULL,
    value     DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (series_id, time_ms)
);

-- Five-minute summaries of readings, kept longer than the readings.
-- bucket_ms is the start of the bucket, and points how many readings it holds.
CREATE TABLE reading_rollups (
    series_id BIGINT           NOT NULL REFERENCES series (id),
    bucket_ms BIGINT           NOT NULL,
    points    INTEGER          NOT NULL,
    min_value DOUBLE PRECISION NOT NULL,
    avg_value DOUBLE PRECISION NOT NULL,
    max_value DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (series_id, bucket_ms)
);

-- Themes admins added or imported in the web UI. The themes gpsu ships are
-- not kept here. document is a gpsu theme file. source is 'added' or
-- 'imported'.
CREATE TABLE themes (
    id         TEXT   PRIMARY KEY,
    name       TEXT   NOT NULL,
    source     TEXT   NOT NULL,
    document   TEXT   NOT NULL,
    created_ms BIGINT NOT NULL,
    created_by TEXT   NOT NULL,
    updated_ms BIGINT NOT NULL,
    updated_by TEXT   NOT NULL
);

-- No two themes share a name in any case.
CREATE UNIQUE INDEX themes_name ON themes (lower(name));

-- Settings an admin changes in gpsu, each a JSON document under its name. A
-- missing name means gpsu's defaults.
CREATE TABLE settings (
    name       TEXT   PRIMARY KEY,
    value      TEXT   NOT NULL,
    updated_ms BIGINT NOT NULL,
    updated_by TEXT   NOT NULL
);

-- Each user's preferences, a JSON document. A missing row means the defaults.
CREATE TABLE preferences (
    subject    TEXT   PRIMARY KEY REFERENCES users (subject) ON DELETE CASCADE,
    value      TEXT   NOT NULL,
    updated_ms BIGINT NOT NULL
);

-- Each user's dashboards. layout is the widgets as a JSON document. A shared
-- dashboard is also shown to everyone allowed to see shared dashboards.
CREATE TABLE dashboards (
    id         TEXT    PRIMARY KEY,
    owner      TEXT    NOT NULL REFERENCES users (subject) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    shared     BOOLEAN NOT NULL DEFAULT FALSE,
    layout     TEXT    NOT NULL,
    created_ms BIGINT  NOT NULL,
    updated_ms BIGINT  NOT NULL
);

CREATE INDEX dashboards_owner ON dashboards (owner);

-- Each server's curve revisions, oldest first. points is the curve as a JSON
-- list of points. author is the user who made it, or gpsu for a learned one.
-- A restore writes the IDs back, so they may be given.
CREATE TABLE curve_revisions (
    id         BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
    server     TEXT   NOT NULL,
    created_ms BIGINT NOT NULL,
    author     TEXT   NOT NULL,
    reason     TEXT   NOT NULL,
    points     TEXT   NOT NULL
);

CREATE INDEX curve_revisions_server ON curve_revisions (server, id);

-- Which revision each server runs, and how its curve may change. A missing
-- row or a null revision means the curve in the configuration file.
CREATE TABLE curve_states (
    server      TEXT    PRIMARY KEY,
    revision_id BIGINT  REFERENCES curve_revisions (id),
    pinned      BOOLEAN NOT NULL DEFAULT FALSE,
    learning    BOOLEAN NOT NULL DEFAULT FALSE,
    updated_ms  BIGINT  NOT NULL,
    updated_by  TEXT    NOT NULL
);

-- Notification targets set in the web UI. Each URL holds its target's
-- credentials, so it is kept sealed under a key from a file. key_id names
-- that key. id is stable for the target's life, and the sealed URL is bound
-- to it.
CREATE TABLE notification_targets (
    id           TEXT    PRIMARY KEY,
    name         TEXT    NOT NULL UNIQUE,
    enabled      BOOLEAN NOT NULL DEFAULT TRUE,
    min_severity INTEGER NOT NULL,
    display      TEXT    NOT NULL,
    key_id       TEXT    NOT NULL,
    sealed_url   BYTEA   NOT NULL,
    updated_ms   BIGINT  NOT NULL,
    updated_by   TEXT    NOT NULL
);

-- Every notification gpsu sent, and what became of it at each target. It is
-- kept as long as the five-minute summaries. deliveries is a JSON array of
-- each target's name, outcome, and reason. It never holds a URL.
CREATE TABLE notification_history (
    id         TEXT    PRIMARY KEY,
    time_ms    BIGINT  NOT NULL,
    server     TEXT    NOT NULL,
    severity   INTEGER NOT NULL,
    title      TEXT    NOT NULL,
    deliveries TEXT    NOT NULL
);

CREATE INDEX notification_history_time ON notification_history (time_ms);

-- The servers gpsu controls. settings is a JSON document of a server's
-- connection and control settings. It never holds a password. A password
-- typed in is sealed in sealed_password under key_id. A password in Vault is
-- named in settings. key_id is then '' and sealed_password is NULL.
CREATE TABLE servers (
    name            TEXT   PRIMARY KEY,
    settings        TEXT   NOT NULL,
    key_id          TEXT   NOT NULL DEFAULT '',
    sealed_password BYTEA,
    created_ms      BIGINT NOT NULL,
    created_by      TEXT   NOT NULL,
    updated_ms      BIGINT NOT NULL,
    updated_by      TEXT   NOT NULL
);

-- Web sessions. value is the session middleware's encoded data. expires_ms is
-- when the session expires, or 0 for never.
CREATE TABLE sessions (
    key        TEXT   PRIMARY KEY,
    value      BYTEA  NOT NULL,
    expires_ms BIGINT NOT NULL
);

CREATE INDEX sessions_expiry ON sessions (expires_ms);

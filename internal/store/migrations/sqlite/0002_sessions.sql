-- Web sessions. value is the session middleware's encoded data. expires_ms is
-- when the session expires, or 0 for never.
CREATE TABLE sessions (
    key        TEXT    PRIMARY KEY,
    value      BLOB    NOT NULL,
    expires_ms INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE INDEX sessions_expiry ON sessions (expires_ms);

-- Each server's active override, so it survives a restart until it expires.
CREATE TABLE overrides (
    server     TEXT    PRIMARY KEY,
    kind       TEXT    NOT NULL,
    percent    REAL    NOT NULL,
    expires_ms INTEGER NOT NULL,
    actor      TEXT    NOT NULL
) STRICT, WITHOUT ROWID;

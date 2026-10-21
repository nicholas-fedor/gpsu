-- Each server's active override, so it survives a restart until it expires.
CREATE TABLE overrides (
    server     TEXT             PRIMARY KEY,
    kind       TEXT             NOT NULL,
    percent    DOUBLE PRECISION NOT NULL,
    expires_ms BIGINT           NOT NULL,
    actor      TEXT             NOT NULL
);

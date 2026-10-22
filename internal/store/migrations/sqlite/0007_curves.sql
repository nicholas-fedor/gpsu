-- Each server's curve revisions, oldest first. points is the curve as a JSON
-- list of points. author is the user who made it, or gpsu for a learned one.
CREATE TABLE curve_revisions (
    id         INTEGER PRIMARY KEY,
    server     TEXT    NOT NULL,
    created_ms INTEGER NOT NULL,
    author     TEXT    NOT NULL,
    reason     TEXT    NOT NULL,
    points     TEXT    NOT NULL
) STRICT;

CREATE INDEX curve_revisions_server ON curve_revisions (server, id);

-- Which revision each server runs, and how its curve may change. A missing
-- row or a null revision means the curve in the configuration file.
CREATE TABLE curve_states (
    server      TEXT    PRIMARY KEY,
    revision_id INTEGER REFERENCES curve_revisions (id),
    pinned      INTEGER NOT NULL DEFAULT 0,
    learning    INTEGER NOT NULL DEFAULT 0,
    updated_ms  INTEGER NOT NULL,
    updated_by  TEXT    NOT NULL
) STRICT, WITHOUT ROWID;

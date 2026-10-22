-- Settings an admin changes in gpsu, each a JSON document under its name. A
-- missing name means gpsu's defaults.
CREATE TABLE settings (
    name       TEXT    PRIMARY KEY,
    value      TEXT    NOT NULL,
    updated_ms INTEGER NOT NULL,
    updated_by TEXT    NOT NULL
) STRICT, WITHOUT ROWID;

-- Each user's preferences, a JSON document. A missing row means the defaults.
CREATE TABLE preferences (
    subject    TEXT    PRIMARY KEY REFERENCES users (subject) ON DELETE CASCADE,
    value      TEXT    NOT NULL,
    updated_ms INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Each user's dashboards. layout is the widgets as a JSON document. A shared
-- dashboard is also shown to everyone allowed to see shared dashboards.
CREATE TABLE dashboards (
    id         TEXT    PRIMARY KEY,
    owner      TEXT    NOT NULL REFERENCES users (subject) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    shared     INTEGER NOT NULL DEFAULT 0,
    layout     TEXT    NOT NULL,
    created_ms INTEGER NOT NULL,
    updated_ms INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE INDEX dashboards_owner ON dashboards (owner);

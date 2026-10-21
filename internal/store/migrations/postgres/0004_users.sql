-- Everyone who has signed in. group_role is the role the identity provider's
-- groups gave at the last sign-in or token, and role_override the role an
-- admin set in gpsu, which wins when set. Either is '' for none.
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

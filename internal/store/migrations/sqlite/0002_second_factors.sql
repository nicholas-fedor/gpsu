-- The authenticator app of each local account. Its TOTP secret is sealed
-- in sealed_secret under key_id. confirmed_ms is 0 until the user enters a
-- code from the app. Until then the secret only waits to be confirmed.
-- last_step is the last TOTP step used. A code from that step or an earlier
-- one is refused.
CREATE TABLE totp_factors (
    subject       TEXT    PRIMARY KEY REFERENCES local_accounts (subject) ON DELETE CASCADE,
    key_id        TEXT    NOT NULL,
    sealed_secret BLOB    NOT NULL,
    last_step     INTEGER NOT NULL DEFAULT 0,
    created_ms    INTEGER NOT NULL,
    confirmed_ms  INTEGER NOT NULL DEFAULT 0,
    last_used_ms  INTEGER NOT NULL DEFAULT 0
) STRICT, WITHOUT ROWID;

-- One-time recovery codes of each local account. Only the SHA-256 of each
-- code is kept. A code is deleted once used.
CREATE TABLE recovery_codes (
    subject    TEXT    NOT NULL REFERENCES local_accounts (subject) ON DELETE CASCADE,
    code_hash  BLOB    NOT NULL,
    created_ms INTEGER NOT NULL,
    PRIMARY KEY (subject, code_hash)
) STRICT, WITHOUT ROWID;

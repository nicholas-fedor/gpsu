-- The WebAuthn user handle of each local account that has added a passkey.
-- It is 64 random bytes. A passkey sign-in finds its account by it.
CREATE TABLE passkey_handles (
    subject TEXT PRIMARY KEY REFERENCES local_accounts (subject) ON DELETE CASCADE,
    handle  BLOB NOT NULL UNIQUE
) STRICT, WITHOUT ROWID;

-- The passkeys of each local account. id is the credential ID. The
-- credential record is sealed in sealed_credential under key_id.
CREATE TABLE passkeys (
    id                BLOB    PRIMARY KEY,
    subject           TEXT    NOT NULL REFERENCES local_accounts (subject) ON DELETE CASCADE,
    name              TEXT    NOT NULL,
    key_id            TEXT    NOT NULL,
    sealed_credential BLOB    NOT NULL,
    created_ms        INTEGER NOT NULL,
    last_used_ms      INTEGER NOT NULL DEFAULT 0
) STRICT, WITHOUT ROWID;

CREATE INDEX passkeys_subject ON passkeys (subject);

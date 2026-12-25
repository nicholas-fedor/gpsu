-- The iDRACs that haven't taken their fans back since gpsu last set a speed.
-- server is the server that gpsu ran at that address. gpsu resumes handing
-- the fans off when it starts.
CREATE TABLE handoffs (
    address TEXT PRIMARY KEY,
    server  TEXT NOT NULL
) STRICT, WITHOUT ROWID;

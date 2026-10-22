-- Every chartable series. A series is one sensor or fan of a server, or a
-- value the controller computed for the whole server. series_key is the
-- sensor number, such as 0x0e. It is '' for a value of the whole server.
-- label is the sensor's name as the BMC reports it.
CREATE TABLE series (
    id         INTEGER PRIMARY KEY,
    server     TEXT    NOT NULL,
    metric     TEXT    NOT NULL,
    series_key TEXT    NOT NULL,
    label      TEXT    NOT NULL,
    UNIQUE (server, metric, series_key)
) STRICT;

-- Each tick's value of every series that read.
CREATE TABLE readings (
    series_id INTEGER NOT NULL REFERENCES series (id),
    time_ms   INTEGER NOT NULL,
    value     REAL    NOT NULL,
    PRIMARY KEY (series_id, time_ms)
) STRICT, WITHOUT ROWID;

-- Five-minute summaries of readings, kept longer than the readings.
-- bucket_ms is the start of the bucket, and points how many readings it holds.
CREATE TABLE reading_rollups (
    series_id INTEGER NOT NULL REFERENCES series (id),
    bucket_ms INTEGER NOT NULL,
    points    INTEGER NOT NULL,
    min_value REAL    NOT NULL,
    avg_value REAL    NOT NULL,
    max_value REAL    NOT NULL,
    PRIMARY KEY (series_id, bucket_ms)
) STRICT, WITHOUT ROWID;

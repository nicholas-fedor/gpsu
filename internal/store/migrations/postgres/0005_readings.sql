-- Every chartable series. A series is one sensor or fan of a server, or a
-- value the controller computed for the whole server. series_key is the
-- sensor number, such as 0x0e. It is '' for a value of the whole server.
-- label is the sensor's name as the BMC reports it.
CREATE TABLE series (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    server     TEXT   NOT NULL,
    metric     TEXT   NOT NULL,
    series_key TEXT   NOT NULL,
    label      TEXT   NOT NULL,
    UNIQUE (server, metric, series_key)
);

-- Each tick's value of every series that read.
CREATE TABLE readings (
    series_id BIGINT           NOT NULL REFERENCES series (id),
    time_ms   BIGINT           NOT NULL,
    value     DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (series_id, time_ms)
);

-- Five-minute summaries of readings, kept longer than the readings.
-- bucket_ms is the start of the bucket, and points how many readings it holds.
CREATE TABLE reading_rollups (
    series_id BIGINT           NOT NULL REFERENCES series (id),
    bucket_ms BIGINT           NOT NULL,
    points    INTEGER          NOT NULL,
    min_value DOUBLE PRECISION NOT NULL,
    avg_value DOUBLE PRECISION NOT NULL,
    max_value DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (series_id, bucket_ms)
);

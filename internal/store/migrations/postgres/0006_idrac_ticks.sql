-- unsettled is true while a failed command may have changed the fans. A sample
-- stored before this column can't say so.
ALTER TABLE samples ADD COLUMN unsettled BOOLEAN NOT NULL DEFAULT FALSE;

-- idrac_ticks is how many of a summary's samples the iDRAC ran the fans for.
ALTER TABLE sample_rollups ADD COLUMN idrac_ticks INTEGER NOT NULL DEFAULT 0;

-- A summary whose samples are gone can't tell passive mode apart. It counts
-- every sample taken outside manual mode.
UPDATE sample_rollups SET idrac_ticks = samples - manual_ticks;

-- A summary whose samples are all still kept is counted from them. As many
-- samples as it summarized must then be left in its bucket.
UPDATE sample_rollups SET idrac_ticks = (
    SELECT count(*) FILTER (WHERE passive OR (mode = 'auto' AND NOT unsettled)) FROM samples
    WHERE samples.server = sample_rollups.server
        AND samples.time_ms >= sample_rollups.bucket_ms
        AND samples.time_ms < sample_rollups.bucket_ms + 300000
)
WHERE sample_rollups.samples = (
    SELECT count(*) FROM samples
    WHERE samples.server = sample_rollups.server
        AND samples.time_ms >= sample_rollups.bucket_ms
        AND samples.time_ms < sample_rollups.bucket_ms + 300000
);

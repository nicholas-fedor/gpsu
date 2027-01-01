-- idrac_ticks is how many of a summary's samples the iDRAC ran the fans for.
ALTER TABLE sample_rollups ADD COLUMN idrac_ticks INTEGER NOT NULL DEFAULT 0;

-- A summary whose samples are gone can't tell passive mode apart. It counts
-- every sample taken outside manual mode.
UPDATE sample_rollups SET idrac_ticks = samples - manual_ticks;

-- A summary whose samples are all still kept is counted from them. As many
-- samples as it summarized must then be left in its bucket. A command that
-- failed after a good read may have taken the fans from the iDRAC. Its sample
-- doesn't count.
UPDATE sample_rollups SET idrac_ticks = (
    SELECT count(*) FILTER (WHERE passive OR (mode = 'auto' AND (send_ok OR NOT read_ok))) FROM samples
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

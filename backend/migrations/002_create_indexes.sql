CREATE INDEX IF NOT EXISTS idx_logs_timestamp_id
    ON logs (timestamp DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_logs_service_timestamp_id
    ON logs (service, timestamp DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_logs_message_tsv
    ON logs USING GIN (message_tsv);

CREATE INDEX IF NOT EXISTS idx_logs_metadata
    ON logs USING GIN (metadata jsonb_path_ops);

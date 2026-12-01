CREATE TABLE logs (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    timestamp TIMESTAMPTZ NOT NULL,
    ingested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    level TEXT NOT NULL CONSTRAINT chk_logs_level CHECK (level IN ('DEBUG', 'INFO', 'WARN', 'ERROR', 'FATAL')) ,
    service TEXT NOT NULL,
    message TEXT NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    message_tsv TSVECTOR GENERATED ALWAYS AS (to_tsvector('simple', message)) STORED
);

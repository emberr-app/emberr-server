CREATE TABLE IF NOT EXISTS signed_out_devices
(
    token_hash    BYTEA  PRIMARY KEY,
    signed_out_at BIGINT NOT NULL DEFAULT now_utc_micro_seconds(),
    CONSTRAINT signed_out_devices_token_hash_length CHECK (octet_length(token_hash) = 32)
);

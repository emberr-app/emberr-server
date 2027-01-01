CREATE TABLE IF NOT EXISTS beta_waitlist
(
    email_hash            TEXT   PRIMARY KEY,
    encrypted_email       BYTEA  NOT NULL,
    encrypted_email_nonce BYTEA  NOT NULL,
    devices               TEXT[] NOT NULL,
    created_at            BIGINT NOT NULL DEFAULT now_utc_micro_seconds(),
    invited_at            BIGINT
);

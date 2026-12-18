-- +goose Up
CREATE TABLE users (
                       id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
                       email         TEXT        NOT NULL,
                       password_hash TEXT        NOT NULL,
                       created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
                       CONSTRAINT users_email_key UNIQUE (email),
                       CONSTRAINT users_email_lower CHECK (email = lower(email))
);

-- +goose Down
DROP TABLE users;
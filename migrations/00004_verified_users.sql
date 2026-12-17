-- +goose Up
-- Users whose email identity reported verified (identity.user.v1), so a
-- write is allowed before their token catches up.
CREATE TABLE verified_users (
    user_id BIGINT PRIMARY KEY,
    at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE verified_users;

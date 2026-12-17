-- +goose Up
CREATE TABLE labels (
    id    BIGSERIAL PRIMARY KEY,
    name  TEXT NOT NULL,
    color TEXT NOT NULL DEFAULT '#6b7280'
);
CREATE UNIQUE INDEX labels_name_key ON labels (lower(name));

CREATE TABLE post_labels (
    post_id  BIGINT NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    label_id BIGINT NOT NULL REFERENCES labels (id) ON DELETE CASCADE,
    PRIMARY KEY (post_id, label_id)
);
CREATE INDEX post_labels_label_idx ON post_labels (label_id);

CREATE TABLE series (
    id          BIGSERIAL PRIMARY KEY,
    author_id   BIGINT      NOT NULL,
    slug        TEXT        NOT NULL,
    title       TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    version     BIGINT      NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX series_slug_key ON series (slug);
CREATE INDEX series_author_idx ON series (author_id);

CREATE TABLE series_posts (
    series_id BIGINT NOT NULL REFERENCES series (id) ON DELETE CASCADE,
    post_id   BIGINT NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    position  INT    NOT NULL,
    PRIMARY KEY (series_id, post_id)
);
-- A post belongs to at most one series.
CREATE UNIQUE INDEX series_posts_post_key ON series_posts (post_id);

-- +goose Down
DROP TABLE series_posts;
DROP TABLE series;
DROP TABLE post_labels;
DROP TABLE labels;

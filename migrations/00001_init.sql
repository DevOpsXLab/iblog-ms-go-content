-- +goose Up
CREATE TABLE categories (
    id   BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL
);
CREATE UNIQUE INDEX categories_name_key ON categories (lower(name));

-- author_id is an identity user and publication_id a publication; both are
-- plain ids (no FK across services), kept consistent by events.
CREATE TABLE posts (
    id             BIGSERIAL PRIMARY KEY,
    author_id      BIGINT      NOT NULL,
    publication_id BIGINT      NOT NULL DEFAULT 0,
    slug           TEXT        NOT NULL,
    title          TEXT        NOT NULL,
    subtitle       TEXT        NOT NULL DEFAULT '',
    body           TEXT        NOT NULL DEFAULT '',
    cover_url      TEXT        NOT NULL DEFAULT '',
    canonical_url  TEXT        NOT NULL DEFAULT '',
    category_id    BIGINT REFERENCES categories (id) ON DELETE SET NULL,
    tags           TEXT[]      NOT NULL DEFAULT '{}',
    status         TEXT        NOT NULL CHECK (status IN ('draft', 'scheduled', 'published', 'unlisted')),
    publish_at     TIMESTAMPTZ,
    published_at   TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    version        BIGINT      NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX posts_slug_key ON posts (slug);
CREATE INDEX posts_feed_idx ON posts (published_at DESC, id DESC) WHERE status = 'published';
CREATE INDEX posts_author_idx ON posts (author_id, updated_at DESC);
CREATE INDEX posts_publication_idx ON posts (publication_id) WHERE publication_id <> 0;
CREATE INDEX posts_tags_idx ON posts USING GIN (tags);

-- The text before each edit that changed title, subtitle or body.
CREATE TABLE post_revisions (
    post_id    BIGINT      NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    version    BIGINT      NOT NULL,
    title      TEXT        NOT NULL,
    subtitle   TEXT        NOT NULL DEFAULT '',
    body       TEXT        NOT NULL,
    editor_id  BIGINT      NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (post_id, version)
);

CREATE TABLE outbox (
    id           UUID PRIMARY KEY,
    topic        TEXT        NOT NULL,
    key          TEXT        NOT NULL,
    payload      BYTEA       NOT NULL,
    event_type   TEXT        NOT NULL,
    trace_parent TEXT        NOT NULL DEFAULT '',
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX outbox_available_idx ON outbox (available_at);

-- +goose Down
DROP TABLE outbox;
DROP TABLE post_revisions;
DROP TABLE posts;
DROP TABLE categories;

-- +goose Up
ALTER TABLE posts ADD COLUMN search tsvector
    GENERATED ALWAYS AS (to_tsvector('simple', title || ' ' || subtitle || ' ' || body)) STORED;
CREATE INDEX posts_search_idx ON posts USING GIN (search);

-- +goose Down
DROP INDEX posts_search_idx;
ALTER TABLE posts DROP COLUMN search;

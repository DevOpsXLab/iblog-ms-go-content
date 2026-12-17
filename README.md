# content-service

Posts (draft → scheduled → published/unlisted), revisions, categories.

```sh
go run ./cmd/migrate up
go run ./cmd/api
go run ./cmd/worker
```

Env: base env + `JWKS_URL`, `PUBLICATION_GRPC_ADDR`. Produces `content.post.v1`, `content.publish.cmd.v1`; consumes `content.publish.cmd.v1`, `publication.v1`, `account.purge.v1`.


Layout is DDD: `internal/domain` (incl. `domain/shared/{ddd,errs}`), `internal/application`, `internal/infrastructure` (incl. `pgxx`, `kafkax`, `outbox`, `inbox`, ...), `internal/interfaces` (incl. `grpcx`), `internal/app` (incl. `boot`, `config`, `runx`). Contracts (`proto/` → `gen/`, `internal/infrastructure/topics`) come from the `contracts` repo via `contracts/scripts/sync-proto.sh`; do not edit those here.

Labels and series:

- **Labels** are a curated, coloured list.
  - Only admins create or delete them.
  - Whoever may edit a post picks up to 5 labels for it.
  - `ListPosts` can filter by `label_id`, and posts carry `label_ids`.
- **Series** are an author's own posts in order.
  - A post belongs to at most one series; at most 100 posts per series.
  - Edits use an optimistic `version`.
  - Readers see only published parts; the author and admins see all.
  - `GetPostSeries` returns the previous and next part.
  - Deleting a series keeps its posts.
  - A purge removes the author's series.

## Import from a URL

`ImportPost` turns a public web page into a draft: title, subtitle, cover, the article as Markdown, and `canonical_url` pointing back to the page.

The fetcher (`infrastructure/webimport`) protects against SSRF:

- It checks every address at dial time, so it refuses private, loopback, link-local, CGNAT and NAT64 addresses, including after DNS resolution and redirects.
- It follows at most 3 redirects.
- It times out after 10 seconds and reads at most 2 MB.
- It accepts only HTML.

Network errors are not shown to the caller.

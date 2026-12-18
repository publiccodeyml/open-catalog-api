# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed

- The GitHub release page shows the release's section of this changelog.
  The pages of v1.5.0, v1.5.1 and v1.5.2 were published empty.

### Security

- Release binaries and images are built with Go 1.27.5 and
  `golang.org/x/net` v0.64.0. Go 1.27.4 carried known vulnerabilities in
  `net/http`, `net/http/httputil`, `encoding/json` and
  `mime/multipart`. `golang.org/x/net` v0.63.0 spends excessive CPU on
  crafted internationalized domain names (GO-2026-7051), which the API
  reaches when it normalizes software, catalog source and publisher
  URLs on write requests.

## [1.5.2] - 2026-12-15

### Security

- The container image is built on Alpine 3.25. The 1.5.1 image carried
  BusyBox and OpenSSL packages with HIGH severity vulnerabilities
  (CVE-2026-140044, CVE-2026-107494, CVE-2026-124709). The API uses
  neither: it is a static Go binary and does not start the BusyBox HTTP
  server.

## [1.5.1] - 2026-12-09

### Changed

- The API container runs with a read only root filesystem, in the Helm
  chart and in `compose.prod.yml`.
- `POST` and `PATCH` requests without a Content-Type get `415`, like a
  Content-Type that is not JSON. They used to get `400` saying their
  JSON was malformed, while analysis `PATCH` decoded them.

### Fixed

- On SIGTERM the API waits at most 5 seconds for open connections, then
  delivers the pending webhooks and exits. A client that stopped reading
  a response used to hold shutdown for up to 5 minutes, until the
  container was killed and the pending webhooks were lost.
- Software url and aliases, publisher codeHosting, webhook and catalog
  source URLs holding an invisible character such as a zero width space
  or a soft hyphen are rejected with `422`, as sent or percent encoded.
  They used to create a second software or publisher for a URL already
  in the catalog. A `PATCH` keeps such a URL already stored.
- An analysis `PATCH` with a namespace holding `V` or another case of
  `v` but no `v` is refused with `422` like a namespace without `v`.
  It used to be stored without the version readers look up.
- `createdAt` and `updatedAt` in a POST or PATCH response are the
  stored microseconds, the same values a later GET returns, instead of
  the nanoseconds of the server clock.
- Release binaries and images are built with Go 1.27.4 instead of
  1.27.0, which carried known vulnerabilities in `net/http`, HTTP/2,
  `crypto/tls`, `crypto/x509` and `mime/multipart`. The `govulncheck`
  step in CI now scans with the same Go version, so a toolchain with
  known vulnerabilities fails the build.
- `token` followed by an unknown subcommand, such as `token creat`, now
  fails with `unknown command` and exit status 1 instead of printing the
  help on stdout and exiting 0. `token create` refuses positional
  arguments instead of ignoring them, so `token create mysubject` no
  longer creates a token without a subject.
- Requests refused by the rate limiter are counted in
  `http_requests_total` with `status_code="429"` under their route,
  such as `/v1/software/:id`, and `/metrics` no longer counts against
  the scraper's rate limit. The limiter ran before the metrics
  middleware, so refused requests never showed up and a small
  `MAX_REQUESTS` could refuse the scrape. Other requests refused before
  they reach their route, such as a 401 on `/v1/software/:id/webhooks`,
  are now counted under the route as well.
- Upgrading a Helm install with a large `logs` table no longer restarts
  the new pods in a loop. The API migrates the schema before it listens,
  and building the new `logs` search index outlasted the 30 seconds the
  liveness probe allowed, so each restart began the build again. A
  startup probe now gives a new pod `startupTimeoutSeconds` (default
  `600`) to start listening.
- Rollouts and scale downs of the Helm chart no longer refuse requests.
  The API closed its listener on SIGTERM while the Service and ingress
  still routed new connections to the pod. A `preStop` hook now waits
  `shutdownDelaySeconds` (default `5`) first, within the new
  `terminationGracePeriodSeconds` value (default `30`).
- The OpenAPI document allows up to 4096 `validationErrors` and a
  131072 character `detail` in a `422`, up from 10 and 2048. A
  bundle with 12 invalid software IDs got a `422` that broke the
  document.
- `POST` and `PATCH` reject an empty software `vitality` with `422`
  instead of storing `""`, which the OpenAPI document forbids in
  responses. A software already holding `""` fails every `PATCH` until
  it sets a vitality or clears it with `null`.
- `docker compose up` passes `PASETO_KEY` from `.env` to the API, so
  the development setup can accept writes. The README says how to get a
  key and a token for it.
- A `DATABASE_DSN` the API doesn't recognize, such as one with an upper
  case scheme or quotes around it, no longer ends up in the startup
  panic with its password.
- A `page[after]` or `page[before]` cursor whose id holds a NUL
  character gets `422` on every list. PostgreSQL failed with `500`.
- A JSON Patch body that repeats a member name, such as `op` twice, and
  carries a NUL character now gets `422`. It used to skip the NUL check
  and fail with `500` on PostgreSQL.
- An analysis `PATCH` with a lone surrogate escape such as `\ud800` or
  invalid UTF-8 in a string gets `422` on both databases. PostgreSQL
  failed with `500` while SQLite stored it.
- The OpenAPI spec now documents the `401` that the webhook `GET`
  operations send without a token, and the `422` that every list sends
  for a bad `page[size]`, `page[after]` or `page[before]`.
- `POST /v1/bundles` and `PATCH /v1/bundles/{id}` no longer answer `500`
  on PostgreSQL, or link a software that no longer exists on SQLite, when
  `DELETE /v1/software/{id}` removes one of their `softwareIds` at the
  same time. Now the bundle write answers `422` or its link goes with the
  software.
- On PostgreSQL, `GET /v1/logs?filter=` read every log, so a stream of
  anonymous filters held every database connection and other requests
  waited for seconds. A hash index on the log message now serves the
  exact match, and filters share the search limit: at most half the
  connections run a search or a filter at once, and one over that
  answers `503`.
- A list request that repeats a query key, like `?search=a&search=b`,
  gets `prev` and `next` links with the first value. The page used the
  first value but the links carried the last one, so following them
  paged through a different list.
- With `compose.prod.yml` behind a reverse proxy on the host, all
  clients shared one rate limit, because the API saw every request
  come from the proxy. The compose network now has a fixed subnet,
  `172.16.80.0/24`, and `TRUSTED_PROXIES` trusts it by default, so each
  client gets its own limit.
- `helm test` failed in namespaces that enforce the restricted Pod
  Security Standard, because its pod set no security context. It now
  uses the same security settings as the API pod.
- Releases include `checksums.txt.intoto.jsonl`, a signed record of how
  the release files were built. The container image carries a record of
  the same kind. v1.5.0 lacks both because its release workflow failed
  after publishing the release.

### Security

- A `GET` with a body had the body read into memory before any route
  ran, so 300 anonymous connections sending 4 MiB bodies held 2.7 GB.
  A `GET` with a body now gets `400` before the body is read.
- A request the server could not parse got a `400` quoting up to
  400 bytes of it, so behind a proxy an anonymous client read back the
  headers the proxy added. The detail is now a fixed message, and the
  log gets the error without the request.
- A request sent after a delete could change the ID its webhook
  reported, since the event kept a string pointing into the request
  buffer. Any client could make a delete notification name another
  resource with an ID of the same length.
- A failed database query answered 500 without a log line, so an
  outage or a broken query left only bare 500s behind. Every response
  of 500 or more now logs the method, the path and the cause. A failed
  `/readyz` logs why the database is not ready. Clients still get the
  generic message.

## [1.5.0] - 2026-12-09

### Added

- Bundle endpoints at `/v1/bundles` to create, list, read, update and
  delete bundles. A bundle holds up to 255 software.
- An audit stream recording the entity, change, actor and timestamp,
  readable at `GET /v1/events` and `GET /v1/events/:id`.
- `EVENT_RETENTION_DAYS` to purge older audit events at startup and
  daily. It defaults to `365`. Set it to `0` to keep events forever.
- A webhook `format` field accepting `default`, `standard-webhooks`
  and `github`, for the existing payload, Standard Webhooks deliveries
  and GitHub repository dispatches. Existing webhooks keep `default`.
- `GET /v1/publishers/:id/logs` and `POST /v1/publishers/:id/logs`.
- RFC 6902 JSON Patch support on `PATCH /v1/logs/:id`, alongside JSON
  merge patches.
- A security policy, `SECURITY.md`, saying how to report a vulnerability
  privately and which versions get fixes.
- CI checks for the Helm chart with `helm lint` and `kubeconform`, and for
  GitHub Actions workflows with `actionlint`.
- CI checks for the Dockerfiles with `hadolint`, and a weekly `trivy`
  scan of the `main` and `stable` container images for Alpine package
  vulnerabilities.
- `compose.prod.yml` and `.env.example` to run the published image with
  PostgreSQL through Docker Compose.
- A `stable` container image tag, moved by every release that is not a
  prerelease.
- `entityType`, `entityId`, `type` and `actor` filters on `GET /v1/events`.
- An `extraEnv` value on the Helm chart, for environment variables
  without a dedicated chart value.
- `webhook_delivery_failures_total` on `/metrics`, counting failed
  webhook deliveries by `reason`: `transport` when no response arrived,
  `status` for a non-2xx response. It carries no webhook ID or URL.

### Changed

- The project moved from `italia/developers-italia-api` to
  `publiccodeyml/open-catalog-api`. The Go module path, the container
  image `ghcr.io/publiccodeyml/open-catalog-api` and the Helm chart
  `open-catalog-api`, published under
  `ghcr.io/publiccodeyml/open-catalog-api/charts`, use the new name.
  The old image and chart get no new versions. The image runs
  `/usr/local/bin/open-catalog-api` and keeps `developers-italia-api`
  and `software-catalog-api` as links to it.

- Paths are case sensitive. `/V1/Software` and other letter cases of a
  route answer `404` instead of serving the route.

- The rate limit counts IPv6 clients per /64, so a client can no longer
  avoid it by sending each request from a different address of its
  network. IPv4-mapped IPv6 addresses count as their IPv4 address.

- Event creation times are indexed to speed up retention purges and date filters.

- The Helm chart runs the API as UID/GID 10001 with the security defaults
  required by the restricted Pod Security Standard. SQLite storage must
  be writable by that user.
- Requests must finish sending within 30 seconds. Idle keep-alive
  connections close after 120 seconds.
- Responses must be read within 5 minutes, so a client that stops
  reading no longer keeps its response in server memory.
- PostgreSQL connections are limited to 10 per replica and kept open for
  reuse. Set `DATABASE_MAX_CONNECTIONS` to change the limit, and size it
  across all replicas within PostgreSQL's `max_connections`.
- Container builds now use GoReleaser's `dockers_v2` configuration.
- Webhooks targeting RFC 6598 shared address space are now refused.
- Webhooks targeting a NAT64 (`64:ff9b::/96`) or 6to4 (`2002::/16`)
  address are now refused when the embedded IPv4 address is refused.
- Negative `MAX_REQUESTS`, `WEBHOOK_DEBOUNCE_MS`, `WEBHOOK_DEBOUNCE_MAX_MS`
  and `EVENT_RETENTION_DAYS` settings now prevent startup. Use zero to disable
  the corresponding behavior.
- JSON Patch operations on `id`, `createdAt`, `updatedAt` and
  `catalogId` are refused with `422`, as they already were in a JSON
  merge patch. `test` operations on those fields are still allowed.
  An operation on the document root or on a code hosting entry is
  refused too when its value changes one of those fields.
- Every `500` carries the same generic detail. A few answered `db error`.
- The events model no longer has a `deleted_at` column. An existing
  database keeps the column, unused.
- Software URLs and aliases are unique within each catalog instead of
  globally, so several catalogs can list the same repository.
  `GET /v1/software?url=` returns every match across catalogs.
- Prometheus metrics carry `service="open-catalog-api"` instead of the
  path of the running executable, which changed between builds and
  restarts. Update queries and alerts that select the old value.
- `POST` and `PATCH` requests with a Content-Type that is not JSON, such
  as XML or form bodies, are refused with `415`. They used to be decoded
  without the unknown field check.

### Removed

- `PATCH /v1/webhooks/:id`. Delete the webhook and create a new one
  instead of updating it. Changing its URL used to keep the secret
  and send it to the new host.

### Fixed

- On PostgreSQL, the software and publisher lists of a catalog read the
  whole table when the catalog was newer than most rows, as one added
  to a running instance is. Both tables now index `catalog_id` with the
  creation order, so these lists take a few index pages.
- On PostgreSQL, a running API keeps reading a table after another
  instance adds a column to it, as a newer release does at startup
  during a rolling update. Prepared statements kept the old columns and
  every read of that table failed with `cached plan must not change
  result type` until a restart. Queries are now described each time
  they run, which costs one more round trip. A `default_query_exec_mode`
  in `DATABASE_DSN` takes precedence.
- A JSON Patch `test` operation whose value is an array holding `null`
  gets `422` instead of `500`. The JSON Patch library panicked comparing
  the null item.
- `PATCH` rejects an empty software `publiccodeYml`, catalog
  `alternativeId`, publisher `description` and publisher `alternativeId`
  with `422`, as POST does, instead of storing `""`. A row already
  holding `""` in one of these fields fails every `PATCH` until it sets
  a value for that field.
- Software url and aliases, publisher codeHosting, webhook and catalog
  source URLs containing whitespace are rejected with `422`. A trailing
  space used to pass and was stored as `%20`, creating a second software
  or publisher for a URL already in the catalog.
- `PATCH /v1/software/:id` and `PATCH /v1/publishers/:id` reject an
  alias or a codeHosting url repeated after normalization with `422`, as
  POST does, instead of keeping one of the entries. A stored software or
  publisher holding such a repeat must drop it in the same PATCH.
- `docker compose up` starts the API only once PostgreSQL accepts
  connections, instead of letting it crash on startup.
- The OpenAPI JSON Patch schema now lists the `move` and `copy`
  operations, which the API already accepted.
- The OpenAPI spec now documents the `url` filter on
  `GET /v1/catalogs/{catalogId}/software`, which the API already applied.
- The OpenAPI spec now accepts a publisher `alternativeId` in the path of
  `/v1/publishers/{publisherId}`, which the API already resolved.
- The OpenAPI spec now documents the `Retry-After` header on `429`
  responses, which the API already sent.
- The OpenAPI spec now documents the `400` that every operation sends for
  a NUL or invalid UTF-8 byte in the query.
- Webhook events from requests still running during shutdown are drained before exit.
- List requests with both `page[after]` and `page[before]` return `422`
  instead of ignoring `page[before]`.
- An analysis namespace nested more than 1000 levels deep made
  `PATCH /v1/software/{id}/analysis` and `PATCH /v1/catalogs/{id}/analysis`
  answer `500` on SQLite. Namespaces may now nest at most 64 objects and
  arrays, and deeper ones get `422` on both databases.
- An analysis number outside the PostgreSQL `numeric` range, such as
  `1e131072`, made the analysis `PATCH` answer `500` on PostgreSQL.
  Numbers must now fit a float64, with an exponent between -16383 and
  16383 and at most 16383 digits after the decimal point, and others get
  `422` on both databases.
- The analysis of a software or catalog grew without limit when each
  `PATCH` added a new namespace. A merged document larger than 1 MiB is
  now rejected with `422` and nothing is written. Patches that only remove
  namespaces are still accepted.
- Publisher routes now decode a percent encoded `alternativeId` in the
  path, so a publisher whose `alternativeId` has a space or a non ASCII
  letter can be read, updated and deleted by it.
- URL length limits apply to the URL as stored, after normalization
  percent-encodes non ASCII letters and spaces. A software or publisher
  created with such a URL could grow past the limit and then fail every
  PATCH with `422`.
- A NUL character (U+0000) in a request body string now gets `422`, and
  one in the path or a query parameter gets `400`. On PostgreSQL these
  requests answered `500`, including reads that need no token.
- A path that is not valid UTF-8 once percent-decoded, such as `%ff`,
  now gets `404`, and such a query parameter name or value gets `400`.
  On PostgreSQL these requests answered `500`, including reads that
  need no token.
- `POST /v1/catalogs` and `PATCH /v1/catalogs/{id}` return `409` when
  `alternativeId` is the `id` of another catalog, as publishers already
  did. Requests for that `id` reached the catalog holding it as
  `alternativeId` instead.
- `PATCH /v1/catalogs/{id}` returns `422` when it sets `alternativeId`
  to `∅` on a catalog that is not the root. The catalog took the place
  of the root, its writes went to the root, and it could not go back.
- `DELETE /v1/catalogs/{id}` no longer succeeds alongside a concurrent
  create of software, a publisher or a log in that catalog. The new
  resource kept the id of the deleted catalog. Now the delete answers
  `409` or the create answers `404`.
- `DELETE /v1/software/{id}` and `DELETE /v1/publishers/{id}` no longer
  leave behind a log or webhook created on the same resource at the same
  time. It kept the id of the deleted resource and stayed listed. Now the
  create answers `404` or its log or webhook goes with the resource.
- `TRUSTED_PROXIES` ignores spaces around its entries, and the API
  refuses to start on an entry that is not an IP address or a CIDR. A
  padded entry, a hostname or a bad CIDR never matched the proxy, so
  every client behind it shared one rate limit.
- On PostgreSQL, `GET /v1/logs?search=` read every log when the term
  matched none, so a stream of anonymous searches held every database
  connection and other requests waited. A trigram index on the log
  message now serves the search, created at startup with the `pg_trgm`
  extension. Searches the index can't narrow, like a term with fewer
  than three letters, still read every log, so at most half the
  connections run a search at once and a search over that answers `503`.

- Publisher PATCH responses include stored timestamps and the default group flag
  for newly added code hosting entries.

- JSON Patch documents that add unknown members, or members with a
  different casing, now return `422` instead of being silently dropped or
  overwriting server owned fields.

- Unknown `entityType` filters on `GET /v1/events` now return `422`.

- Event and webhook reads require a token with any path casing.

- `token create` uses `PASETO_KEY` when `--key` is empty instead of
  generating a random key that the running API cannot use. Invalid
  environment keys are rejected with an error naming `PASETO_KEY`.

- Pagination links preserve encoded query names instead of turning them
  into extra filters.

- Analysis PATCH requests can remove a namespace by setting it to null.

- Bundle requests with duplicate `softwareIds` now return 422 with an
  error saying the list contains duplicates.
- Rejected webhook URLs now explain that HTTPS, a public address and no
  credentials are required. The OpenAPI spec documents these restrictions.
- A request body with a field of the wrong type now gets a `400` that
  names the field, like `wrong type for /active`, instead of `invalid or
  malformed JSON`.
- Request validation now follows the OpenAPI length and list size limits.
  Log messages can be a single character.
- The OpenAPI `Software` schema now allows a null `vitality` and an empty
  `aliases` list, matching the values returned by the API.
- `helm upgrade` now restarts the API pods when it changes `databaseDSN`
  or `pasetoKey` in the Secret generated by the chart.
- Catalog reads, updates, deletions and analysis requests now resolve
  alternative IDs containing percent escapes correctly.
- Software URLs containing quotes or backslashes now round trip correctly
  in JSON responses.
- JSON Patch writes to software and catalog `analysis` now return `422`
  instead of silently discarding the value. Use the dedicated analysis
  endpoints.
- Software aliases now keep the same URL order in responses and JSON Patch
  documents, so operations by index affect the expected alias.
- Deleting a publisher or software now removes its resource webhooks while
  preserving delivery of the final delete event.
- Startup now removes the webhooks, and their secrets, that an earlier
  version kept for deleted publishers and software.
- Startup now removes the logs that an earlier version kept for deleted
  publishers, software and catalogs, so `GET /logs` stops listing them.
- `token create` now rejects negative `--expiry` durations instead of
  creating a token without expiration. Zero still means never expires.
- Rate limited requests got a plain text `429` body. They now get the
  `application/problem+json` document the OpenAPI spec declares, and the
  `401` problem document carries the required `detail`.
- Software creation rejects aliases that normalize to the canonical URL or
  to another alias with `422` naming the alias, instead of `409`.
- Publisher creation rejects `codeHosting` URLs that normalize to another
  entry with `422` naming the URL, instead of `409`.
- Catalog POST and PATCH requests reject duplicate source URLs after
  normalization with `422`, preventing sources that cannot be fully removed
  by a later patch.
- Deleting a catalog did not delete its logs.
- Requests whose path and query joined to the same text, like
  `/v1/publishers/a?b` and `/v1/publishers/ab`, could get each other's
  cached response.
- `PATCH /v1/publishers/{publisherId}` ignored the `group` flag of
  `codeHosting` entries, and new entries always became groups.
- Token creation output now states that a token authorizes every authenticated
  API operation instead of listing an incomplete set of permissions.
- The weekly fuzz job now reports errors when listing Go packages or their
  fuzz test functions (`Fuzz...`).
- `?search` on a list other than the logs answered `500`. The parameter
  is now ignored there.
- `%`, `_` and `\` in `?search` on the logs now match literally. `%` and
  `_` matched any characters, so `search=%` returned every log.
- The Helm chart now renders a valid `autoscaling/v2` HPA and quotes the
  numeric `MAX_REQUESTS` environment value.
- Concurrent `PATCH` requests to the `analysis` endpoint of the same software
  or catalog no longer discard namespaces written by other scanners.
- A JSON Patch replacing the `id` of a software answered `200` but did
  not save the software.
- A JSON Patch could store a malformed URL or email. The patched entity
  now goes through the same validation as a `POST`.
- A `DELETE` of a missing software answered `404` but still recorded a
  delete event and notified the webhooks.
- Two concurrent `DELETE` of the same software or publisher both
  answered `204` and recorded two delete events.
- The event recorded by an analysis `PATCH` had no actor.
- `?from` and `?to` refused RFC 3339 values with a zone offset.
- `?from` and `?to` were ignored on the per entity log lists and on the
  webhook lists, although the OpenAPI spec declares them there.
- Catalogs, bundles and webhooks wrote no event to the audit trail.
- A webhook `POST` with the url of an existing one answered `500` instead
  of `409`.
- The `409` for a duplicate catalog `alternativeId` now names the field.
- An error the API did not classify answered `404` with the raw error
  text. It is now a `500` with a generic detail.
- Deleting a publisher or software did not delete its logs.
- The `filter` parameter of `GET /v1/logs` was missing from the OpenAPI
  spec, and the README named a Go version older than the one required.
- The sources of a patched catalog were returned in a random order.
- A `PATCH` on the analysis of a software or catalog that rolled back
  still notified the webhooks of an update that never happened.
- On SQLite, a stored analysis namespace that was not a JSON object
  made every later `PATCH` on that row answer `500`.
- A `PATCH` on the analysis dropped a namespace that another writer had
  changed since the client read it.
- An empty `PATCH` on the analysis recorded an update event and fired
  the webhooks.
- On shutdown, the process could exit before delivering the webhooks of
  events still in the debounce queue.
- Two concurrent `PATCH` requests on the same software, publisher,
  catalog, bundle or log both answered `200`, but the later one put back
  the fields the earlier one had changed. A JSON Patch `test` operation
  now also checks the stored row.
- A JSON Patch on a log that changed its `entity` answered `200` with the
  new value, while the database kept the old one. It now gets `422`.
- `GET /v1/logs?search=` missed a log when the term had an uppercase
  accented letter, so `FORLÌ` didn't find `Forlì`. The term now folds
  case with the database's own `LOWER`, like the message it matches.
- `GET /v1/status/` was cached for 10 seconds as `public`, so monitors
  using it could see a healthy `204` after the database went down. It
  now skips the cache too.
- Replicas starting together on the same PostgreSQL database raced on
  the schema migration, and all but one could exit with a duplicate key
  error. They now migrate one at a time under an advisory lock.
- On PostgreSQL, `/readyz` no longer fails while every pooled connection
  serves a client request, which took replicas still serving out of the
  Kubernetes Service under heavy read load. It checks the database on a
  connection of its own, one more than `DATABASE_MAX_CONNECTIONS`.

### Security

- The Helm chart disables Kubernetes API token mounting in the API pod
  by default. Set `serviceAccount.automount` to `true` to enable it.
- PASETO tokens now enforce expiration, not before and issued at claims
  when present. Expired tokens and tokens dated in the future are refused.
- Webhook read endpoints now require authentication, including lists
  for all publishers or software and for an individual entity.
- The released container image runs as an unprivileged user instead of
  root.
- A JSON Patch could set `createdAt` on a software or a catalog, moving
  it in the listings and breaking the pagination cursors near it.
- The database image used for local development is pinned by digest,
  and is the same one the tests run against.
- A JSON Patch of `copy` operations that each doubled the document
  could make the API allocate gigabytes. Copies may now add at most
  4 MiB in total, and a patch going over gets `422`.
- Public `GET` requests that differed only in their query string were
  each kept in the response cache, so one client could grow memory by
  hundreds of megabytes in seconds. The cache now keeps at most 10000
  responses and 32 MiB of bodies, and serves later responses uncached
  until older ones expire.
- Bundle reads loaded the full row of every member software, with its
  `publiccodeYml`, only to list `softwareIds`. They now load the ids
  alone, so listing large bundles no longer reads megabytes per bundle.
- Software `url` and `aliases` accepted any URI scheme, so a write token
  could store a `javascript:`, `data:` or `file:` URL that every reader
  got back as the repository URL. They now need `http` or `https` and a
  host, and other values get `422`. Software already stored with
  another scheme fails every `PATCH` until its URL and aliases change.
- Request bodies with a `gzip`, `deflate` or `br` Content-Encoding
  were decompressed with no size limit, since the 4 MiB body limit
  counts the compressed bytes, so a 1 MB request could make the API
  allocate over 4 GB. A body with any Content-Encoding other than
  `identity` now gets `415`.
- Request headers alone made the API allocate the declared
  Content-Length, up to 4 MiB, before checking the token, so 1000
  connections sending only headers and no token held over 4 GB.
  Request bodies are now streamed and read only after authentication,
  and a body over 4 MiB gets `413` whether or not it declares its
  length.

## [1.4.0] - 2026-08-19

### Added

- An `analysis` field on catalogs, so a catalog carries the same
  analysis data software already did.

### Fixed

- The migration of the `logs` table failed on a column type mismatch,
  which left an upgraded database unusable.

### Security

- The release pipeline now pins every GitHub action by digest, denies
  workflow permissions by default, and verifies in CI that the released
  binary can be rebuilt byte for byte from source. Each release ships an
  SBOM and a build provenance attestation.
- The development image is pinned by digest.

## [1.3.0] - 2026-05-08

### Added

- Scopes on catalogs, so a token can be limited to one catalog.
- A root catalog, reachable through the `∅` alternativeId, which lets
  the catalog routes address the whole collection.
- Debouncing of webhook notifications, so a burst of writes produces one
  delivery instead of one per write. Tunable with `WEBHOOK_DEBOUNCE_MS`
  and `WEBHOOK_DEBOUNCE_MAX_MS`.
- Size and range limits on catalog sources, analysis values and JSON
  Patch bodies, rejected at validation instead of reaching the database.
- Stricter validation of publisher CodeHosting URLs.

### Changed

- Indexes added on the foreign key columns, which speeds up the list
  endpoints on a large catalog.

### Fixed

- Webhook dispatch had no timeout and could hold a request open
  indefinitely. It is now capped at 10 seconds.
- Every webhook was signed with the same secret rather than its own, so
  a receiver could verify a payload meant for a different endpoint.
- Pagination links dropped the query parameters of the original request,
  so following `next` silently widened the result set.
- A `fiber.Error` was classified as an internal error, turning a 4xx
  into a 500.
- Several OpenAPI defects: invalid examples, duplicate description keys
  and the wrong media type on the analysis PATCH endpoint.

## [1.2.0] - 2026-04-22

### Added

- A catalogs resource, with a `publishersNamespace` that scopes
  publisher ids to one catalog.
- `POST /catalogs/:id/logs`.
- A `token` subcommand that creates API tokens, so a deployment no
  longer needs a separate tool to issue one.

### Changed

- The project is now called software-catalog-api. The binary, the
  OpenAPI file and the documentation use the new name. The old binary
  name stays as a symlink, so existing deployments keep working.

### Removed

- The `analysis` payload no longer ships inside the software object. It
  moved to `GET /software/:id/analysis`, which keeps the software
  response small. Clients reading `software.analysis` must follow the
  new endpoint.

### Fixed

- The `url` query filter was ignored when listing the software of a
  catalog.
- Filtering by url returned inactive software.

## [1.1.0] - 2026-03-22

### Added

- A healthcheck endpoint, `/livez`, for readiness probes.
- JSON Patch support on the Publishers resource.
- Normalization of the URLs stored on publishers and software, so the
  same repository submitted in two spellings resolves to one record.

### Fixed

- A duplicate key when patching a publisher returned 500 instead of 409,
  and the 409 response now names the field that collided.
- The check for a conflicting `alternativeId` was not atomic, so two
  concurrent writes could both pass it.
- The paginator configuration was mutated globally, so one request could
  change the page size seen by another.

## [1.0.1] - 2026-02-25

### Changed

- Dependency and CI updates only, no behaviour change. Includes
  `golang.org/x/crypto` 0.36.0 to 0.45.0 and Fiber 2.52.9 to 2.52.12.

## [1.0.0] - 2025-09-09

First stable release. The API had already been running in production for
some time, and this tag declares the interface stable.

### Changed

- Go 1.24.

[Unreleased]: https://github.com/publiccodeyml/open-catalog-api/compare/v1.5.2...HEAD
[1.5.2]: https://github.com/publiccodeyml/open-catalog-api/compare/v1.5.1...v1.5.2
[1.5.1]: https://github.com/publiccodeyml/open-catalog-api/compare/v1.5.0...v1.5.1
[1.5.0]: https://github.com/publiccodeyml/open-catalog-api/compare/v1.4.0...v1.5.0
[1.4.0]: https://github.com/publiccodeyml/open-catalog-api/compare/v1.3.0...v1.4.0
[1.3.0]: https://github.com/publiccodeyml/open-catalog-api/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/publiccodeyml/open-catalog-api/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/publiccodeyml/open-catalog-api/compare/v1.0.1...v1.1.0
[1.0.1]: https://github.com/publiccodeyml/open-catalog-api/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/publiccodeyml/open-catalog-api/compare/v0.12.1...v1.0.0

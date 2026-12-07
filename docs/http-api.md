# HTTP API

Start the server using the [local setup guide](README.md#run-locally); it needs a migrated PostgreSQL database and JWT settings. The examples use `http://localhost:3000`. The API has a single runtime mode: PostgreSQL-backed, workspace scoped, and authenticated with bearer JWTs. The earlier unauthenticated in-memory `legacy` mode and its `/users`, `/journal-entries`, and `/reading-list-items` routes were removed; they now return `404`, and `APP_RUNTIME_MODE=legacy` stops startup.

The machine-readable route and schema contract is [OpenAPI 3.1](openapi.yaml). A local route-coverage test checks it against the routes mounted by the Fiber application; handler and integration tests exercise representative response behavior.

Everything except the probes needs `Authorization: Bearer <JWT>`. The token's subject is the acting user's ID; it must already exist in the global `users` table. Users have no HTTP endpoint: provision them out of band (or through `bootstrap.NewApp(...).Users` in Go). **Unauthenticated callers can never reach workspace data**, and a caller who is not an active member of a workspace sees the same `404` as for a workspace that does not exist.

| Method | Path | Success `data` |
| --- | --- | --- |
| GET | `/health` | Process liveness: `{"status":"ok"}` |
| GET | `/readyz` | Database readiness: `503` when PostgreSQL is unreachable |
| POST | `/workspaces` | The new workspace and the caller's role (`201`) |
| GET | `/workspaces` | The caller's workspaces, with pagination metadata |
| GET, POST | `/workspaces/{workspaceID}/members` | Members; the added member |
| PATCH, DELETE | `/workspaces/{workspaceID}/members/{userID}` | The updated member; removal |
| POST | `/workspaces/{workspaceID}/ownership-transfers` | The ownership transfer |
| GET, POST | `/workspaces/{workspaceID}/todos` | A page of todos; the new todo (`201`) |
| GET, PUT, DELETE | `/workspaces/{workspaceID}/todos/{id}` | One todo; the updated todo; `204` |
| GET, POST | `/workspaces/{workspaceID}/journal-entries` | A page of entries; the new entry (`201`) |
| GET, PUT, DELETE | `/workspaces/{workspaceID}/journal-entries/{id}` | One entry; the updated entry; `204` |
| GET, POST | `/workspaces/{workspaceID}/reading-list/items` | A page of items; the new item (`201`) |
| GET, PUT, DELETE | `/workspaces/{workspaceID}/reading-list/items/{id}` | One item; the updated item; `204` |

Reads need `workspace.resources.read` and writes `workspace.resources.write`; every role (`owner`, `admin`, `member`) holds both. Adding and removing members needs `owner` or `admin`; changing roles and transferring ownership needs `owner`.

## Response envelope

Every response, success or error, has the same JSON shape.

| Field | Type | Meaning |
| --- | --- | --- |
| `status_code` | integer | Same value as the HTTP status code |
| `data` | any | The result; `null` on errors |
| `message` | string | A short, client-safe description |
| `metadata` | object or `null` | Extra information about the result, such as `pagination` |

Reads and updates return `200 OK`, creates return `201 Created`, and deletes return `204 No Content` with no body. Errors keep their HTTP error status (see [Errors](#errors)).

The envelope is built by [`httpresponse`](../internal/platform/httpresponse/response.go).

## Workspace resources

Todos, journal entries, and reading list items share one shape of request. Write requests need `Content-Type: application/json`; the body must be a single JSON object with no unknown fields (a forged `tenant_id` is rejected with `400`), and `PUT` replaces every editable field. The workspace comes only from the path and is authorized against the token's subject.

| Resource | Fields | Validation |
| --- | --- | --- |
| Todo | `title`, `description`, `completed`, `assignee_id`, `due_at` | `title` required, up to 200 bytes. `description` optional, up to 2,000 bytes. `completed` defaults to `false`; `null` is rejected. `assignee_id` optional (`string` or `null`), must be an active member of the workspace when non-null. `due_at` optional (`RFC 3339` timestamp or `null`), normalized to UTC. Removing a workspace member atomically unassigns their todos in that workspace. |
| Journal entry | `title`, `body` | Both required after trimming. `title` up to 200 bytes, `body` up to 10,000 bytes. |
| Reading list item | `title`, `url`, `read` | `title` required, up to 200 bytes. `url` required, up to 2,048 bytes, an absolute `http` or `https` URL with a hostname and no credentials. `read` defaults to `false`. |

```sh
curl -fsS -X POST "http://localhost:3000/workspaces/$WORKSPACE_ID/todos" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  --data '{"title":"Ship release","assignee_id":"'"$USER_ID"'","due_at":"2026-12-31T18:00:00Z"}'

curl -fsS "http://localhost:3000/workspaces/$WORKSPACE_ID/todos?assignee_id=$USER_ID&completed=false" \
  -H "Authorization: Bearer $TOKEN"
```

```sh
curl -fsS -X POST "http://localhost:3000/workspaces/$WORKSPACE_ID/journal-entries" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  --data '{"title":"Monday","body":"Wrote a draft."}'
```

Lists accept `page` (default `1`, at least `1`) and `page_size` (default `20`, `1` to `100`) and reject unknown query parameters with `400`. `GET /workspaces/{workspaceID}/todos` also accepts optional filter query parameters: `assignee_id` (non-blank user ID), `unassigned` (`true`/`false`), `completed` (`true`/`false`), `due_before` (RFC 3339, `due_at <= due_before`), `due_after` (RFC 3339, `due_at >= due_after`), and `has_due_date` (`true`/`false`). Contradictory combinations (`assignee_id` with `unassigned=true`, `has_due_date=false` with `due_before`/`due_after`, or `due_after > due_before`) are rejected with `400`. Items appear in ascending ID order, a page past the end returns an empty `data` array, and `metadata.pagination` reports `page`, `page_size`, and `count`, the total number of records matching the active filters in the workspace. Each resource keeps its data per workspace: another workspace's IDs return `404`. Data is stored durably in PostgreSQL.

## Errors

Errors use the same envelope, with the HTTP error status in both the response status and `status_code`, and `data` set to `null`.

```json
{"status_code": 404, "data": null, "message": "todo not found", "metadata": null}
```

| Status | Example condition |
| --- | --- |
| `400 Bad Request` | Malformed JSON, blank resource ID, invalid pagination, or invalid/contradictory todo filter parameters |
| `401 Unauthorized` | Missing, malformed, expired, or unverifiable bearer token, or a subject that is not a provisioned user |
| `403 Forbidden` | A workspace member whose role lacks the permission (for example a `member` writing members) |
| `404 Not Found` | Unknown resource ID or route, **or a workspace the caller does not belong to** (membership is concealed) |
| `409 Conflict` | A membership or ownership rule is violated |
| `413 Payload Too Large` | Request body exceeds the configured 1 MiB limit |
| `415 Unsupported Media Type` | `POST` or `PUT` request lacks `Content-Type: application/json` |
| `422 Unprocessable Entity` | Resource fields fail validation (`title`/`description`/`assignee_id`/`due_at`, `title`/`body`, or `title`/`url`) |
| `429 Too Many Requests` | Client exceeded a rate limit; see `Retry-After` |
| `500 Internal Server Error` | Unexpected server error |

Application errors are defined with the [shared errors package](../internal/shared/errors/errors.go). The [error mapping](../internal/platform/httpresponse/errors.go) turns each error kind into a status: invalid is 422, not found 404, conflict 409, unauthenticated 401, permission denied 403, and unavailable 503. The response message is the error's client-safe message. Internal errors and any other error return 500 with `internal server error` and are logged.

## Rate limits and security headers

Each client IP may send 300 requests per minute; `/health` and `/readyz` are exempt. Over the limit, the API returns `429` with `message` set to `too many requests`. The `Retry-After` and `X-RateLimit-*` headers tell the client when it can retry. Counters are kept in process memory per instance. The client IP is the connection's address, because forwarded headers are not trusted. Behind a reverse proxy, configure Fiber's trusted proxies first, or every client will share one limit.

Every response carries `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, an `X-Request-ID` correlation ID, and Fiber helmet's other default headers.

See the [bootstrap](../internal/adapters/bootstrap/tenant_api.go) for the middleware order, the [shared HTTP utilities](../internal/adapters/http/utils/http.go) for strict JSON decoding, pagination, and request helpers, the [tenant HTTP middleware](../internal/adapters/http/middlewares/jwt.go) for authentication and tenant authorization, and each module's `adapters/handlers` package ([workspaces](../internal/modules/tenant/adapters/handlers), [todos](../internal/modules/todo/adapters/handlers/handler.go), [journal](../internal/modules/journal/adapters/handlers/handler.go), [reading list](../internal/modules/reading_list/adapters/handlers/tenant_handler.go)).

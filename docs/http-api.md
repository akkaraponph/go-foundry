# HTTP API

Start the server using the [local setup guide](README.md#run-locally). The examples below use `http://localhost:3000` in default `legacy` mode (`APP_RUNTIME_MODE=legacy`), where routes do not require authentication.

When started with `APP_RUNTIME_MODE=tenant` (`bootstrap.NewTenantAPI`), the server omits the legacy unscoped routes below and exposes `/healthz`, `/readyz`, and bearer-JWT-authenticated workspace management routes under `/workspaces` ([tenant routes](../internal/modules/tenant/adapters/handlers/routes.go) and [handlers](../internal/modules/tenant/adapters/handlers/tenant_handlers.go)).

| Method | Path | Success `data` |
| --- | --- | --- |
| GET | `/healthz` | `{"status":"ok"}` |
| POST | `/users` | The new user |
| GET | `/users/{id}` | One user |
| GET | `/users` | An array of users, with pagination metadata |
| POST | `/journal-entries` | The new journal entry |
| GET | `/journal-entries` | An array of entries, with pagination metadata |
| GET | `/journal-entries/{id}` | One entry |
| PUT | `/journal-entries/{id}` | The updated entry |
| DELETE | `/journal-entries/{id}` | `null` |
| POST | `/reading-list-items` | The new reading list item |
| GET | `/reading-list-items` | An array of items, with pagination metadata |
| GET | `/reading-list-items/{id}` | One item |
| PUT | `/reading-list-items/{id}` | The updated item |
| DELETE | `/reading-list-items/{id}` | `null` |

## Response envelope

Every response, success or error, has the same JSON shape.

| Field | Type | Meaning |
| --- | --- | --- |
| `status_code` | integer | Same value as the HTTP status code |
| `data` | any | The result; `null` on errors |
| `message` | string | A short, client-safe description |
| `metadata` | object or `null` | Extra information about the result, such as `pagination` |

Every successful request returns HTTP `200 OK`, including user creation. Errors keep their HTTP error status (see [Errors](#errors)).

The envelope is built by [`httpresponse`](../internal/platform/httpresponse/response.go).

## Create a user

Send `Content-Type: application/json` and a JSON object with string fields `name` and `email`. The handler trims both fields before validation.

| Field | Validation |
| --- | --- |
| `name` | Required, 1–100 bytes after trimming |
| `email` | Required, up to 254 bytes after trimming, and accepted by Go's `mail.ParseAddress` as a plain address without a display name |

Email uniqueness is case-insensitive within the running app. The returned email retains the submitted casing after trimming. The server generates a 32-character hexadecimal ID and sets the creation time in UTC.

```sh
curl -fsS -X POST http://localhost:3000/users \
  -H 'Content-Type: application/json' \
  --data '{"name":"Ada","email":"ada@example.com"}'
```

A successful response returns `200 OK` with this body.

```json
{
  "status_code": 200,
  "data": {
    "id": "1aea3d0a2fa445a7d49cf76e10085918",
    "name": "Ada",
    "email": "ada@example.com",
    "created_at": "2026-12-03T04:00:00Z"
  },
  "message": "user created",
  "metadata": null
}
```

## Fetch a user

Use the `id` returned by the create request and replace `USER_ID` in the command below. The response `data` has the same fields as the create response, and `message` is `user retrieved`.

```sh
curl -fsS http://localhost:3000/users/USER_ID
```

## List users

```sh
curl -fsS 'http://localhost:3000/users?page=1&page_size=10'
```

| Parameter | Default | Accepted values |
| --- | --- | --- |
| `page` | `1` | Integer of at least `1` |
| `page_size` | `20` | Integer from `1` to `100` |

Users appear in ascending ID order. Each element of `data` has the same fields as the created user. A page beyond the available records returns an empty `data` array. `metadata.pagination.count` is the number of items on this page; the API does not report a total.

```json
{
  "status_code": 200,
  "data": [
    {"id": "1aea3d0a2fa445a7d49cf76e10085918", "name": "Ada", "email": "ada@example.com", "created_at": "2026-12-03T04:00:00Z"}
  ],
  "message": "users retrieved",
  "metadata": {
    "pagination": {"page": 1, "page_size": 10, "count": 1}
  }
}
```

## Journal entries and reading list items

Both resources use the same envelope, `page` and `page_size` parameters, and error statuses as users. Write requests need `Content-Type: application/json`, and `PUT` replaces every editable field.

| Resource | Fields | Validation |
| --- | --- | --- |
| Journal entry | `title`, `body` | Both required after trimming. `title` up to 200 bytes, `body` up to 10,000 bytes. |
| Reading list item | `title`, `url`, `read` | `title` required, up to 200 bytes. `url` required, up to 2,048 bytes, an absolute `http` or `https` URL with a hostname and no credentials. `read` defaults to `false`. |

Unknown IDs return `404`, and invalid fields return `422`. Data is in memory and is lost when the process exits.

## Errors

Errors use the same envelope, with the HTTP error status in both the response status and `status_code`, and `data` set to `null`.

```json
{"status_code": 404, "data": null, "message": "user not found", "metadata": null}
```

| Status | Example condition |
| --- | --- |
| `400 Bad Request` | Malformed JSON, blank resource ID, or invalid pagination |
| `404 Not Found` | Unknown resource ID or unknown route |
| `409 Conflict` | Email already exists |
| `413 Payload Too Large` | Request body exceeds the configured 1 MiB limit |
| `415 Unsupported Media Type` | `POST` or `PUT` request lacks `Content-Type: application/json` |
| `422 Unprocessable Entity` | Resource fields fail validation (`name`/`email`, `title`/`body`, or `title`/`url`) |
| `429 Too Many Requests` | Client exceeded a rate limit; see `Retry-After` |
| `500 Internal Server Error` | Unexpected server error |

Application errors are defined with the [shared errors package](../internal/shared/errors/errors.go). The [error mapping](../internal/platform/httpresponse/errors.go) turns each error kind into a status: invalid is 422, not found 404, conflict 409, unauthenticated 401, permission denied 403, and unavailable 503. The response message is the error's client-safe message. Internal errors and any other error return 500 with `internal server error` and are logged.

## Rate limits and security headers

Each client IP may send 300 requests per minute, and at most 10 of them may be `POST /users`. `/healthz` is exempt. Over the limit, the API returns `429` with `message` set to `too many requests`. The `Retry-After` and `X-RateLimit-*` headers tell the client when it can retry. Counters are kept in process memory per instance. The client IP is the connection's address, because forwarded headers are not trusted. Behind a reverse proxy, configure Fiber's trusted proxies first, or every client will share one limit.

Every response carries `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, and Fiber helmet's other default headers.

See the user [routes](../internal/adapters/http/routes/user_route.go) and [handler](../internal/adapters/http/handlers/user_handlers.go), journal [handlers and routes](../internal/modules/journal/adapters/handlers/handler.go), reading list [handlers and routes](../internal/modules/reading_list/adapters/handlers/handler.go), and [HTTP bootstrap](../internal/adapters/bootstrap/api.go) for request and error handling.

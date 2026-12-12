# HTTP API

Start the server using the [local setup guide](README.md#run-locally); it needs a migrated PostgreSQL database and JWT settings. The examples use `http://localhost:3000`. The API has a single runtime mode: PostgreSQL-backed, workspace scoped, and authenticated with bearer JWTs. The earlier unauthenticated in-memory `legacy` mode and its `/users`, `/journal-entries`, and `/reading-list-items` routes were removed; they now return `404`, and `APP_RUNTIME_MODE=legacy` stops startup.

The machine-readable route and schema contract is [OpenAPI 3.1](openapi.yaml). A local route-coverage test checks it against the routes mounted by the Fiber application; handler and integration tests exercise representative response behavior.

Everything except the probes needs `Authorization: Bearer <JWT>`. The token's subject is the acting user's ID; it must already exist in the global `users` table. Users have no HTTP endpoint: provision them out of band (or through `bootstrap.NewApp(...).Users` in Go). **Unauthenticated callers can never reach workspace data**, and, except when resolving their own invitation, a caller who is not an active member of a workspace sees the same `404` as for a workspace that does not exist.

| Method | Path | Success `data` |
| --- | --- | --- |
| GET | `/health` | Process liveness: `{"status":"ok"}` |
| GET | `/readyz` | Database readiness: `503` when PostgreSQL is unreachable |
| POST | `/workspaces` | The new workspace and the caller's role (`201`) |
| GET | `/workspaces` | The caller's workspaces, with pagination metadata |
| GET, POST | `/workspaces/{workspaceID}/members` | Members; the added member |
| PATCH, DELETE | `/workspaces/{workspaceID}/members/{userID}` | The updated member; removal |
| POST | `/workspaces/{workspaceID}/ownership-transfers` | The ownership transfer |
| GET, POST | `/workspaces/{workspaceID}/invitations` | All workspace invitations or a new invitation (`201`) |
| GET | `/invitations` | My pending invitations |
| POST | `/workspaces/{workspaceID}/invitations/{invitationID}/accept`, `/decline`, `/revoke` | Resolved invitation |
| GET | `/notifications` | My notifications, optionally filtered by `read` |
| PATCH | `/notifications/{notificationID}/read` | Mark one read (`204`) |
| POST | `/notifications/read-all` | Mark all read (`204`) |
| POST | `/workspaces/{workspaceID}/todos/{id}/comments` | New comment activity (`201`) |
| GET | `/workspaces/{workspaceID}/todos/{id}/activity` | Todo activity page |
| GET, POST | `/workspaces/{workspaceID}/todo-views` | Visible views or a new saved view (`201`) |
| GET, PUT, DELETE | `/workspaces/{workspaceID}/todo-views/{viewID}` | View, replaced view, or `204` |
| GET | `/workspaces/{workspaceID}/todo-views/{viewID}/todos` | Matching todo page |
| GET, POST | `/workspaces/{workspaceID}/todos` | A page of todos; the new todo (`201`) |
| GET, PUT, DELETE | `/workspaces/{workspaceID}/todos/{id}` | Todo, updated todo, or `204` |
| GET, POST | `/workspaces/{workspaceID}/labels` | Label page or new label (`201`) |
| PATCH, DELETE | `/workspaces/{workspaceID}/labels/{labelID}` | Renamed label or `204` |
| PUT, DELETE | `/workspaces/{workspaceID}/todos/{id}/labels/{labelID}` | `204` for attach or remove |
| GET, POST | `/workspaces/{workspaceID}/projects` | Project page or new project (`201`) |
| GET, PUT, DELETE | `/workspaces/{workspaceID}/projects/{projectID}` | Project, updated project, or `204` |
| GET, POST | `/workspaces/{workspaceID}/projects/{projectID}/milestones` | Milestone page or new milestone (`201`) |
| GET, PUT, DELETE | `/workspaces/{workspaceID}/projects/{projectID}/milestones/{milestoneID}` | Milestone, updated milestone, or `204` |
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

Requests with a JSON body need `Content-Type: application/json` and must contain a single object. Unknown fields such as `tenant_id` are rejected with `400`. The workspace comes from the path and is authorized against the token's subject. Resource `PUT` requests replace editable fields, with the omission rules below for project status, todo project assignments and recurrence.

| Resource | Fields | Validation |
| --- | --- | --- |
| Todo | `title`, `description`, `completed`, `assignee_id`, `due_at`, `project_id`, `milestone_id`, `recurrence` | `title` required, up to 200 bytes. `description` optional, up to 2,000 bytes. `completed` defaults to `false`; `null` is rejected. `assignee_id` optional (`string` or `null`), must be an active member of the workspace when non-null. `due_at` optional (`RFC 3339` timestamp or `null`), normalized to UTC. Removing a workspace member atomically unassigns their todos in that workspace. Project and milestone IDs are optional strings. |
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

Lists accept `page` (default `1`, at least `1`) and `page_size` (default `20`, `1` to `100`) and reject unknown query parameters with `400`. `GET /workspaces/{workspaceID}/todos` also accepts `label_id`, `project_id`, and `milestone_id`, alongside `assignee_id` (non-blank user ID), `unassigned` (`true`/`false`), `completed` (`true`/`false`), `due_before` (RFC 3339, `due_at <= due_before`), `due_after` (RFC 3339, `due_at >= due_after`), and `has_due_date` (`true`/`false`). Contradictory combinations (`assignee_id` with `unassigned=true`, `has_due_date=false` with `due_before`/`due_after`, or `due_after > due_before`) are rejected with `400`. By default todos appear in ascending ID order, a page past the end returns an empty `data` array, and `metadata.pagination` reports `page`, `page_size`, and `count`, the total number of records matching the active filters in the workspace. Unknown and out-of-workspace label, project, and milestone filter IDs match zero todos. Blank or repeated values for those filters return `400`. Direct access and writes using another workspace's resource ID return `404`.

## Labels

Create or rename a label with a `name` field. The trimmed name must contain 1 to 50 characters. Names are case-insensitively unique within the workspace, with the supplied case preserved for display. A duplicate name returns `409`.

```http
POST /workspaces/ws-1/labels
Content-Type: application/json

{"name":"  Urgent "}
```

```json
{"status_code":201,"data":{"id":"lbl-1","workspace_id":"ws-1","name":"Urgent","created_at":"2026-12-10T06:00:00Z"},"message":"label created","metadata":null}
```

`PATCH /workspaces/ws-1/labels/lbl-1` with `{"name":"Review"}` returns the updated label with `200`. `GET /workspaces/ws-1/labels?page=1&page_size=20` returns a paginated label array. `PUT /workspaces/ws-1/todos/td-1/labels/lbl-1` attaches it, and `DELETE` on the same URL removes it. Both requests have empty bodies and return `204` when repeated, provided the todo and label still exist in that workspace. Deleting the label at `/workspaces/ws-1/labels/lbl-1` removes its associations and leaves the todos in place.

## Projects and milestones

`POST` and `PUT` for projects require a trimmed `name` of 1 to 200 characters. Optional `description` allows up to 2,000 characters after trimming and defaults to the empty string. `status` accepts `active` or `archived`. Omission or `null` defaults to `active` on create and preserves the status on update. Archiving leaves the project's assignments in place.

```http
POST /workspaces/ws-1/projects
Content-Type: application/json

{"name":"Launch","description":"Beta rollout","status":"active"}
```

```json
{"status_code":201,"data":{"id":"prj-1","workspace_id":"ws-1","name":"Launch","description":"Beta rollout","status":"active","created_at":"2026-12-10T06:00:00Z","updated_at":"2026-12-10T06:00:00Z"},"message":"project created","metadata":null}
```

Milestone writes require a trimmed `title` of 1 to 200 characters. `description` has the same limit as for projects. `due_at` accepts an RFC 3339 timestamp or `null`. `completed` defaults to `false` and requires a Boolean when supplied. The project ID comes from the parent path.

```http
POST /workspaces/ws-1/projects/prj-1/milestones
Content-Type: application/json

{"title":"Publish beta","due_at":"2026-12-18T17:00:00+07:00"}
```

```json
{"status_code":201,"data":{"id":"ms-1","project_id":"prj-1","workspace_id":"ws-1","title":"Publish beta","description":"","due_at":"2026-12-18T10:00:00Z","completed":false},"message":"milestone created","metadata":null}
```

To assign a todo, send the project and optional milestone in the todo body, for example `{"title":"Publish release notes","project_id":"prj-1","milestone_id":"ms-1"}`. The response includes both IDs, with `null` for an unset assignment. On todo `PUT`, omitted fields preserve the assignment. Sending `"milestone_id":null` clears the milestone. Sending `"project_id":null` clears both. Changing the project clears the previous milestone unless the request supplies a milestone in the new project. A milestone requires a project (`422`). A missing project or a milestone outside the selected project returns `404`.

`GET /workspaces/ws-1/todos?label_id=lbl-1&project_id=prj-1&milestone_id=ms-1&completed=false&page_size=1` applies all four filters. `metadata.pagination.count` reports the number of todos matching all filters before pagination.

Deleting a milestone clears its ID from associated todos. Deleting a project removes its milestones and clears the project and milestone IDs on its todos. Both operations preserve the todos.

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
| `409 Conflict` | A membership or ownership conflict, a duplicate workspace label name, a concurrent todo assignment change, a stale saved-view reference, or an invitation conflict |
| `413 Payload Too Large` | Request body exceeds the configured 1 MiB limit |
| `415 Unsupported Media Type` | A request with a JSON body lacks `Content-Type: application/json` |
| `422 Unprocessable Entity` | Resource fields fail validation, such as an empty label name or a milestone assignment with no project |
| `429 Too Many Requests` | Client exceeded a rate limit; see `Retry-After` |
| `500 Internal Server Error` | Unexpected server error |

Application errors are defined with the [shared errors package](../internal/shared/errors/errors.go). The [error mapping](../internal/platform/httpresponse/errors.go) turns each error kind into a status: invalid is 422, not found 404, conflict 409, unauthenticated 401, permission denied 403, and unavailable 503. The response message is the error's client-safe message. Internal errors and any other error return 500 with `internal server error` and are logged.

## Rate limits and security headers

Each client IP may send 300 requests per minute; `/health` and `/readyz` are exempt. Over the limit, the API returns `429` with `message` set to `too many requests`. The `Retry-After` and `X-RateLimit-*` headers tell the client when it can retry. Counters are kept in process memory per instance. The client IP is the connection's address, because forwarded headers are not trusted. Behind a reverse proxy, configure Fiber's trusted proxies first, or every client will share one limit.

Every response carries `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, an `X-Request-ID` correlation ID, and Fiber helmet's other default headers.

See the [bootstrap](../internal/adapters/bootstrap/tenant_api.go) for the middleware order, the [shared HTTP utilities](../internal/adapters/http/utils/http.go) for strict JSON decoding, pagination, and request helpers, the [tenant HTTP middleware](../internal/adapters/http/middlewares/jwt.go) for authentication and tenant authorization, and each module's `adapters/handlers` package ([workspaces](../internal/modules/tenant/adapters/handlers), [todos](../internal/modules/todo/adapters/handlers/handler.go), [journal](../internal/modules/journal/adapters/handlers/handler.go), [reading list](../internal/modules/reading_list/adapters/handlers/tenant_handler.go)).

## Workspace invitations

All operations require a provisioned bearer subject. The following examples use the
standard envelope's `data` field. Lists return arrays with `metadata.pagination`
containing the total matching `count`, `page` and `page_size`. Invitations,
notifications, activity and views sort by `created_at DESC, id DESC`.

`POST /workspaces/{workspaceID}/invitations` accepts
`{"email":"pat@example.com","role":"member"}`. Owners can invite admins or
members. Admins can invite members only. The server authorizes the role before
looking up the trimmed email case-insensitively. Only existing users qualify.
There is no email delivery. A successful request returns `201` with this shape.

```json
{
  "id":"inv1", "workspace_id":"ws1", "invited_user_id":"pat",
  "inviter_id":"sam", "role":"member", "status":"pending",
  "created_at":"2026-12-01T12:00:00Z", "expires_at":"2026-12-08T12:00:00Z"
}
```

- `GET /invitations` lists the caller's pending invitations before the exclusive
  seven-day (168-hour) deadline. `GET /workspaces/{workspaceID}/invitations`
  shows all statuses to owners and admins, including `expired`.
- Append `/accept`, `/decline` or `/revoke` to
  `/workspaces/{workspaceID}/invitations/{invitationID}` and send an empty
  `POST`. Only the recipient may accept or decline. Owners and admins can
  revoke. Success returns `200` with status `accepted`, `declined` or `revoked`.
- The first committed decision wins. Repeating it returns the same terminal
  record, even after the deadline. It never restores a removed membership.
  Other decisions, expired invitations, duplicate pending invitations and
  existing active members return `409`. A new invitation can replace an expired
  one. Acceptance checks the sender's current authority again (`409` if lost)
  and creates or reactivates membership in the same transaction. Removing a
  member revokes their outstanding invitations as sender or recipient.
- Malformed requests return `400`, invalid email or role (including owner)
  returns `422`, and insufficient privileges return `403`. Unknown accounts
  after authorization, inaccessible workspaces and other recipients'
  invitations return `404`. Missing or invalid credentials return `401`.

## In-app notifications and todo activity

`GET /notifications` returns only the caller's inbox. Use `read=true` or
`read=false` to filter, or omit it for both. Other values return `400`.
`PATCH /notifications/{notificationID}/read` and `POST /notifications/read-all`
take no body, preserve the first read time and return empty `204` responses.
Another user's notification ID returns `404`. Mark-all affects unread rows
visible to that statement, across all workspaces.

```json
{
  "id":"n1", "recipient_id":"pat", "workspace_id":"ws1",
  "type":"todo.commented", "payload":{"resource_id":"t1"},
  "created_at":"2026-12-02T12:00:00Z", "read_at":null
}
```

`invitation.received` goes to the invitee. `invitation.accepted` and
`invitation.declined` go to the sender. Their resource ID is the invitation ID.
`todo.assigned` goes to a newly assigned user, including self-assignment and
assigned successors. `todo.commented` goes to the current assignee only when
someone else comments. Both use the todo ID. No titles, emails, comment bodies
or access tokens are copied. A retained notification confers no access after removal.

`POST /workspaces/{workspaceID}/todos/{id}/comments` accepts
`{"body":"Ready to review"}` (1–2,000 UTF-8 bytes after trimming, otherwise
`422`). It returns `201` with an activity record. `GET` on the sibling
`/activity` path returns those records and assignment, completion and reopening
history. Each record contains `id`, `todo_id`, `actor_id`, `created_at` and
`kind` (`commented`, `assigned`, `completed`, `reopened`). Only comments have
`body`. A completion that generated a successor has `next_id`. Both routes
require current workspace access and an existing todo (`404` otherwise).

The action and inbox row commit together. Replaying the same typed event for
a recipient cannot insert a duplicate. Each comment POST creates a new
comment. Independent create requests are separate operations. There is no
external delivery, deferred processing or automatic replay. Concurrent
transactions may commit in a different order from the displayed timestamps.

## Recurring todos

Todo POST and PUT accept a nullable `recurrence` object. Responses include
the object or `null`. For example, create a todo with the following body.

```json
{
  "title":"Review spending", "description":"Check invoices",
  "assignee_id":"pat", "due_at":"2027-01-31T09:00:00Z",
  "recurrence":{"frequency":"monthly","interval":1,"ends_on":"2027-06-30"}
}
```

- Use `daily`, `weekly` or `monthly` with an integer interval from 1 to 365.
  A rule requires `due_at`. Optional `ends_on` is an inclusive UTC date
  (`YYYY-MM-DD`) on or after the due date, or null. Invalid rules return
  `422`, malformed JSON or mistyped properties return `400`.
- Set `completed:true` on PUT with the title, due date and other replacement
  fields. Omitted recurrence preserves the current rule. Explicit null clears
  it. Omitted due date and assignee still clear those fields. Clearing a due
  date requires clearing its rule too.
- On the transition to complete (including creation already complete), the
  server adds the interval to the current UTC due timestamp, never the
  completion time. Weeks are seven days. Months clamp to the last valid day
  of the target month. January 31 becomes February 28 in 2027 and then March 28.
  Time of day is retained. Dates beyond the end date or year 9999 stop the chain.
- One transaction saves the completion and one incomplete successor with the
  resulting title, description, assignee, project, milestone, labels and rule.
  The response is the completed todo. Find the successor ID in activity.
  Retries and concurrent completions produce one successor. Reopening keeps it,
  and even deleting the successor does not reset the parent. Edits affect the
  next generation from that occurrence only. Edit the latest child to change
  an existing chain. No scheduler or catch-up loop runs.

## Search, sorting and saved views

`GET /workspaces/{workspaceID}/todos?search=review&completed=false&sort=-due_at`
combines all supplied predicates before pagination. Search trims a nonblank
term (up to 200 UTF-8 bytes) and matches a literal substring of title or
description using PostgreSQL `lower`. Percent and underscore are ordinary
characters. Sort by `created_at`, `due_at` or `title`, with a leading minus to
reverse the selected field. Title uses database collation. Null due times come
last in either direction. Ascending ID breaks ties and is the default order.
Invalid search and sort inputs return `400`.

Use `/workspaces/{workspaceID}/todo-views` as the collection. POST creates
(`201`), GET lists visible views (`200`), and GET, PUT and DELETE on
`/{viewID}` read (`200`), replace (`200`) or delete (`204`). Example POST or PUT body follows.

```json
{
  "name":"Open reviews", "shared":true,
  "filters":{"search":"review","completed":false,"label_id":"l1","sort":"due_at"}
}
```

Responses add `id`, `creator_id` and `created_at`. Name is 1–100 trimmed
characters (`422`). Sharing defaults to false. The required `filters` object
may be empty. It accepts `search`, `sort`, `label_id`, `project_id`,
`milestone_id`, `assignee_id`, `completed`, `unassigned`, `has_due_date`,
`due_before` and `due_after` with the same combinations as the direct list.
Use JSON booleans and RFC 3339 timestamp strings. Unknown filters, nulls,
invalid types, contradictory filters or stored pagination return `400`.

Private views are visible only to the creator, including when a manager
requests them (`404`). All current members can read and run shared views.
Only their creator, an owner or an admin can modify or delete them (`403`
otherwise). Changing visibility preserves the original creator.

`GET /workspaces/{workspaceID}/todo-views/{viewID}/todos?page=1&page_size=20`
checks current access, accepts only pagination and returns the standard todo
page. Saving or executing with a missing, cross-workspace or mismatched label,
project or milestone returns `409` with `label, project or milestone missing or mismatched`.
Read, replace or delete the stale view to repair it. Assignee IDs remain
literal predicates. Association filters count each todo once.

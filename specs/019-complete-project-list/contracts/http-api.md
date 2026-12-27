# Contract: `GET /projects`

**Feature**: `019-complete-project-list` | **Requirements**: FR-001, FR-009, FR-010, FR-011

A new read endpoint of the local API (PRD FR-60). All other endpoints do not change.

## Request

```http
GET /projects HTTP/1.1
Host: 127.0.0.1:<port>
Authorization: Bearer <token>
```

- No query parameters. The server ignores unknown parameters.
- The same middleware as every other route: token check, `Host`/`Origin` check, request log,
  write deadline, panic recovery (FR-009).

## Answer 200

```json
{"projects": ["alpha", "beta", "memortex"]}
```

| Field | Type | Rule |
|-------|------|------|
| `projects` | array of string | Slugs of the projects with at least one card in the `personal` namespace. Sorted by byte order. Unique. Never `null`: an empty store gives `[]`. |

## Errors

The error body is the usual `{"error": {"code": ..., "message": ...}}` of the local API.

| Status | Code | When |
|--------|------|------|
| 401 | `unauthorized` | Token missing or wrong (middleware). |
| 403 | `forbidden_origin` | Bad `Origin` (middleware). |
| 421 | `misdirected_host` | Bad `Host` (middleware). |
| 405 | `method_not_allowed` | Method other than `GET`. |
| 500 | `internal` | The store read fails. |
| 503 | `unavailable` | The server has no store (`Deps.Store` is nil). |

## Client: `apiclient.Client.Projects`

```go
func (c *Client) Projects(ctx context.Context) (apiproto.ProjectList, error)
```

- Errors are the same typed errors as the other `apiclient` reads (`ErrNotRunning`, API error
  with code, transport error).

## Store: `store.Store.ProjectsWithCards`

```go
func (s *Store) ProjectsWithCards(ctx context.Context, namespace string) ([]string, error)
```

- Empty `namespace` means `personal`.
- Works on a read-only store.
- Returns an empty, non-nil slice when no project has a card.

## Not changed (FR-011)

`GET /cards` (paging and cursor), `GET /search` (order and ranking), the MCP tools.

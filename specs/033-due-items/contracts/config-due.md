# Contract: config table `[due]`

Feature 033 (FR-002, FR-003, FR-004, FR-006, FR-007). All keys are optional.

```toml
[due]
date_field = "next_action_date"            # frontmatter key of the due date
owner_field = "owner"                      # frontmatter key of the owner
next_action_field = "next_action"          # frontmatter key of the next action
status_field = "status"                    # frontmatter key of the status
closed_statuses = ["done", "closed", "cancelled"]  # case-insensitive; [] turns the rule off
days = 7                                   # default window, 0..365
stall_days = 14                            # tracked note with no change for more days is stalled; 0 = off
```

## Validation

A bad value stops the config load with the position, like other keys:

| Case | Message |
| --- | --- |
| empty or blank field name, or longer than 100 characters | `due.<key>: must be 1..100 characters` |
| `days` outside 0..365 | `due.days: must be 0..365, got <n>` |
| `stall_days` outside 0..3650 | `due.stall_days: must be 0..3650, got <n>` |
| blank string in `closed_statuses` | `due.closed_statuses: item <i> is empty` |
| unknown key in `[due]` | the same unknown-key error as other tables |

- The template `internal/config/template.toml` has the table as comments with the defaults.
- A change needs a daemon restart. A new `memortex mcp` process reads the config when it starts.

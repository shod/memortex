# Data Model: Panel Visual Refresh

No database or API change. All entities are view models inside `internal/panel`. They are built
from data that the panel already receives from the local API (FR-045).

## ColorToken (CSS only)

| Field | Rule |
|---|---|
| name | one of the 17 names of `docs/design/panel-visual.md` "Color tokens" |
| light | value in the `:root` block |
| dark | value in the `@media (prefers-color-scheme: dark)` `:root` block |

Validation: both blocks define all 17 names; contrast rules of research R11.

## StateBadge

View value for the `state` sub-template.

| Field | Type | Rule |
|---|---|---|
| Kind | string | `ok`, `warn`, `fail` or `none` → class `state state-<kind>` |
| Word | string | the word shown after the dot; never empty |

Mapping (FR-021), function `stateOf(word)`:

| Word | Kind |
|---|---|
| `ok`, `enabled`, `running` | ok |
| `paused`, `partial` | warn |
| `failed`, `error`, `errors`, `down` | fail |
| `never synced`, `disabled`, `unknown`, any other word | none |

## CardTypeStyle

Returned by the template function `cardType(name string)`.

| Field | Type | Rule |
|---|---|---|
| Class | string | `type-<name>` for the nine known types, `type-unknown` otherwise |
| Name | string | the store name as given (escaped by the template); `error_fix` stays `error_fix` |
| Glyph | `template.HTML` | one of nine constant SVG strings (design "Card types"); unknown → the `note` SVG |

Known types: `note`, `decision`, `error_fix`, `task`, `howto`, `idea`, `person`, `run`, `outcome`.

## SideStatus

Field `Side` of `Page`, filled on every full page and by the part `side-status`.

| Field | Type | Rule |
|---|---|---|
| Daemon | StateBadge | from the `GET /status` answer: ok `running`; down → fail `down`; refused → fail `error` |
| Sync | StateBadge | `Status.Paused` false → ok `running`; true → warn `paused`; no answer and no cache → none `unknown` |
| Address | string | the panel listen address (`127.0.0.1:<port>`), mono |

State transitions: the block re-renders on `brain:daemon`, `brain:sync.started`,
`brain:sync.finished` and `brain:reload`; a full page load always renders it fresh (cache key
`side` for a down daemon, as `loadView` does).

## Page (changed)

`Page` (`internal/panel/render.go`) gains:

| Field | Type | Rule |
|---|---|---|
| Side | SideStatus | see above |
| Header | string | optional header form: `quick-search`, `project-filter` or empty (by page) |

`Active` keeps its values; the side menu uses it for `aria-current="page"`.

## Search view (changed)

| Field | Type | Rule |
|---|---|---|
| TopScore | float64 | largest `Score` of the hits on this page; the meter max is `TopScore` if > 0, else 1 |
| Rank | int (per hit) | 1-based position over all pages (offset + index + 1) |

## Feed view (template functions)

| Function | Result |
|---|---|
| `hhmm(t)` | local `15:04`; `-` for the zero time |
| `weekday(t)` | local English weekday name, for example `Monday` |

## Queue and cost view (changed)

| Field | Type | Rule |
|---|---|---|
| MaxDaySpend | string | the largest daily spend of the 30 days, formatted with `money`; `$0.00` when all are zero |
| Zero (per tile and per day) | bool | true when the value is 0; the template adds the faint class |

## SettingField (changed) and SettingGroup (new)

`settingField` gains:

| Field | Type | Rule |
|---|---|---|
| Changed | bool | the shown value differs from the default (research R9 normalizing) |
| ShowRange | bool | false for `text`; true for `int` and `float` with a min or max |

`settingGroup`:

| Field | Type | Rule |
|---|---|---|
| Title | string | `LLM`, `Cost and limits`, `Search`, `Sessions and cards`, `Other` |
| Fields | []settingField | in the order of the group table; `Other` only when not empty |

`settingsPage` gains `Groups []settingGroup` (replaces the flat `Fields` in the template; the form
field names stay the same) and `ChangedCount int`.

Validation: every key of the daemon settings table has a group (test, research R9). The form
posts the same fields as before (FR-040).

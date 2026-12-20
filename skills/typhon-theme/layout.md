# Typhon theme layout

Every id the optional `theme.layout` object may use, and the `data-part` hooks custom CSS can
target. The launcher refuses the whole file on an unknown id, an id used twice, or a wrong
value, so copy ids exactly (case matters).

```json
"layout": {
  "sidebar":  { "side": "right", "order": ["library", "-", "downloads"], "hidden": ["stats"] },
  "topbar":   { "search": "center", "order": ["friends", "notifications"], "hidden": ["bigpicture"] },
  "gamePage": { "main": ["summary", "notes"], "side": ["achievements", "about"], "hidden": ["reviews"] }
}
```

Every block and every field is optional; leave out what the user did not ask to change. A
layout with nothing in it is dropped, so a theme without layout wishes has no `layout` key.

## Sidebar

- `side`: `left` (default) or `right`.
- `order`: sidebar items top to bottom, each at most once, plus the separator `-` (a thin line)
  at most 6 times. Without `order` the sidebar shows the default order `library`, `catalog`,
  `downloads`, `friends`, `activity`, `stats`, `-`, `installed`, `diskusage`, `lan`, `sources`,
  `history`. Items an `order` leaves out keep showing, appended after it in the order of the
  table below.
- `hidden`: items to hide, each at most once. Settings can never be hidden and has no id.

| Id | What it is | In `order` | In `hidden` |
|---|---|---|---|
| `library` | Library | yes | yes |
| `catalog` | All games | yes | yes |
| `installed` | Installed | yes | yes |
| `diskusage` | Disk usage | yes | yes |
| `downloads` | Downloads | yes | yes |
| `sources` | Sources | yes | yes |
| `friends` | Friends | yes | yes |
| `activity` | Activity | yes | yes |
| `stats` | Statistics | yes | yes |
| `history` | History | yes | yes |
| `lan` | Local network | yes | yes |
| `support` | Support, at the bottom | no | yes |

## Top bar

Library, All games and Downloads have shortcuts in the header. Hiding a destination
in the sidebar also hides its shortcut. The logo switches between labels and icons
for the current desktop shell. Until the first press, the sidebar follows the window
width and collapses at 114rem.

Built-in themes place Big Picture beside the history arrows and search beside the
bell and avatar. Friends remains in the sidebar. Custom themes keep the search
position and the action list below, including when a layout omits its defaults.

- `search`: `left` (default) or `center`.
- `order`: action buttons left to right, each at most once; buttons left out are appended in the
  default order `bigpicture`, `notifications`, `friends`.
- `hidden`: buttons to hide, each at most once.

| Id | What it is |
|---|---|
| `bigpicture` | Big Picture mode button |
| `notifications` | Notifications |
| `friends` | Friends list |

## Game page

- `main`: sections of the wide column top to bottom; `side`: sections of the narrow column.
  Any section may go to either column, but each id appears at most once across both lists.
  Sections left out stay in their default column after the placed ones.
- `hidden`: sections to hide, each at most once.

| Id | What it is | Default column |
|---|---|---|
| `summary` | Description | main |
| `tags` | Tags | main |
| `links` | Links | main |
| `update` | Update | main |
| `install` | Installation | main |
| `requirements` | System requirements | main |
| `releases` | Releases | main |
| `similar` | Similar releases | main |
| `otherVersions` | Other versions | main |
| `notes` | Notes | main |
| `steamExtras` | Steam extras | main |
| `reviews` | Reviews | main |
| `about` | About the game | side |
| `achievements` | Achievements | side |
| `reviewSummary` | Rating | side |
| `friends` | Friends who play it | side |

## Parts for custom CSS

Elements of the window carry `data-part="<name>"`. The parts marked *data-id* also carry
`data-id="<id>"` with the ids from the tables above (sidebar item, top bar button, game
section; a popover carries the id of what it opens from: `notifications` for the top bar button,
`activity` for the sidebar's activity zone). Select
them with attribute selectors in `theme.css`:

```css
[data-part="sidebar-item"][data-id="library"] { font-weight: 600; }
[data-part="game-section"][data-id="notes"] { border: 1px solid var(--accent-ring); }
```

The avatar opens the account menu. Its tooltip includes the name and status.
The avatar button uses `topbar-account`. In a theme with `"contract": 2` write `topbar-account`. The 1.x
name `sidebar-account` matches nothing there. Typhon renames it by itself only in themes without
`contract` (1.x themes), inside `[data-part=…]` selectors whose value is the whole old name.

| Part | data-id |
|---|---|
| `app-shell` | no |
| `sidebar` | no |
| `sidebar-nav` | no |
| `sidebar-item` | yes |
| `sidebar-separator` | no |
| `sidebar-bottom` | no |
| `sidebar-activity` | no |
| `topbar` | no |
| `topbar-history` | no |
| `topbar-search` | no |
| `topbar-actions` | no |
| `topbar-action` | yes |
| `topbar-account` | no |
| `window-controls` | no |
| `main` | no |
| `page` | no |
| `game-hero` | no |
| `game-actions` | no |
| `game-tabs` | no |
| `game-main` | no |
| `game-side` | no |
| `game-section` | yes |
| `dialog` | no |
| `menu` | no |
| `listbox` | no |
| `tooltip` | no |
| `popover` | yes |
| `toast` | no |
| `count-badge` | no |
| `live-island` | no |

Dialogs, menus, the lists of select fields, tooltips and popovers (the notifications panel, the
reaction pickers) are drawn above the window, outside the part that opened them: select their panel
as `[data-part="dialog"]`, `[data-part="menu"]`, `[data-part="listbox"]`, `[data-part="tooltip"]`
or `[data-part="popover"]` (`[data-part="popover"][data-id="notifications"]` for the notifications
panel), not as a descendant of the page or the control they came from. A menu, a list, a tooltip or
a popover marks the side it opened on in `data-placement` (`bottom-start`, `top-end` and so on).
A toast (a short message in the corner of the window) is `[data-part="toast"]`; its class is its
kind (`info`, `success`, `warning`, `danger`). A count on a control (unread messages, friend
requests, in the sidebar, the top bar and the chat) is `[data-part="count-badge"]`; on a corner it
has the class `corner`, on an accent fill the class `on-accent`. The activity zone at the foot of
the sidebar, between Settings and the status line (what is downloading, installing, being moved or
played), is `[data-part="sidebar-activity"]`: it keeps its height when nothing goes on and is not a
sidebar item, so `layout` neither moves nor hides it; the panel it opens is
`[data-part="popover"][data-id="activity"]`. While animations are on, what a toast used to say
appears in the live island, a pill at the top centre of the window that opens into a card:
`[data-part="live-island"]`, with the class of its tone (`accent`, `neutral`, `success`,
`warning`, `danger`), `data-phase` (`hidden`, `compact`, `expanded`) and `data-kind` (`error`,
`friend`, `info`). With animations off, toasts stay in the corner as `[data-part="toast"]`.

Use `layout` to reorder or hide; use CSS only for looks. Hiding a part with CSS that `layout`
cannot hide (window controls, settings) leaves the user without a way back.

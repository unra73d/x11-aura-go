# Desktop widgets: Add widget and edit mode

**In short:** The desktop menu now has one `Add widget` entry with a nested list of desktop widgets. Choosing one places it at the point where the user first right-clicked the desktop. In normal mode widgets do not move; a right click offers `Edit`. Edit mode is owned by the desktop part: it allows dragging, resizing and removing widgets with controls drawn by Aura. Lua widget files, the widget host, the placement store and the original desktop widget design are unchanged.

## 1. Why we changed this

The old desktop menu listed widget names directly, so every new widget grew the menu list. A left drag also moved widgets in normal use, while resizing and removal had no separate editing controls.

This change makes adding a widget a generic nested menu and adds a small edit mode in `internal/deskwidget`. The desktop part owns the mode and its controls, so a Lua widget needs no edit API and a custom widget appears with the same controls.

## 2. What is different

**For the user**

- The desktop menu keeps its existing entries and has one `Add widget` entry. It opens a list of desktop widgets, without bar widgets. Picking one creates the widget at the point where the user first right-clicked the desktop.
- In the normal mode a widget does not move. A right click on a widget anywhere in its rectangle opens a menu with `Edit`.
- `Edit` enters edit mode. A left drag from anywhere in a widget's rectangle moves it. A right click offers `Small`, `Medium` and `Large`, with the current size marked and no `Remove`.
- In edit mode Aura draws a 30×30 trash icon at each widget's top-left corner and a 32×32 `×` at the top-right corner of each monitor that has widgets. Clicking the trash removes that widget; clicking `×` leaves edit mode and removes the controls.
- The controls are drawn by Aura, not by the widget file. They appear on a custom widget that knows nothing about edit mode.
- Edit mode is not saved. A reload, a new login or stopping the part starts in normal mode. Losing the compositor or changing monitors also calls `stopEditing`; edit mode does not return when the compositor or monitor returns.
- Cross buttons exist only while a compositor is available and only on monitors with widgets.

**Not in this change**

- No change to Lua widgets, `internal/widget`, the placement file or its format, power/status data, monitors, shadows, fonts or visibility rules.
- No settings page, session key or stored edit state.
- No automatic two-monitor scenario in the one-screen test container; the multi-monitor edit case is manual in [desktop-widgets.md](../desktop-widgets.md).

## 3. How it works

| Part | What it does | What it does not know |
|---|---|---|
| Desktop menu ([`internal/menu`](../../internal/menu/main.go)) | Adds the `Add widget` entry, builds its nested list, keeps the first click point and places the chosen widget | How the desktop part draws or edits a widget |
| Desktop part ([`internal/deskwidget`](../../internal/deskwidget/edit.go)) | Normal/edit modes, pointer handling, Aura controls, close windows and their cleanup | Lua, placement file format or monitor layout |
| Widget files and host ([`internal/widget`](../../internal/widget/host.go)) | Draw and run widgets as before | Edit mode and its controls |
| Placement store ([`internal/desk`](../../internal/desk/desk.go)) | Store and return placements through the existing API | Edit mode |

### Desktop menu: Add widget and its nested list

[`entry`](../../internal/menu/entries.go) has a `submenu` field holding the nested list. [`desktopEntries`](../../internal/menu/entries.go) keeps the existing desktop entries and appends one `Add widget` entry only when `widget.List(widget.PlaceDesktop)` is not empty. Its `submenu` has one row per desktop widget, labelled with the readable name (`-- Name`, else its id); selecting a row calls [`placeWidget`](../../internal/menu/entries.go) with `x`, the widget id and the original click point `at`.

[`menu.Main`](../../internal/menu/main.go) reads the pointer root point `at` before opening the first menu and creates one shared `events := x.Events()` (`internal/menu/main.go:69-77`). The nested list is opened in the same menu process and event loop; there is no second `choose()` or second X event reader. `at` is kept through both menus, so the placement uses the first right-click point, not where the nested list was clicked. [`placeWidget`](../../internal/menu/entries.go) stays as before: it reads monitors with `screens.Read`, calls `desk.Add`, then `conf.Reload("aura-deskwidget")`. The widget list remains filtered by `PlaceDesktop`, so bar widgets never appear.

### Desktop part: normal and edit modes

Edit state is a flag in [`view`](../../internal/deskwidget/view.go), owned by `internal/deskwidget`; it is never written to `desktop-widgets` or any file. [`edit.go`](../../internal/deskwidget/edit.go) implements `startEditing`, `stopEditing` and `syncCloseButtons`. Each [`item`](../../internal/deskwidget/view.go) remembers the edit state drawn into its cached picture as `item.edit`.

[`view.press`](../../internal/deskwidget/input.go):

- checks first whether the press is on one of the edit cross windows; a left press on a cross calls `stopEditing` and returns;
- otherwise finds the widget through `itemAtWin`;
- in normal mode a left press does nothing; a right press opens a popup with one row, `Edit`, whose action calls `startEditing`;
- in edit mode a left press inside the trash rectangle removes the widget; another left press starts the existing drag with its press offset; a right press opens the existing widget menu with `Small`, `Medium`, `Large` (current size marked) and no `Remove` row.

[`view.openMenu`](../../internal/deskwidget/input.go) builds its rows from the edit flag: `Edit` in normal mode, or the three size rows in edit mode. `motion` and `release` stay as before; a drag starts only in edit mode, so dragging in normal mode never moves a widget. `setSize` and drag saving update the item immediately and queue `desk.Set` through the existing FIFO store worker.

`startEditing` and `stopEditing` toggle the flag, refresh the close buttons and ask visible items to redraw. The draw comparison in [`view.requestDraw`](../../internal/deskwidget/view.go) includes `item.edit`, so an unchanged SVG is repainted when the trash icon appears or disappears; hidden items draw with the current state on their next show. No Lua file knows about the mode. Reload, part close and stop call `stopEditing` and destroy the overlay windows. A failed-write `apply` refreshes the close-button set when items change. Removing a widget updates or removes its monitor's cross.

### Aura controls and overlay windows

The trash icon and `×` are drawn by Aura through `view.paint.IconButton`, not by `ui.DrawSVG`/`ui.DrawIcon` and not by Lua. The trash is 30×30 and the cross is 32×32 (`internal/deskwidget/edit.go:11-15,43,96`).

- **Trash icon on each widget:** a single `trashRect` helper computes the content top-left rectangle used for both drawing and the `press` hit test. `view.requestDraw` calls `ui.Shadow` as before, then, when editing, draws the trash with `v.paint.IconButton` into the padded widget picture before `win.put`. The widget window keeps its existing full-content input shape, so the trash needs no extra shape or X window.
- **Exit cross on each monitor with widgets:** `syncCloseButtons` keeps one small override-redirect `aura-deskwidget` window per monitor that has at least one item with a present `mon`, only while editing and `v.composited`. Each is a `_NET_WM_WINDOW_TYPE_DESKTOP` window placed at the top-right of `mon.Area()` with the 32×32 `×` image; its whole small window is the click target for `stopEditing`. `view.check` and `view.syncVisible` call `syncCloseButtons`. If the compositor is lost, `view.check` calls `stopEditing`; a monitor change also calls `stopEditing` (`internal/deskwidget/run.go:167-171,194-199`). Edit mode therefore ends on a compositor or monitor change and is not restored when either returns.
- **Stacking and cleanup:** `view` passes the close windows before the widget windows to [`restack`](../../internal/deskwidget/window.go) (`internal/deskwidget/view.go:268-280`). `restack` stacks earlier entries higher, so crosses stay above widget windows and below ordinary windows. The close windows are included in `view.ours`, so root events caused by them are ignored. `stopEditing`, reload and part close destroy the close windows and free their GCs; `win.destroy` handles a window's cleanup.

## 4. What we decided, and what could go wrong

| We decided | Because | We rejected |
|---|---|---|
| One `Add widget` entry with a nested list in the same menu process, one shared `events := x.Events()` reader and the original click point | Keeps the menu generic for new widget files without a second `choose()`, a second X event reader or a new control protocol | Listing widget names directly in the first menu; a second menu process or reader; using the nested menu's click point for placement |
| Normal mode has no drag; right click offers only `Edit` | Prevents accidental movement and gives one discoverable path into editing | Dragging in normal mode or adding settings controls |
| Edit mode lives in `view`, with trash drawn in the widget window and the cross in a separate Aura window | Minimal changes; the trash reuses the existing input shape and the cross needs its own small clickable window | Per-widget trash overlay windows; drawing controls from Lua; saving edit mode in the placement file |
| Controls use `view.paint.IconButton`, 30×30 trash and 32×32 cross | Reuses the shared painted control and keeps the controls Aura-owned without new icon code or a Lua API | `ui.DrawSVG`/`ui.DrawIcon`, an icon font or a Lua edit API |
| One `trashRect` helper is shared by drawing and click testing | The drawn icon and its hit area cannot drift apart | Separate geometry in draw and input paths |
| Crosses exist only with a compositor and on monitors with widgets; compositor loss or monitor change ends edit mode; restack receives crosses before widget windows | Keeps desktop layer order and removes controls that cannot work or have no widget; earlier restack entries stack higher | Crosses above ordinary windows; stale crosses after monitor/widget loss; edit mode returning when a compositor or monitor returns |

**Risks**

- A visible widget redraws once when edit mode begins and once when it ends, because its cached picture gains or loses the trash icon. Normal-mode value changes still do not cause redraws.
- On two monitors, each monitor with widgets has its own `×`; the one-screen test container proves the single-monitor automatic case and the two-monitor case is covered manually in [desktop-widgets.md](../desktop-widgets.md).
- A monitor change ends edit mode through `stopEditing`; returning monitors do not restore it. Removing a widget updates or removes its monitor's cross; a monitor with no widgets has no cross.
- Clicking a cross while a widget is covered by an opaque window cannot reach it, because both are in the desktop layer; this matches the stacking rule.
- A widget that draws at its top-left corner has the trash icon drawn over it only in edit mode; the widget file is unchanged.
- The nested list must place the widget at `at` captured before the first menu; using the nested menu's click point would move the widget to the wrong place.

## 5. Reference

- Source: [`internal/menu/main.go`](../../internal/menu/main.go), [`internal/menu/entries.go`](../../internal/menu/entries.go), [`internal/menu/menu.go`](../../internal/menu/menu.go), [`internal/deskwidget/edit.go`](../../internal/deskwidget/edit.go), [`internal/deskwidget/input.go`](../../internal/deskwidget/input.go), [`internal/deskwidget/view.go`](../../internal/deskwidget/view.go), [`internal/deskwidget/run.go`](../../internal/deskwidget/run.go).
- Menu words: `Add widget`, `Edit`, `Small`, `Medium`, `Large`; no `Remove` in edit mode. `Add widget` is absent when `widget.List(widget.PlaceDesktop)` is empty.
- Menu API: `entry.submenu`; `desktopEntries(x, at)`; one shared `events := x.Events()` in `menu.Main` (`internal/menu/main.go:69-77`); `placeWidget(x, id, at)` then `desk.Add` and `conf.Reload("aura-deskwidget")`.
- Edit API: `startEditing`, `stopEditing`, `syncCloseButtons`, `item.edit`, `view.press`, `view.openMenu`, `view.requestDraw`, `view.check`, `view.syncVisible`, `view.ours`, `restack`, shared `trashRect`.
- Geometry and timing: trash 30×30 at content top-left; cross 32×32 at the top-right of `mon.Area()`; `internal/deskwidget/edit.go:11-15,43,96`; `internal/deskwidget/view.go:268-280` for restack order; `internal/deskwidget/run.go:167-171,194-199` for monitor-change stop.
- User-visible promise: [desktop-widgets.md](../desktop-widgets.md). Original feature archive: [2027-01-02-desktop-widgets.md](2027-01-02-desktop-widgets.md). Scenarios: [`test/scenario`](../../test/scenario).

## 6. Notes for the programmer

- Keep `entry.submenu` and the one shared `events := x.Events()` in `menu.Main`; do not add a second `choose()` or cache a new click point. Build the `Add widget` submenu from `widget.List(widget.PlaceDesktop)`, omit the row when that list is empty, and pass the original `at` into `placeWidget`.
- Keep edit state in `view` only, and keep `item.edit` in the draw comparison so toggling edit mode repaints icons without changing Lua. Do not store edit state in `desk` or the placement file.
- Use `view.paint.IconButton` and the 30×30/32×32 sizes; use the single `trashRect` helper for both drawing and `view.press`. Do not add an alpha shape or a per-widget trash window.
- Create close windows only while `v.editing && v.composited`, one per monitor with a present item; refresh them from `syncCloseButtons` through `check`/`syncVisible`, and remove them on widget removal. On compositor loss or monitor change call `stopEditing`, never restore edit automatically. Include close windows in `view.ours` and pass them before widget windows to `restack` so they stay above widgets and below ordinary windows.
- Reload, part close and stop must call `stopEditing` and destroy overlay windows. Keep the user-visible cases in [desktop-widgets.md](../desktop-widgets.md) in step with the manual two-monitor case.

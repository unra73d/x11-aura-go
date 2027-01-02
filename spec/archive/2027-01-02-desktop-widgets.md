# Desktop widgets

**In short:** Aura shows widgets on the wallpaper under the windows. They are ordinary Lua widget files, marked with `place = "desktop"` and run by the same widget host as the bar widgets. A desktop part draws them in override-redirect windows, moves, resizes and removes them from the desktop itself, and keeps their place, size and monitor in `~/.config/aura/desktop-widgets`. The built-in `Desktop Clock` and `Status` are widget files; `Status` reads its own battery and memory data with `io.open`.

## 1. Why we changed this

The wallpaper has room for the clock and for a quick view of battery and memory, but the widget host only knew bars. Everything that placed, drew, saved or resized a bar widget lived in the dock and panel, and some widget data was computed in Go.

We reuse the existing widget host, menu and drawing instead of adding a second widget system. A widget file declares where it lives, the desktop part owns the windows and the placement file, and a widget computes everything it shows by itself.

## 2. What is different

**For the user**

- The desktop is empty out of the box. A right click on an empty place opens the usual desktop menu, now with the desktop widgets after its existing entries: `Desktop Clock`, `Status` and any user widget file marked for the desktop. Bar widgets are not in that list.
- Choosing one places it at the click point on the monitor under the pointer. A left drag from anywhere in its rectangle moves it; a right click anywhere in its rectangle offers `Small`, `Medium`, `Large` and `Remove`, with the current size marked. There is no edit mode, no handles and nothing about desktop widgets in the settings window.
- The place, size and monitor stay after a reload, a new login and a session crash. A removed widget stays removed. A widget whose monitor is absent waits and returns with the monitor; its line stays in the file.
- `Desktop Clock` shows the time in large thin digits and the date below in small lowercase letters in the theme accent colour, for example `saturday · 2 january`.
- `Status` shows the battery percent, the time left and memory used out of total, for example `73%`, `2 h 14 min left`, `5.2 / 15.6 GB`, with one solid continuous bar for the battery and one for memory. A connected charger shows `charging` and no time; no battery shows only memory. All labels and text are English.
- Widgets have no cards, plates or dark spots. The wallpaper and the moving lights show between and around them. A soft shadow under every drawn part keeps them readable on a light wallpaper.
- With no compositor no widget is shown. When a widget is completely covered by opaque windows, or the screen is locked or off, it does not draw and its timers pause. Any visible piece keeps it updating, and a translucent window does not hide it. When a shown value does not change, nothing is repainted.
- Theme colours and fonts reach the widgets on reload without a new login. A font path change redraws every visible widget even when its SVG text and size stay the same.

**Not in this change**

- No tooltips, widget menus, popups or questions for desktop widgets; the right click on a widget belongs to the desktop part.
- No settings page and no session setting for desktop widgets.
- No change to bar widgets or their visuals.
- No automated two-monitor test; the container has one screen and that case stays manual.
- No replacement of the existing desktop menu entries.
- No CPU measurement of the compositor outside the session or of graphics hardware.

## 3. How it works

| Part | What it does | What it does not know |
|---|---|---|
| Widget file ([`internal/widget/widgets`](../../internal/widget/widgets)) | Draws the widget, reacts to size and pointer requests, computes its own data | Which window shows it |
| Widget host ([`internal/widget`](../../internal/widget/host.go)) | Reads and runs the Lua files, declares their place, passes on pictures and clicks, pauses timers when hidden | What any particular widget is for |
| Placement store ([`internal/desk`](../../internal/desk/desk.go)) | Owns `desktop-widgets`, its format, ids and locked edits | X windows, monitors and drawing |
| Monitor layout ([`internal/screens`](../../internal/screens/screens.go)) | Reads monitors; gives each a key and a rectangle after turning | Desktop widgets |
| Desktop part ([`internal/deskwidget`](../../internal/deskwidget/run.go)) | One window per widget, input, shadow, visibility, reload and the background file worker | How a widget draws or where its data comes from |
| Desktop menu ([`internal/menu`](../../internal/menu/entries.go)) | Adds widget entries to the desktop menu and creates a placement through the store | How the part shows the widget |
| Shared helpers ([`internal/ui`](../../internal/ui/cover.go), [`internal/pix`](../../internal/pix/blur.go)) | Shadows, input shape, opaque coverage, DPMS, fonts, SVG drawing | Widgets |

### Widget files and the host

A Lua file may contain a top-level assignment `place = "desktop"`. The host parses the chunk and looks only at top-level string assignments to `place`, without running the file; without the mark, or with any other value, the widget lives in a bar. [`widget.Place`](../../internal/widget/host.go) has `PlaceBar` and `PlaceDesktop`. [`widget.Information`](../../internal/widget/host.go) carries `Place`; [`widget.List`](../../internal/widget/host.go), `widget.Exists`, [`Host.Has`](../../internal/widget/host.go) and [`Host.NewCopy`](../../internal/widget/host.go) filter by place. The settings window and both bars ask for `PlaceBar`; the desktop menu and the desktop part ask for `PlaceDesktop`. A bar never receives a desktop widget and the desktop never receives a bar widget, with no special case for the built-in names.

[`Host.NewCopy`](../../internal/widget/host.go) keeps the declared place of each script. [`Host.Reload`](../../internal/widget/host.go) restarts changed files and stops removed ones; a user file with the name of a built-in replaces it in the same host. On reload the bar and the desktop rebuild their copies, so a file whose place changed moves between them. A missing widget file keeps its placement line in the desktop file; it has no window until the file returns.

The host gives every widget the same general tools: SVG drawing and [`aura.text_width`](../../internal/widget/lua.go), timers (`aura.every`, `aura.after`), standard `io.open`, commands (`aura.run`, `aura.start`), theme colours and the font. It has no call that reads or computes another widget's data, and Go code does not name a widget. [`widget.ThemeOf`](../../internal/widget/host.go) turns a [`conf.Theme`](../../internal/conf/conf.go) into the widget colours, shared by the dock and the desktop. [`Host.SetFont`](../../internal/widget/host.go) stores the theme font path.

For text the host uses three faces: [`ui.FontSet`](../../internal/ui/fonts.go) holds thin, regular and bold. [`ui.OpenFontSet`](../../internal/ui/fonts.go) opens regular and bold from the theme or system font as before, and the thin face from an embedded font. [`ui.DrawSVGWidget`](../../internal/ui/svg.go) picks the face from `font-weight`: bold or 600 and above uses bold, `lighter` or 300 and below uses thin, everything else uses regular. `aura.text_width` keeps its two parameters (regular and bold). The embedded `DejaVuSans-ExtraLight.ttf` lives under [`internal/ui/fonts`](../../internal/ui/fonts), and its licence is [`licenses/dejavu.txt`](../../licenses/dejavu.txt).

### The status widget reads its own data

[`status.lua`](../../internal/widget/widgets/status.lua) gets every value from files with `io.open`. It runs no command: no `aura.run`, `io.popen` or `os.execute`. It uses only the general host tools: `io.open`, `aura.every(2)`, `aura.text_width`, SVG drawing and the theme colours.

- **Batteries:** it probes `/sys/class/power_supply/BAT0` through `BAT15` without listing a folder. A folder with a readable `capacity` is a battery; it reads `status` too. For stored charge and draw it tries `energy_now` with `power_now`; if that pair is not readable it tries `charge_now` with `current_now`, and reads `voltage_now` to convert a charge pair into energy.
- **Mains:** it tries `/sys/class/power_supply/<name>/online` for `AC`, `ACAD`, `ADP1`, `AC0`, `AC1`, `AC2`, `ADP0` and `ADP2`. If at least one is readable, the computer is plugged when any readable value is not `0`. If none is readable, it falls back to the battery `status`: `Charging`, `Full` or `Not charging` means plugged.
- **Memory:** it reads `/proc/meminfo` and takes `MemTotal` and `MemAvailable` in kB.

It computes:

- **Percent:** the average of the readable battery capacities, each clamped to 0..100, then floor and capped at 100. No readable capacity means no battery data.
- **Time left:** only when not plugged. For every battery with a complete pair and a draw above zero, it adds stored charge and draw to two totals. A missing pair, unreadable file, zero charge or zero draw leaves that battery out without clearing the time from the others. When some batteries use energy/power and others use charge/current, the charge pair is converted with its `voltage_now`; without voltage that battery is left out of the sum. Time is `total stored / total draw` hours, rounded to whole minutes. No positive total means no time, only the percent.
- **Memory:** total bytes = `MemTotal * 1024`; used bytes = `max(0, MemTotal - MemAvailable) * 1024`. A missing or malformed line means no memory data.

When plugged, the battery note is `charging` and there is no time. With no battery only memory is shown; with neither source the picture is empty. The strings, bars and colours are fixed by the look below.

### Built-in widgets and exact look

Both built-ins are ordinary embedded Lua files under [`internal/widget/widgets`](../../internal/widget/widgets), with a first-line comment as the readable name and `place = "desktop"`. No Go code knows their names.

[`desktop-clock.lua`](../../internal/widget/widgets/desktop-clock.lua) has `width = min(most, floor(height * 2.8))`; `every(1)` checks the minute text `%H:%M` and calls `aura.redraw` only when it changes. It draws one SVG with no background shape: the time in 24-hour `%H:%M`, font size `floor(0.82 * height)`, `font-weight="200"` (the thin face), hours and minutes in `text`, the colon in `accent`; below it the date, font size `max(9, floor(0.095 * height))`, lowercase English weekday and month names in `weekday · day month`, for example `saturday · 2 january`, in `accent`; text anchored at the left, time line height about `0.9 * timeSize`, date gap about `0.07 * height`. There is no box or plate.

[`status.lua`](../../internal/widget/widgets/status.lua) has `width = min(most, floor(height * 2.4))`; `every(2)` reads its files, formats the shown values and calls `aura.redraw` only when a shown string or bar fraction changes. It draws no background shape. With a battery there are two cells side by side, separated by a 1-pixel vertical line in `text` at 20% opacity; with no battery the memory cell fills the whole width. Each cell has a small label (`BATTERY`, `MEMORY`, in capitals) at `max(8, floor(0.08 * height))` in `text` at 55% opacity; a large value at `floor(0.22 * height)` in `text`; the memory unit `GB` at `max(8, floor(0.10 * height))` in `text` at 65% opacity, with one visible space before `GB`; a note line at `max(8, floor(0.09 * height))` in `text` at 65% opacity; and at the bottom one solid horizontal bar, height `max(3, floor(0.028 * height + 0.5))`, full width of the cell: track in `text` at 20% opacity, filled part from the left in `accent`. The battery bar fill is `percent/100`; the memory bar fill is `used/total` clamped to 0..1. Battery note: `charging` (lowercase) when plugged, otherwise the time left when known, otherwise empty. Formats: percent `73%`; time left `2 h 14 min left`, `5 h left` when minutes are zero, `45 min left` under an hour, minimum `1 min left`; memory `5.2 / 15.6 GB` with one decimal in GiB (`bytes / 1024^3`). If the memory value and unit do not fit the cell, both font sizes and the gap shrink together. Without battery data its cell is omitted; without memory data the memory cell is omitted; both missing leaves an empty SVG. All words are fixed English text.

Both use theme colours only; the shadow is drawn outside the SVG by the desktop part. The embedded thin face is `DejaVuSans-ExtraLight.ttf` under [`internal/ui/fonts`](../../internal/ui/fonts) with its licence in [`licenses/dejavu.txt`](../../licenses/dejavu.txt). The bar widgets keep their regular and bold faces and their SVG, now with the same weight selection.

### Placement file, monitor areas and storage

[`internal/desk`](../../internal/desk/desk.go) is the one owner of `~/.config/aura/desktop-widgets`. It uses [`conf.File`](../../internal/conf/edit.go) text rules with repeated keys:

```
# Desktop widgets: place.<id> = WIDGET MONITOR X Y SIZE
place.1 = desktop-clock eDP:1a2b3c 80 96 m
place.2 = status eDP:1a2b3c 84 356 m
```

`X` and `Y` are the top-left of the widget's content box in pixels from the top-left of that monitor, independent of the monitor's position in the root window. `SIZE` is `s`, `m` or `l`; `MONITOR` is [`screens.Output.Key()`](../../internal/screens/screens.go), the same key the monitors file uses (`Name` plus six bytes of the EDID SHA-256 as hex). The widget rectangle uses [`screens.Output.Area()`](../../internal/screens/screens.go), which is `At` plus the size after turning, so a turned monitor keeps the right place and size. [`screens.Read`](../../internal/screens/screens.go) returns an error without RandR and invents no fallback monitor; the desktop part then shows no widget, and the menu adds none.

Malformed lines and unknown sizes are skipped one by one; a missing file is an empty list; unknown keys and comments stay on save. IDs are decimal strings; `Add` gives the next number after the largest existing one.

[`desk.Read`](../../internal/desk/desk.go) returns placements in file order without taking the lock because `Save` writes a new file atomically by rename. [`desk.Add`](../../internal/desk/desk.go) locks, reads, assigns an id, appends and saves. [`desk.Set`](../../internal/desk/desk.go) replaces the entry named by `p.ID` with the whole value `p`, never changes `p`, and fails when the id is gone, the size is unknown or the stored line is malformed. [`desk.Remove`](../../internal/desk/desk.go) deletes only that key, and succeeds when the id is already absent. All three take their `flock` on the config directory only around their own open-parse-format-save and run no callback or non-file work inside it. The file is not a settings page and has no settings key.

### The desktop part and its windows

[`internal/deskwidget`](../../internal/deskwidget/run.go) is a part of the desktop process, always present in [`session.Config.parts`](../../internal/session/desktop.go) with `Name: "deskwidget"` and `Run(p, locked)`. It has the entry `{"aura-deskwidget", true, true}` in [`conf.Programs`](../../internal/conf/reload.go), so reload and theme reload reach the desktop process. There is no session key to turn it off.

[`Run`](../../internal/deskwidget/run.go) opens the shared host with `widget.Shared()`, starts the store worker with `p.Go`, and loops over X events, `p.Reload`, `v.posts` and timers. The main loop does no work with the placement file, theme file or widget reload: every read or write of `desktop-widgets`, every `conf.LoadTheme`, every `ui.NewPaint`, every `widget.Host.Reload` and every `desk.Read` runs in the store worker. The one lazy exception is font opening for text: `Host.SetFont` only stores a path, and a Lua workspace opens its [`ui.FontSet`](../../internal/ui/fonts.go) once per changed path in `ensureFonts` when it next draws, not on every X event. Monitors come from [`screens.Read`](../../internal/screens/screens.go) in the loop, refreshed on RandR screen changes, the two-second check and the first reload result. On a reload result the main loop takes the ready theme, paint and placements, updates font path and visibility, and creates or removes copies as needed.

Each placed widget has its own 32-bit override-redirect window of class `aura-deskwidget` and type `_NET_WM_WINDOW_TYPE_DESKTOP`, created by [`win`](../../internal/deskwidget/window.go) with `ui.X.Window` and `SetType`. One window per widget lets a drag move one window and gives each widget its own input region. A window exists and is mapped only when a compositor owns `_NET_WM_CM_S0` (`x.Composited()`); without a compositor items keep their copies but windows are unmapped and nothing is drawn. When the compositor returns, the same windows map and draw again.

S/M/L are content heights `96`, `144` and `216` pixels; medium is the default. The width comes from the widget's `width` function: the part calls `Host.Width` with `State{H: height, Most: monitor width}`. A widget without `width` keeps the host's square rule, so its three sizes differ. `Desktop Clock` returns `min(most, floor(height * 2.8))`; `Status` returns `min(most, floor(height * 2.4))`. The content box is `W`×`H`; the window is larger by `ui.ShadowPad` (14 pixels) on every side. `win.setContent` places the window at `(monitor.X + X - 14, monitor.Y + Y - 14)`, so the content sits at the placement point.

The picture comes from `Host.Draw(copy, State{W, H, Theme: ...})`. The part remembers the last SVG, image size and font path per item. If all are equal, it does not touch the window, shadow or input shape. When they differ, [`ui.Shadow`](../../internal/ui/shadow.go) pads the picture with a soft shadow: alpha mask from the content, [`pix.BlurAlpha`](../../internal/pix/blur.go) with sigma 4, shifted down 2 pixels, black with alpha capped at 0.55, composited under the content. `win.put` puts the padded picture into the window and sets the input shape.

The input shape is the whole content rectangle, not the drawn pixels. [`ui.ContentShape`](../../internal/ui/shape.go) sets the X Shape input region to one `W`×`H` rectangle at the shadow padding; the padded shadow stays outside the region. Every point of the content rectangle catches a press, drag or right click, including gaps between thin digits and transparent parts of a sparse picture. Everything outside the content rectangle passes clicks through to the desktop and the windows below.

[`restack`](../../internal/deskwidget/window.go) keeps the order wallpaper, sky, desktop widgets, ordinary windows. After mapping, root structure or property changes (debounced 200 ms like the live sky) and the two-second check, it lowers widget windows with `StackModeBelow`, finds the topmost root child of type `_NET_WM_WINDOW_TYPE_DESKTOP` that is not ours (the live sky), and stacks our windows just above it with `StackModeAbove`. The sky lowers itself on its own updates, which also puts it below the widgets. Changes caused by our own stacking are ignored so the part does not loop.

### File work outside the event loop

The part owns one store worker goroutine started with `p.Go`. The main loop sends jobs to an in-memory FIFO queue and never waits for disk during normal work: a mutex guards only appending or popping a job (no file or X work under it), and a non-blocking wake signal tells the worker there is work. The worker runs one job at a time in order and sends results through `postStore` onto `v.posts`; `postStore` gives up when `p.Done()` or the store stop signal closes. Jobs carry values only, copied when queued: `set(Placement)`, `remove(id)` and `reload`. The first reload runs on start.

When the main loop stops, `stopStore` closes the store stop signal; the worker finishes the job in hand and then every job already in the FIFO in order, including a `reload`, closes its `done` channel, and `Run` waits for it before returning `p.Err()`. A failed `set` or `remove` logs the error and calls `readAgain` (`desk.Read`) and posts the placements it read, even while stopping; results posted once the part is stopping are dropped. A drag, size or Remove queued just before logout, restart or a stop therefore still reaches the file; this wait happens only at shutdown.

- `set` calls `desk.Set(p)`, `remove` calls `desk.Remove(id)`, and `reload` calls `conf.LoadTheme()`, `widget.Host.Reload()`, `desk.Read()` and `ui.NewPaint(theme)`; the result carries the theme, its paint and the placements.
- The FIFO queue is the only ordering: a write queued before a reload runs before its read, one queued after runs after it. Rapid changes reach the file in the order made, and the last one wins.
- The main loop reacts to a drag release, a size pick or Remove at once: the window is already moved, resized, redrawn or destroyed, and the new value is queued. There are no revisions, generations, saved copies or rollback. A successful write needs no reply because the window already shows the value. If a write fails, the worker logs the error, reads the file again with `desk.Read` and posts the placements it read; the main loop applies them to its items and windows, so the screen shows what the file holds. A failed read is logged and leaves the current state alone.
- `p.Reload` cancels the drag and menu and queues a `reload`. The worker reads the theme, builds `ui.NewPaint`, reloads widget files and reads placements, then posts them together; the main loop takes the new `ui.Paint` and theme without opening a file and applies font and copies in one pass. There is no generation to compare: the last posted read wins. The menu's add runs in the short-lived menu process, so its own write blocks no event loop.

### Controls on the desktop

- **Left drag:** a left press anywhere in a widget's content rectangle records the pointer offset from the content top-left. Motion with the button held moves the window with `ConfigureWindow` to `pointer - offset` in root coordinates, with no redraw. Release selects the monitor under the pointer, then the monitor under the content top-left, then the widget's current monitor, converts the content position to that monitor's offsets, updates the local placement and queues `desk.Set(place)` to the store worker; the window is already where the user released it. A click without movement saves nothing new.
- **Right click on a widget:** opens one override-redirect popup window of the part, drawn with the shared `ui.Menu`, at the pointer, with `Small`, `Medium`, `Large`, `Remove` and the current size marked. Choosing a size updates the item locally, asks `Host.Width` again, redraws at once and queues `desk.Set` with the new size; `Remove` destroys that window and copy at once and queues `desk.Remove(id)`. A failed write is handled by the worker reread above. Escape or a click outside closes the menu.
- **Right click on empty desktop:** stays the window manager's `pressDesktop` path, which starts `aura-menu desktop`; the part adds no second root handler. [`menu.desktopEntries`](../../internal/menu/entries.go) appends one entry per `widget.List(widget.PlaceDesktop)` after the existing entries, labelled with the widget's readable name (`-- Name`, else its id). Choosing one runs [`menu.placeWidget`](../../internal/menu/entries.go): it reads `screens.Read`, chooses the monitor containing the click point (else the primary or first on monitor), calls `desk.Add(Placement{Widget: id, Monitor: key, X: click - monitor.Area().Min, Y: ..., Size: desk.Medium})` and then `conf.Reload("aura-deskwidget")`. The menu process exits after the choice, and the desktop process reloads the part through its store worker. Choosing the same widget twice adds a second placement with its own id; the menu always offers all desktop widgets.

### Visible and draws only when needed

The part computes per item:

```
visible = composited && !locked() && ui.ScreenOn(x) && monitorPresent && Uncovered(contentRect) != empty
```

[`ui.ScreenOn`](../../internal/ui/screen.go) is the DPMS query shared with the live sky: it reports off only when the DPMS extension answers and the power level is not on. `locked()` is the session closure passed to the part. [`ui.Uncovered`](../../internal/ui/cover.go) subtracts from the content rectangle the rectangles of viewable **opaque** windows in `_NET_CLIENT_LIST_STACKING`: client geometry translated to the root and expanded by `_NET_FRAME_EXTENTS`. A window is opaque only when its depth is 24 and `_NET_WM_WINDOW_OPACITY` is absent or full (`0xffffffff`); a depth-32 window or one with smaller opacity is translucent and does not cover the widget. A fully covered widget stops drawing; one uncovered piece keeps it updating. `_NET_WM_OPAQUE_REGION` is not read.

[`view.updateVisible`](../../internal/deskwidget/visibility.go) sends `Host.SetVisible(copy, visible)` only when it changes. While false, the Lua timers of that copy are paused, and the part ignores `RedrawWidget` and does not call `Host.Draw`. When it becomes true, the part sets visibility and asks for an immediate draw, so values changed while covered or locked appear as soon as any piece is visible again. Locked, off and fully covered widgets keep their windows mapped and draw nothing; with no compositor or an absent monitor the window is unmapped.

Events that can change visibility include root `SubstructureNotify` (map, unmap, move, resize, destroy), selected property changes (`_NET_CLIENT_LIST_STACKING`, `_NET_ACTIVE_WINDOW`, `_NET_CURRENT_DESKTOP`, `_NET_SHOWING_DESKTOP`), RandR screen changes and a two-second check for lock, DPMS, compositor, monitors and stacking. The check timer runs only while at least one placement exists; with no placements the part waits only for reload and X events. No animation timer runs in the part; the sky keeps its own.

`RedrawWidget(copy)` from the host is handled only for a visible copy. It requests `Host.Draw`, compares the returned SVG, image size and font path with the last drawn ones, and skips `Shadow`, `PutImage` and `ui.ContentShape` when they are equal. The built-in clock and status compare their values before `aura.redraw`, so they ask for a redraw only on change. A user widget that calls `aura.redraw` with unchanged output still has its Lua `draw` called, because only Lua knows its data, but the window receives no damage and no pixels change.

On reload [`view.applyTheme`](../../internal/deskwidget/store.go) takes the new theme, font path and ready paint. The item keeps the font path it was drawn with; the draw comparison includes that path, so a new font path redraws every visible item once even when SVG and size match. Hidden items keep the new state and draw with it when they next become visible. Colour changes need no separate flag because the SVG text contains the theme colours.

### Errors and the part

The `widget.Bar` methods `OpenWidgetMenu`, `OpenPopup` and `OpenAsk` are no-ops on the desktop; `Post`, `RedrawWidget` and `WidgetFailed` work as above. A widget error or timeout (the host stops a call after 5 seconds and keeps the script stopped until its file changes) marks only that placement: the part logs the error, unmaps its window and keeps drawing the others; reloading a fixed file brings it back. A malformed placement line is skipped. Only a lost X connection ends the part, and the watcher starts it again.

## 4. What we decided, and what could go wrong

| We decided | Because | We rejected |
|---|---|---|
| One widget host serves bars and the desktop; the file declares its place | A new widget file works in either place without a host change or a name special case | A separate desktop host, which would duplicate the contract; a list of built-in names, which would drift |
| One override-redirect 32-bit DESKTOP window per widget, above other desktop windows and below ordinary windows | It stays transparent over the moving sky, lets a drag move one window, and the whole content rectangle can take input without the window manager | A managed DESKTOP window, which the window manager frames and stacks; one full-screen layer, which repaints everything on one drag and needs one huge input shape |
| The X input shape is the whole content rectangle; only the shadow padding and outside pass clicks through | Clicks on thin digits and sparse pictures should still reach the widget; hit regions stay simple and predictable | An alpha threshold shape, which drops clicks on transparent gaps and makes the hit region change with every picture |
| Extend the desktop menu in the short-lived menu process instead of adding a root handler or an X property | The existing menu path and entries stay; the manager adds a placement through the shared store, then the part reloads | A second root button handler in the desktop part, which gives two menus; an X property protocol to the running part, which fails when it is absent |
| One shared placement package with value calls and one FIFO store worker | The file format and monitor keys need one owner, and the event loop must not wait for a disk; queued writes must survive logout or restart | File work in the event loop, which blocks dragging and drawing; callbacks under the file lock; revisions, generations and saved copies for rollback, which are too much for one small file |
| Widgets compute their own data; the host and Go expose only general tools and no widget-specific call | A new widget needs only a new file, and one value has one owner | Host calls such as battery or memory data or shared Go reads, which would make Go know particular widgets |
| An embedded thin font and a shadow blurred from the picture alpha | The container and some machines lack an ExtraLight system face; the SVG renderer has no blur filter | Depending on a system thin font, faking thin with opacity or a smaller regular face, or an SVG filter |
| Visibility per widget from opaque windows only, with timers paused through `Host.SetVisible` | A widget under a translucent window still updates; an opaque window covering it stops drawing and damage | Hiding by full-screen heuristics, counting translucent windows as covering, hiding a whole monitor layer, or redrawing on a timer |
| Skip shadow, image and shape work when SVG, image size and font path match; skip drawing when hidden | Repainting identical output causes damage and costs processor time | Repainting on every timer tick; assuming a Lua `draw` call always means a visible change |

**Risks**

- The two-monitor choice cannot be checked automatically in the one-screen test container; that case stays manual. Coordinates are relative to the monitor and use `Output.Area()`, so rearranging or turning monitors keeps widgets on their monitor at the right size. A monitor that disappears hides its widgets without deleting their lines.
- `/sys/class/power_supply` layouts differ between machines. `status.lua` tries `BAT0`..`BAT15`, energy/power or charge/current with voltage, the mains candidate list, and battery `status` as fallback. A missing pair or zero draw leaves one battery out of the time sum without zeroing the others. A missing battery or memory source only removes that cell.
- Opacity detection works from window attributes, not pixels: a viewable window counts as covering only with depth 24 and no opacity below `0xffffffff`, expanded by `_NET_FRAME_EXTENTS`. Aura's own widget windows are depth 32, so they never count as opaque cover for another widget. `_NET_WM_OPAQUE_REGION` is ignored.
- A window can change without a root event; the two-second check catches lock, DPMS, compositor, monitor and window state, while X events catch moves and stacking sooner. When hidden, no draw means no damage; becoming visible triggers an immediate draw with current values.
- Opening font faces after a font path change is one lazy file read in the widget workspace on the next draw, not on every event. The host has one font path for the process; the desktop and dock set it from the theme, so they agree with the default theme.
- At shutdown the worker drains every queued job, including a reload, and the part waits for it. A slow disk can delay the part's end, but a drop, size change or removal queued just before logout is not lost. No rollback is kept; concurrent writers are ordered by the file lock and the worker rereads after a failed write.
- Without a compositor no widget window is mapped. A widget error or timeout affects only its placement and leaves it blank until reload.

## 5. Reference

- **Widget file mark and built-ins:** top-level `place = "desktop"` string assignment in a Lua file; absent or any other value means a bar. [`Desktop Clock`](../../internal/widget/widgets/desktop-clock.lua) has `-- Desktop Clock`; [`Status`](../../internal/widget/widgets/status.lua) has `-- Status`.
- **Status data files:** batteries probed at `/sys/class/power_supply/BAT0`..`BAT15`: `capacity`, `status`, `energy_now`/`power_now`, fallback `charge_now`/`current_now`, `voltage_now` when converting a charge pair. Mains candidates `/sys/class/power_supply/{AC,ACAD,ADP1,AC0,AC1,AC2,ADP0,ADP2}/online`, with battery `status` fallback when none is readable. `/proc/meminfo` keys `MemTotal` and `MemAvailable` in `kB`; used = total − available; GiB = bytes / 1024³; percent is the floored average of clamped capacities capped at 100; time left = sum(stored)/sum(draw) hours when not plugged and draw > 0, rounded to whole minutes, minimum 1 minute.
- **Placement file:** `~/.config/aura/desktop-widgets`, [`conf.File`](../../internal/conf/edit.go) rules; `place.<id> = <widget> <monitor-key> <x> <y> <s|m|l>`; `x`, `y` content top-left from the monitor's top-left; monitor key from `Output.Key()`; rectangle from `Output.Area()` after turning; IDs decimal, next = max + 1; bad lines skipped; missing file = no widgets. `screens.Read` returns its error without RandR and makes no fallback monitor.
- **Placement API:** [`desk.Read`](../../internal/desk/desk.go) `() ([]Placement, error)`, `desk.Add(Placement) (Placement, error)`, `desk.Set(Placement) error`, `desk.Remove(id string) error`, types [`desk.Placement`](../../internal/desk/desk.go) and [`desk.Size`](../../internal/desk/desk.go) (`Small`, `Medium`, `Large`). `Set` takes a whole value by copy and touches only the entry named by its `ID`; the lock covers only the file read-modify-save; the desktop part calls these only from its FIFO store worker.
- **Opaque coverage:** a viewable client covers only with depth 24 and absent or full `_NET_WM_WINDOW_OPACITY` (`0xffffffff`), expanded by `_NET_FRAME_EXTENTS`; depth 32 or lower opacity is translucent. Coverage is tested against the content rectangle only.
- **Sizes and look:** content heights S=96, M=144, L=216, medium default; clock width = `min(most, floor(height × 2.8))`, status width = `min(most, floor(height × 2.4))`; shadow pad 14 px, Gaussian sigma 4, shifted down 2 px, black alpha capped 0.55; input shape is the whole content rectangle `W`×`H`; clock time `0.82×H` weight 200 in text with accent colon, date `max(9, 0.095×H)` lowercase accent; status labels `BATTERY` and `MEMORY` capitals at `max(8, 0.08×H)`, value `0.22×H`, unit `max(8, 0.10×H)`, note `max(8, 0.09×H)`, bar height `max(3, floor(0.028×H + 0.5))`, track text 20% / fill accent; battery note `charging` or time left; memory `used / total` one decimal in GiB with one space before `GB`.
- **Widget menu words:** `Small`, `Medium`, `Large`, `Remove`. The desktop menu appends widget readable names after its existing entries.
- **Reload names:** part `deskwidget`; program entry `aura-deskwidget` (desktop reload and theme reload).

## 6. Notes for the programmer

- Read `place` with the gopher-lua parser without executing the file; keep the declaration on `source`, `Information` and `Script`, and filter every list and host lookup by `Place`. A user file with a built-in name replaces it.
- Keep `status.lua` free of commands: it uses only `io.open`, `aura.every`, `aura.text_width`, `aura.escape` and the theme. Preserve the partial-battery sum, the AC candidate list, the capacity clamping with floor rounding and the fixed labels and space before `GB`. `desk.Read/Add/Set/Remove` own the file; do not read or write it anywhere else.
- The main loop in [`run.go`](../../internal/deskwidget/run.go) must not read the placement, theme or widget files. `ui.NewPaint` belongs in the reload job of [`store.go`](../../internal/deskwidget/store.go), and the only lazy font read is `ensureFonts` in [`lua.go`](../../internal/widget/lua.go) once per changed font path. Keep `postStore`, the FIFO order and the shutdown drain: `stopStore` closes the stop signal and waits for `done`; the worker drains every queued job including reload, and a failed write logs and calls `readAgain` even while stopping.
- [`ui.ContentShape`](../../internal/ui/shape.go) sets one rectangle for the whole content picture, not an alpha mask. Keep the shadow padding out of the input region and keep [`win.put`](../../internal/deskwidget/window.go) using the content image for the shape.
- [`ui.Uncovered`](../../internal/ui/cover.go) counts only viewable depth-24 clients without smaller `_NET_WM_WINDOW_OPACITY`, expanded by frame extents. [`ui.ScreenOn`](../../internal/ui/screen.go) is the one DPMS check shared with the live sky. Visibility changes alone call `Host.SetVisible`; hidden copies draw nothing and pause their Lua timers.
- The per-item draw check compares SVG, image size and the font path stored on the item. [`view.applyTheme`](../../internal/deskwidget/store.go) updates the view font path; do not drop that field from the comparison, or a font change with identical SVG would keep old glyphs.
- Keep [`ui.OpenFontSet`](../../internal/ui/fonts.go) and the embedded thin font with its licence; the SVG face selector maps weight 600+ to bold and 300 or below to thin. `ui.Shadow` uses the shared [`pix.BlurAlpha`](../../internal/pix/blur.go); keep the shadow outside the SVG.
- Desktop windows stay lower than managed windows and above other DESKTOP windows through [`restack`](../../internal/deskwidget/window.go). Ignore stacking events caused by our own windows to avoid a loop.
- The user-visible promise is in [desktop-widgets.md](../desktop-widgets.md); related bar rules are in [widgets.md](../widgets.md). Desktop widget scenarios are in [test/scenario](../../test/scenario) as `desktop_widgets_*_test.go`.

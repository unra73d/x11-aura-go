# Menu button in the window title

**In short:** Every window with a frame gets a menu button in its title, first in the group on the right, left of its other buttons. A click opens the window menu for that window, as a right click on the title does, with a mark on every item that is on. In a dialog that belongs to a window or a fixed-size window the menu has no Maximized and no Full screen, and keeps Always on top.

## 1. Why we change this

The user reaches a window's actions with a right click on the title or the :menu key. A visible button in the title makes the same actions reachable by mouse without knowing the shortcut. The window menu also offered Maximized and Full screen to dialogs that belong to a window and to fixed-size windows, which do not change their size.

## 2. What will be different

**For the user**

- Every window with a frame has a menu button in the title, first in the group on the right, left of its other buttons. Fixed-size windows and dialogs have it too; a standalone dialog keeps its other buttons and its full menu.
- A click on the menu button opens the window menu, the same menu that a right click on the title and the :menu key open.
- The window menu acts on the window whose menu button or title was clicked, also when a dialog of that window has the focus. A menu opened from the panel or the :menu key acts on the active window.
- The window menu has Minimize, Maximized, Full screen, Always on top, Close and Force quit. An item that is on has a mark, Always on top included.
- In a dialog that belongs to a window or a fixed-size window the window menu has no Maximized and no Full screen. Always on top is still there.

**Not in this change**

- A right click on the title and the :menu key stay and open the same menu.
- The frames of Openbox do not change.
- Hotkeys and other programs change a dialog that belongs to a window or a fixed-size window as before. Only the menu items are gone.
- A standalone dialog without a parent stays as before: it keeps minimize and maximize, and its window menu keeps every entry.

## 3. How it works

| Part | What it does | What it does not know |
|---|---|---|
| Window manager ([client.go](../../internal/wm/client.go), [input.go](../../internal/wm/input.go), [ewmh.go](../../internal/wm/ewmh.go), [sign.go](../../internal/wm/sign.go)) | Draws and handles the title buttons, opens the window menu, and publishes which actions each window allows | What the menu shows or how it is drawn |
| Window menu ([entries.go](../../internal/menu/entries.go), [main.go](../../internal/menu/main.go)) | Lists the actions of the window it acts on, marks their state, and asks that window which actions it allows | Which kinds of window the window manager has |

The window manager already owns what a window offers: the title buttons (`buttons` in [client.go](../../internal/wm/client.go)) and the EWMH list `_NET_WM_ALLOWED_ACTIONS`. One condition in the window manager decides whether a window changes its size by these actions: it is fixed-size, or it is a dialog that belongs to a window. A dialog without a parent does not count. `limited` in [client.go](../../internal/wm/client.go) holds it: `c.sizes.fixed() || c.kind == "DIALOG" && c.parent != 0`. The same condition does two things:

- The title buttons are the menu button, minimize, maximize and close. For such a window they are the menu button and close.
- `_NET_WM_ALLOWED_ACTIONS` leaves out `_NET_WM_ACTION_MAXIMIZE_HORZ`, `_NET_WM_ACTION_MAXIMIZE_VERT` and `_NET_WM_ACTION_FULLSCREEN`. `_NET_WM_ACTION_ABOVE` stays, also for dialogs that belong to a window and fixed-size windows.

The window manager writes the property when it takes a window over. When `WM_NORMAL_HINTS`, `_NET_WM_WINDOW_TYPE` or `WM_TRANSIENT_FOR` changes, it checks the condition again. If the condition changed, it rewrites `_NET_WM_ALLOWED_ACTIONS` and redraws the title. A change of the fixed size also redraws the title and updates the resize grip. `WM_TRANSIENT_FOR` changes only the parent and does not read the type again, so a NORMAL window that gets a parent later stays NORMAL; the condition can change for a window already of type DIALOG or through changed hints or type. `_MOTIF_WM_HINTS` changes the frame, not this condition.

The window menu reads `_NET_WM_ALLOWED_ACTIONS` of the window it acts on: the window named when it opens, or the active window when none is named. It leaves out Maximized unless both maximize actions are there, leaves out Full screen unless `_NET_WM_ACTION_FULLSCREEN` is there, and leaves out Always on top unless `_NET_WM_ACTION_ABOVE` is there. When the property is absent or empty, the menu shows every entry, as before. Its marks still come from `_NET_WM_STATE` of that window. The menu is one-shot: it reads the state when it opens.

The menu button is part of the button list that the frame uses for drawing, hover and hit testing. A press raises and focuses the window like the other buttons. A release on the button opens the window menu for that window, as a right click on the title does; the :menu key opens it for the active window. Its sign is three horizontal lines, like the shared menu icon `ui.IconMenu` in [icon.go](../../internal/ui/icon.go), drawn with the other title signs by `drawSign` in [sign.go](../../internal/wm/sign.go).

The window manager names the clicked window when it opens the menu: `aura-menu window <id>`. The menu acts on that window and not on `_NET_ACTIVE_WINDOW`, because a modal question may have taken the focus. Without an id, as from the panel, :menu or an Openbox binding, the menu reads `_NET_ACTIVE_WINDOW`. The focus redirect to a modal question stays as it is; only the menu target is named.

## 4. What we decided, and what could go wrong

| We decided | Because | We rejected |
|---|---|---|
| The menu button is first in the button group, left of its other buttons, in every framed window | The user chose this place and wants it in fixed-size windows and dialogs too | Putting it at the far right, or only in normal windows |
| The menu button opens the same window menu as right click and :menu | One menu and one set of actions for the window | A second menu, or a popup drawn by the window manager |
| The window menu acts on the window whose menu button or title was clicked; without one it acts on the active window | A modal question takes the focus on the click, so reading only the active window would act on the question instead | Reading only `_NET_ACTIVE_WINDOW`, or moving the focus back from the modal question before opening the menu |
| Dialogs that belong to a window and fixed-size windows lose Maximized and Full screen, and keep Always on top | The user chose this; they do not change size, and the user decided not to remove Always on top for being modal | Removing Always on top too, or adding an automatic top layer for modal windows |
| The window manager publishes which actions a window allows in `_NET_WM_ALLOWED_ACTIONS`, and the menu follows it | One owner of the size rule, shared by the title buttons and the menu, over a standard EWMH property | Reading the type and size hints again in aura-menu, which copies the window manager's rule; passing a private flag to aura-menu, which breaks the Openbox binding and other window managers |
| A missing or empty allowed-actions property means every entry is shown | An old or foreign window manager keeps the menu it had, and `Prop32` gives no entries for both cases | Showing nothing, or guessing from hints |

**Risks**

- A program changes its hints or type after its window opened, or gives a window of type DIALOG its parent. If the window manager does not check the condition again, the title buttons and the menu disagree. The property change handlers rewrite it when the condition changes.
- Another window manager sets no `_NET_WM_ALLOWED_ACTIONS`, or an empty one. The menu shows every entry, like today, and nothing breaks.
- The title has one more button, so the title text has less room; the existing clipping handles the text. A narrow normal window may be too narrow for all four buttons, and clipping does not help there: the buttons cover the icon or run past the left edge.

## 5. Reference

`_NET_WM_ALLOWED_ACTIONS` is the EWMH list of `_NET_WM_ACTION_*` atoms that a window allows. The window manager writes it per window. The window menu reads it from the window it acts on and hides an entry when its action is missing. An absent or empty property shows every entry. A window that no window manager manages has no such property. Aura lists all actions in `_NET_SUPPORTED`; a window's allowed-actions property is that list without the actions it withholds.

## 6. Where to read on

- How to use windows: [README](../../README.md#aura-wm).
- What is promised: [windows](../windows.md).
- The window manager: [client.go](../../internal/wm/client.go) (`limited`, `buttons`, `buttonAt`, `draw`), [input.go](../../internal/wm/input.go) (`press`, `release`, `menu`), [ewmh.go](../../internal/wm/ewmh.go) (`writeActions`, `property`), [sign.go](../../internal/wm/sign.go) (`drawSign`), [wm.go](../../internal/wm/wm.go) (`focus`, `w.actions`).
- The window menu: [entries.go](../../internal/menu/entries.go) (`activeWindow`, `windowEntries`), [main.go](../../internal/menu/main.go) (the `window [id]` argument).
- The shared icon and X helpers: [icon.go](../../internal/ui/icon.go) (`ui.IconMenu`), [x.go](../../internal/ui/x.go) (`Prop32`, `HasAtom`).
- The other callers of the window menu: [panel.go](../../internal/dock/panel.go), [openbox.go](../../internal/session/openbox.go).
- The scenario: [windows_test.go](../../test/scenario/windows_test.go).

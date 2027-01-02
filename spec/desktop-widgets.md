# Desktop widgets

Widgets that lie on the wallpaper, under the windows.

## place: The user adds widgets from the desktop menu
Why: The user chooses what lies on the desktop right there, with no settings window.
- Out of the box, the desktop has no widgets.
- When the user right-clicks an empty place on the desktop, the menu offers Add widget and does not list individual widgets.
- When the user picks Add widget, a list of desktop widgets opens and does not include bar widgets.
- When the user picks a widget from that list, it appears where the user first right-clicked the desktop.
- Nothing about desktop widgets appears in the settings window.

## edit: The user edits desktop widgets in an edit mode
Why: Normal use does not move widgets, and editing uses controls drawn by Aura.
- In the normal mode, a drag does not move a widget and a right click offers Edit.
- After picking Edit, a left drag anywhere in a widget's rectangle moves it; a right click offers Small, Medium and Large, no Remove; a picked size changes it.
- In edit mode, Aura draws a trash icon at each widget's top-left and × at the top-right of each monitor with widgets, even on a widget with no controls.
- When the user clicks a widget's trash icon, that widget is removed.
- When the user clicks ×, the edit mode ends and the trash and × icons disappear.
- After a reload or a new login, the edit mode is off.
- On two monitors in edit mode, each widget has a trash icon, each monitor with widgets has its own ×, and a monitor change or × leaves edit mode. (manual)

## remember: A desktop widget stays where the user put it
Why: The place, size and monitor of a widget must survive a new login.
- After a new login, each widget is on the same monitor, at the same place, with the same size.
- When the user picks or moves a widget on another monitor, it appears and stays on that monitor. (manual)
- When the user removes a widget, it is gone after a new login.

## wall: Desktop widgets lie on the wallpaper, under the windows
Why: They are part of the desktop, not windows, and must look right over the moving sky.
- Desktop widgets lie over the moving northern lights and under every window.
- When no compositor runs, the desktop shows no widgets.
- The wallpaper stays visible behind and around everything a widget draws; no square appears.

## look: Desktop widgets have a light look that reads on any wallpaper
Why: They stand over bright and dark pictures and must stay readable without covering them.
- The clock shows the time in large, truly thin digits.
- Under the time, the date is small, in lowercase, in the accent colour of the theme.
- The status widget has a solid bar, not in pieces, for the battery and one for the memory.
- No widget has a card or a dark spot behind its text.
- Every drawn part has a soft shadow, so the widgets stay readable on a light wallpaper.
- All text in the widgets is in English.

## status: The status widget shows the battery and the memory
Why: The user sees at a glance how long the battery lasts and how full the memory is.
- The status widget shows the battery percent, how long it will last, and memory use out of total.
- When a charger is connected, the battery shows "charging" and no time.
- When the computer has no battery, the status widget shows only the memory.
- When the battery charge or the memory use changes, the widget shows the new values.

## updates: Desktop widgets draw only when something changed and can be seen
Why: They must not cost processor time and must not draw where nobody can see them.
- When the time or a value does not change, the widget does not draw again.
- When the time or a value changes, a visible widget shows the new one.
- When at least a piece of a widget is visible, it updates.
- When opaque windows cover a widget completely, the widget does not draw.
- When only translucent windows cover a widget, it still updates.
- When the screen is locked or off, the widget does not draw.

# Widgets

These rules are for every widget. A bar is the dock or the panel.
A desktop widget lies on the wallpaper and follows `spec/desktop-widgets.md`.
A rule that speaks of a bar, a part of a picture, a tooltip, a menu, a popup, a question or an error sign is for widgets in a bar.

## files: A widget is a file
Why: Anyone can add a widget without building Aura or waiting for its author.
- When a file is in the folder for widgets, the user can put its widget where it lives; without a mark it lives in a bar, and the settings window offers it.
- When the file has the name of a widget of Aura, it replaces that widget.
- When the file changes, the bars and the desktop show the new widget after a reload, without a new login.
- When the user points at, clicks or scrolls over a part of the picture, the widget learns which part it was.
- When a widget has a tooltip, a menu, a popup or a question for the user, the bar shows it.
- When the file of a widget is gone, the lists keep its place until it comes back.
- When the theme changes, the widget gets the new colours.

## lists: A bar shows the widgets of its list, and only those
Why: Only the user decides what is where. A widget that disappears by itself looks like a fault.
- When a widget is in a list several times, the bar shows a copy for each.
- When a widget is in the lists of both bars, both show it.
- When a widget shows something new, all its copies show it, also in the other bar.
- When the user adds or removes a copy in the settings window, the other copies stay.
- When a widget needs more room than the bar has, it gets what is free, and nothing overlaps.
- A bar list offers only widgets for bars, and the desktop offers only widgets for the desktop.

## places: A widget stays where the user drops it
Why: Dragging a widget is easier than finding its line in a file.
- When the user drops a widget on the left, in the middle or on the right of the panel, it stays there, also after a new login.
- When the user drops it between others, they make room for it.
- When one of these places is empty, the user can drop a widget there too.
- When the widgets of the dock are small icons, the user can drag them to another place there too.
- When the user drops it anywhere outside of its bar, this copy goes away. Other copies stay.
- When the config is from an older version of Aura, every widget of the panel is still there, on the right.

## harmless: A bad widget harms nobody
Why: The user always needs the bars. A mistake in a widget must not take them away.
- When a widget has an error, an error sign stands in its place, and the tooltip says what is wrong.
- When a widget hangs, Aura stops it and shows the same sign.
- When a widget is slow or waits, the bars and the other widgets still react.
- When a widget redraws all the time, the computer still does not get busy.

# Keyboard

The keyboard layouts of Aura: their names, their variants, their order and the keys that change them.

## layout: The layout is changed where it is shown
Why: The user sees that the layout is wrong, and can change it right there.
- When the user scrolls down over the widget, the next layout comes. Up brings the previous one. After the last comes the first.
- When a quick swipe makes many steps, the layout changes only once.
- When the user clicks the widget, the next layout comes.

## languages: A layout is named by its language, and its variant is chosen there
Why: A variant such as Czech (QWERTY) belongs to its language, and a raw name such as cz(qwerty) tells the user nothing.
- When the user opens the settings of a language, Aura offers the layout variants that the system lists for that language.
- When the user chooses a variant, Aura uses it for that layout at once and keeps it.
- When a language has no variants, its settings offer only its default layout.
- When Aura shows a layout in a notification, it shows the language name, such as Čeština.
- When the keyboard widget shows a layout, it shows the language, not the variant.
- When the settings list layouts, they show the language, such as Czech, not the variant or the raw entry.

## sections: The user keeps main layouts and secondary layouts in two lists
Why: The user wants one key for the languages used most, and another key to reach the rest.
- When the user adds a layout to the main list or to the secondary list, it goes into that list.
- When the user removes a layout from a list, it leaves that list only.
- When the user changes the order of a list, Aura uses the new order.
- When the main list has one layout, Aura keeps it and does not let the user remove it.
- When the two lists together have four layouts, Aura offers no fifth.

## switch: One hotkey switches the main layouts, and another switches all layouts
Why: The user wants to cycle the common languages alone, and reach the rest with another key.
- When the user presses the main hotkey, the next main layout comes; after the last main comes the first.
- When the current layout is secondary, the main hotkey goes to the first main layout.
- When the user presses the full-cycle hotkey, the next layout comes, main layouts first and then secondary; after the last comes the first.
- When the user changes the main hotkey or the full-cycle hotkey in the settings, Aura uses the new keys at once and keeps them.
- When the file names layouts but neither hotkey, Super+Space switches the main layouts and Ctrl+Space switches all layouts.
- When a hand-edited full-cycle hotkey has the same keys as the main hotkey, the main hotkey works and the full-cycle hotkey does not.
- When layout notifications are on and the main hotkey changes the layout, Aura shows the notification once; when the layout does not change, it shows nothing.

## file: The keyboard settings are text that works by hand
Why: The user edits and copies the settings, and files of older versions must keep working.
- When an old file has the layout list us,ua,cz(qwerty), Aura uses those as main layouts, with the QWERTY variant of Czech.
- When an old file switches layouts with grp:win_space_toggle, Aura keeps Super+Space for the main layouts and uses Ctrl+Space for all layouts.
- When the file has secondary layouts, Aura puts them after the main layouts in the full-cycle order.
- When the file has a bad layout entry or more than four layouts, Aura ignores what is wrong and uses the rest.
- When the user removes a layout in the settings, the file no longer has it, and comments and other lines stay.
- When the user saves keyboard settings from an old file, Aura writes the new full-cycle hotkey, drops the old switch option and keeps other options.
- When the file sets the main hotkey or the full-cycle hotkey to none, Aura turns that key off.

## agents: Agents still read and switch the layouts they see
Why: Scripts and agents use the layout names of the X server, also when a layout has a variant.
- When an agent asks for the status, it gets each layout as the X server names it, with its variant.
- When an agent switches to a layout, it can name one with a variant and Aura switches to it.
- When an agent changes the main or the secondary layouts in the settings, the change applies.

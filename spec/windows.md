# Windows

How the window manager places windows and lets the user arrange them.

## placing: A new window is where the user looks for it
Why: Nobody should have to search for a window that they have just opened.
- It is active and in the middle, or beside the other windows if there is room.
- A question stays with its window: over it, in front of it, and active instead of it.
- A program that draws its own frame gets none, and one that places itself is left there.
- Windows that were open before the window manager keep their place and get a frame.

## arranging: Windows are arranged with the mouse or the keys
Why: Both habits are common, and a try must never cost the old arrangement.
- The title or a modifier key moves a window, the edges change its size, and Escape takes it back.
- Halves of the screen, maximized, minimized and full screen work by mouse or by hotkey.
- After any of these the window can get its own place and size back.
- A maximized window leaves room for docks, a full screen one covers them.

## menu: Every framed window has its menu in the title
Why: The window's actions should be at hand from its title.
- Every window with a frame, also a fixed-size one or a dialog, has a menu button in the title.
- The menu button is the first button in the group on the right of the title, left of minimize.
- The menu button opens the window menu, as a right click on the title and the :menu key do.
- The window menu offers minimize, maximized, full screen, always on top, close and force quit.
- An item in the window menu that is on has a mark.
- In a dialog that belongs to a window or a fixed-size window the window menu has no maximized and no full screen, and keeps always on top.
- The window menu acts on the window whose menu button or title was clicked, even if its dialog has focus; from the panel or :menu it acts on the active one.

## focus: It is always clear which window takes the keys
Why: Text that goes to the wrong window is lost, or worse.
- A click makes a window active and brings it to the front.
- When a window closes or is minimized, the last one used before is active.
- A dock never takes the focus.
- Showing the desktop hides all windows, and brings them back in the same order.
- Closing a window asks its program, which may have unsaved files.

## recovery: A crash of the window manager loses nothing
Why: The programs of the user are still running, only their frames are gone.
- Windows are where they were, also the minimized ones.
- The same window is active.
- A window in half of the screen can still get its own size back.

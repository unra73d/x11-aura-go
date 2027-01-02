# Data

Where Aura keeps what it knows, and how a change reaches the programs.

    settings window, dock, agents   ->   file   ->   reload   ->   running programs
    volume or brightness change     ->   session   ->   system and file

## text: The settings are text files that belong to the user
Why: The user may edit them by hand, and must find their own lines and comments again.
- Follows: All programs read and change them through one shared package, which changes only the lines it was asked to.
- Breaks: A program reads or writes a settings file in its own way, writes it anew from memory, or keeps a setting
  elsewhere.

## meaning: Each setting or shared value has one owner of its meaning
Why: If two places know a default, a limit, a name or an old form, they will disagree.
- Follows: The usual value, the allowed values, the change from an older form and the way a value is read and named
  are in one place. Who shows, edits, applies or draws a value asks there.
- Breaks: A default, a limit, a name or the reading of an old form is written down a second time, or a program parses
  or repairs a shared value in its own way.

## source: The session owns the power source and the values kept for each source
Why: The source and the five values that follow it must change together, whichever program the user uses.
- Follows: The session watches the power source and applies the values kept for each source. Only the session
  decides a change of volume or brightness, keeps the value for the current source and saves it in the file; it
  asks the shared sound package to write volume and the shared power package to write brightness. Settings and
  agents change the profile and timers through the file and reload. The shared power package owns every Go read and
  write of the power source, brightness and profile hardware, including the entry point that its root helper calls.
- Breaks: Go code outside the session owns a volume or brightness change or keeps a value for a source; a program or
  widget writes volume or brightness hardware without asking the session; or Go code outside the shared power
  package reads or writes the power source, brightness or profile hardware, including through a helper of its own.
  The Lua widgets that read the battery, memory or sound to show them do so themselves, as the widget rule says.

## mute: The sound server owns a program's mute, and its title buttons follow the active streams
Why: The sound server remembers a mute across pauses and restarts, so a second copy in Aura would disagree and hide why a program is silent.
- Follows: The window manager maps the active streams of the sound server to windows through the processes and to programs
  through their window identity. Every framed window of a program shows a sound or microphone button only while that
  program has an active stream of that kind; a muted stream still counts as active. The button is crossed out only when
  all active streams of that program and kind are muted. A click changes the mute of the active streams of that program
  and kind through the shared sound package. Aura changes a mute only on a click, never on its own, not at startup, on
  a pause, on a stop or on a new stream, and writes nothing to a file.
- Breaks: Aura saves or remembers a mute of its own, changes a stream mute without a click, a button is shown without an
  active stream of that kind or missing while one is active, two framed windows of one program show different sound or
  microphone buttons, or a button shows a different mute state from its streams.

## reload: A change goes into the file, and then one signal tells who uses it
Why: With two ways to the same change, programs do it twice or show different things.
- Follows: Who changes a setting other than volume or brightness saves it and announces it once. Each program reads
  its settings again and applies them without a new start. A volume or brightness change goes to the session, which
  changes the system and saves the value; nobody reads it again.
- Breaks: The new value of a setting is sent past the file, one change reaches a program twice, or a program needs a
  new start for it.

## kinds: What the user chose, what the user made and what Aura noted are kept apart
Why: The user must know what to copy to a new computer, and what can be deleted.
- Follows: Settings, data, state and cache each have their usual folder of the system. Aura can build the cache again.
- Breaks: A program writes notes of its own into the settings, or something the user made is only in the cache.

## widget: A widget is self-sufficient, and Go knows no particular widget
Why: A new widget must be only a new file; when Go reads or computes what one widget shows, every such widget changes
Go and two sources of the same value can disagree.
- Follows: A widget fetches and computes everything it shows in its own file with the host's general tools: drawing,
  timers, files, commands and the theme. A built-in widget has no tool that a user's widget lacks. The host and the
  other Go code have no call that reads or computes the data of a widget, and no code asks which widget it is.
- Breaks: Go reads a system file or computes a value for a widget, a host call exists only for one widget's data, or
  Go code names a widget or treats a built-in differently.

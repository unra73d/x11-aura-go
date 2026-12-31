# Data

Where Aura keeps what it knows, and how a change reaches the programs.

    settings window, dock, agents   ->   file   ->   reload   ->   running programs

## text: The settings are text files that belong to the user
Why: The user may edit them by hand, and must find their own lines and comments again.
- Follows: All programs read and change them through one shared package, which changes only the lines it was asked to.
- Breaks: A program reads or writes a settings file in its own way, writes it anew from memory, or keeps a setting
  elsewhere.

## meaning: Each setting has one owner of its meaning
Why: If two places know the default or the limits, they will disagree.
- Follows: The usual value, the allowed values and the change from an older form are in one place. Who shows or edits
  the setting asks there.
- Breaks: A default or a limit is written down a second time, or a program repairs the old settings of another.

## reload: A change goes into the file, and then one signal tells who uses it
Why: With two ways to the same change, programs do it twice or show different things.
- Follows: Who changes a setting saves it and announces it once. Each program reads its settings again and applies
  them without a new start.
- Breaks: The new value is sent past the file, one change reaches a program twice, or a program needs a new start for
  it.

## mistake: A bad value costs only itself
Why: A typo must not lock the user out of the desktop.
- Follows: A program says what is wrong, leaves out the bad line, and goes on with the rest and the usual values.
- Breaks: A program does not start because of a setting, or drops good lines together with a bad one.

## kinds: What the user chose, what the user made and what Aura noted are kept apart
Why: The user must know what to copy to a new computer, and what can be deleted.
- Follows: Settings, data, state and cache each have their usual folder of the system. Aura can build the cache again.
- Breaks: A program writes notes of its own into the settings, or something the user made is only in the cache.

## safe: No failure may cost the user a file
Why: Lost work cannot be repaired by a later version.
- Follows: A file appears under its name only when it is complete. Work on the files of the user goes through one
  shared package, which replaces nothing without a yes.
- Breaks: A program writes over a file in place, or copies, moves or deletes files of the user in its own way.

## secret: A secret stays in the process that needs it
Why: Every other place is one more from which it can leak.
- Follows: It goes to its receiver directly, and is forgotten after use where the language allows it.
- Breaks: A password or a token is in a log, in the arguments of a process, or in the memory of a program that only
  passes by.

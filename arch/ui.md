# Windows

How everything that the user sees is drawn and reacts.

    window       what it shows and what happens then
    controls     how things look and react
    drawing      shapes, text, pictures and light
    pixels       the inner loops

Each layer uses the ones below it, and none knows the ones above.

## controls: Controls are shared, and a window only places them
Why: Copies drift apart, and then the same thing looks and reacts differently in each window.
- Follows: The window says where a control is, what it shows and what it does. The control owns its look, its state
  and how it reacts to the mouse and the keys.
- Breaks: A window draws its own version of a control, or two windows have the same code for one.

## interface: A window asks a control and never looks inside it
Why: When the control changes, the window is wrong and nobody notices.
- Follows: A window asks the control for its size, or where its parts are.
- Breaks: A window repeats the sums of a control, or changes something inside of it for a moment to get another
  result.

## place: What is drawn and what reacts come from the same place
Why: Otherwise the user clicks one thing and gets another.
- Follows: One calculation gives the area for the picture and for the pointer, also when it is scrolled, cut off or
  too small.
- Breaks: The area for a click is worked out a second time, or something out of sight still reacts.

## look: The theme and the shared drawing decide the look
Why: Aura has to look like one thing, and follow the theme everywhere.
- Follows: A window names the role of a colour, such as text or accent. A size or strength that several windows share
  has one name, in the shared package that owns it. The lights of Aura come from one package.
- Breaks: A window has a fixed colour for something the theme decides, or the same value stands in several windows.

## loop: One goroutine owns a window
Why: Two that change it at once give faults that nobody can repeat, and slow work there freezes the window.
- Follows: One loop takes all events, changes the state and draws. Slow work runs beside it, and sends its result to
  the loop.
- Breaks: Work in the background changes the state of the window, or the loop waits for a disk, a network or a
  program.

## pixels: Only the lowest layer has the loops for speed
Why: Fast code is hard to get right, and must give the same picture on every processor.
- Follows: Drawing goes through the shared loops. Each fast version has a plain one with the same result.
- Breaks: A window or a control has its own fast loop, or the code above asks what the processor can do.

## display: What two programs ask of the X server is in the shared package
Why: The rules of X are full of traps, and each should be solved once.
- Follows: Connections, windows, keys, the clipboard and dragging are shared. A program speaks to X itself only for
  what no other one does.
- Breaks: A program has its own version of such a conversation, or a control needs to know which program it is in.

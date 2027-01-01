# Code

Rules for every function. Who owns what is in the other files.

## Less code

- **reuse**: What the standard library or a shared package already does is not written again.
- **once** (not for Jev): The same value, sum or block of code is never written twice.
- **spare**: No parameter, option, branch or interface is there only for later.
- **derived**: What can be worked out from other state is not stored beside it.
- **table** (not for Jev): Cases that differ only in their data are a table, not a chain of branches.

## Easy to change

- **special** (not for Jev): No code asks for one particular name to treat it differently; a new case needs no change in old code.
- **job** (not for Jev): A function does one job.
- **flat**: Special cases return early; blocks are nested at most three deep.
- **inside**: Only the owner changes the fields of a thing; nobody changes them for a moment and puts them back.
- **global**: A package variable is for what does not change or for a cache that can be emptied and read again, not for state that a window, a part or a request owns.

## Failure

- **error** (not for Jev): No error is dropped without a word, and only a mistake of the programmer panics.
- **release**: What is opened, locked or started is released on every way out, also after an error.
- **reset**: What belongs to a finished or cancelled action is cleared on every way out.
- **outside**: Data from a file, a network or another program is checked before it is an index, a size or a path.
- **mistake** (not for Jev): One bad entry in the input costs only itself; the rest still works.

## Time

- **loop**: An event loop never waits for a disk, a network, a program or a sleep.
- **owner**: State that several goroutines use has one goroutine that changes it, or a lock.
- **end**: Each goroutine and timer has a way to end.
- **patience**: Each wait for a network or another program has a limit.
- **signal**: Code waits for an event, never sleeps and hopes.
- **lock**: No lock is held during slow work or a callback.

## Safety

- **whole**: A file appears under its name only when it is complete.
- **consent** (not for Jev): A file of the user is never replaced or deleted without a yes.
- **secret**: No password or token gets into a log, an error text or the arguments of a process.
- **shell** (not for Jev): A command gets its arguments as a list, never as text put together for a shell.

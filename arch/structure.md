# Structure

Which rules the processes and packages follow, and who may know whom. The [map](map.md) shows them.

Packages have three layers. Each may use the ones below it.

| Layer | What it is responsible for |
|---|---|
| Entry and desktop | Choose which program runs, and put the parts together |
| Programs | One thing the user can see or use, such as the dock, the files or the settings |
| Shared packages | What several programs need: drawing, settings, installed programs, sound, file work |

## keeper: The first process only keeps the others running
Why: All windows close when it ends, so nothing in it may fail.
- Follows: The desktop decides what should run, and tells the keeper. The keeper knows no feature of Aura.
- Breaks: The keeper gets a feature, reads the settings, or imports another package of Aura.

## process: What is always there is a part of the desktop, and the rest runs only while it is used
Why: Each process that waits costs memory, and each one that shares can take the others down.
- Follows: A part that is always there shares the process of the desktop. A process of its own has a reason: it is
  there only while it is used, it sees a password, it needs a foreign library, or it must live on when the desktop
  falls.
- Breaks: A new process waits in the background without such a reason, or a password or a foreign library enters
  the desktop.

## part: A part can fall and start again alone
Why: A mistake in one part must not take away the others.
- Follows: Everything that a part opens or runs for itself ends together with it. Its background work reports a failure
  to the part. Programs that it starts for the user go on.
- Breaks: Work of a part goes on after its end, a failure in its background work ends the process, or two parts share
  state that neither of them owns.

## direction: A program never imports another program
Why: Otherwise a change in one window breaks another, and nobody can tell who owns what.
- Follows: What two programs need moves into a shared package, which knows none of its users. Only the entry and the
  desktop know the programs, and they only start them.
- Breaks: A program imports another one for a function, or a shared package has a list or a special case with names of
  programs.

## border: Programs talk to each other only through what each of them offers
Why: Each may be missing, restarted or replaced, such as the window manager.
- Follows: One program starts another with a command, or asks it over D-Bus or the X server, by standards where they
  exist. It goes on when nobody answers.
- Breaks: A program relies on the private files or the inner state of another, or waits without end for its answer.

## system: The system does its own work, and one shared package asks it
Why: Two ways to ask the same service will give two answers.
- Follows: Sound, networks, disks and power belong to the services of the system. The Go code of Aura reaches each of
  them through one place. A small helper that runs as root holds no knowledge of its own and calls that same place
  for the one thing it may do.
- Breaks: Aura does again what a service does, or a second package or helper calls the same service or hardware for
  the same thing.

## open: What the user can add is not known by name
Why: A new widget or program must work without a change in Aura.
- Follows: The host treats what comes with Aura like what the user adds, and gives both the same interface. A mistake
  in one of them stays there. A widget file names its place, a bar or the desktop, and the host and every list treat
  both places by the same rule; without a mark the place is a bar.
- Breaks: The code around it asks which one it is, gives the ones of Aura a way that others do not have, or filters
  a list by a widget's name instead of its declared place.

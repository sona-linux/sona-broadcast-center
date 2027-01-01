# Sona Broadcast Center

Run a radio show with the keyboard and a screen reader: a running order of
songs, jingles on the function keys, the microphone on one key, and listening
ahead in the headphones. The show goes on when the window is closed.

This is a first version, and more is coming: [PLAN.md](PLAN.md) says what works
and what comes next. Nobody has run a whole real show with it yet, so try it
before you count on it.

## On Sona

Sona Manager, All Software, Made by the Sona team, Sona Broadcast Center. Or in
a terminal: `sona add sona-broadcast-center`. Control+H in the window lists every key.

## A show

- Control+N adds songs. Space starts the first one, and the others follow.
- Control+M opens and closes your microphone. The music is lower meanwhile.
- Control+K puts a talk break between two songs: the show waits there for you.
- Control+Shift+T is a whole talk break on one key: the music goes and your
  microphone opens; the same key closes it and starts the next song.
- F1 to F12 play your jingles. Control+Enter in the list of jingles (Alt+2) puts
  a sound on a key.
- Two short beeps, which only you hear, come 10 seconds before a song ends. The
  settings (Control+Comma) change that, from never to 2 minutes.
- Control+Shift+M puts on the air what Sona Media Center plays, in the place of
  a song, and takes it off again.

## Sona Media Center on the air

Open Sona Media Center, play something, and press Control+Shift+M in the
Broadcast Center. No virtual cable is needed. Listeners hear it at its full
level, whatever its volume is for you, and lower while your microphone is open.
Jingles work over it. The next song, the talk break and Stop take it off the air;
Sona Media Center itself goes on playing until you pause it there. Your screen
reader is never in it.

Broadcast only what you have the right to broadcast. Pandora, Spotify and Apple
Music are for private listening.

## On the air

Control+B goes on air. The first time it asks for the address and the password
of your station: an Icecast server, or AzuraCast. "You are on the air" is said
when the station has taken the show. After a cut it connects again by itself.
You can have several stations: Control+Shift+B opens the list of them. Space
says whether one is used, and Control+B sends the show to all that are used, at
the same time. When one of them is cut, the others go on.

The passwords are kept in a file that only you can read,
`~/.config/sona-broadcast/station-password.json`. To see one, change the station
and check "Show the password".

## Songs from the file manager

Select songs, folders or playlists in the file manager, press Control+C, go to
the running order with Alt+Tab, and press Control+V. Copying from the running
order into a folder works too. Your files are never moved or deleted.

## Building and testing

- `nix build` builds it, and runs the unit tests of both parts.
- `tests/sound-test.sh ENGINE` and `tests/window-test.sh ENGINE` test it with a
  sound system, a display and a file manager of their own (`tests/private.sh`):
  nothing of it is heard or seen on the computer. The tools they need:
  `nix build .#test-tools`.

GPL-3.0-or-later.

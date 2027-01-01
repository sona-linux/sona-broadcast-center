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

## Recording

Control+R records the show, and the same key ends the recording. The file has
what listeners hear: the music, the jingles and your voice, never your screen
reader or what you listen to ahead. You need not be on the air for it.

Recordings go into the folder Sona Broadcasts in your music folder, named after
the day and the time. The settings (Control+Comma) can choose another folder,
MP3 or FLAC, and that every show is recorded by itself while you are on the air.
A recording is never written over, and it can be played also when the computer
lost its power in the middle.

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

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

Each recording has a cue sheet beside it, a small file that ends in .cue. It says
which song began when, and other players can read it too. Add a recording to the
running order as you add a song: each title is said as its song begins, also
while you listen ahead with Control+L, and Control+I says which one is playing.
On the air, the station gets these titles too.

A recording and its cue sheet find each other again when you move one of them or
give it another name. They are looked for beside each other, where they were
recorded, and in your whole music folder. You can also add the cue sheet itself.

## The schedule

Control+Shift+S opens the schedule: songs, folders and playlists that play by
themselves, every day or on the days of the week you choose. Control+N adds an
entry, Enter changes its time and everything else, Space switches it on or off,
and Delete removes it.

Each time, an entry can play:

- everything in it;
- one of its playlists, folders or songs, the next one each time;
- some songs, as many as you say, going on where it stopped the last time.

The songs can be mixed. With some songs each time, every song then comes once
before any comes again. At most 500 songs come at one time; the rest follow the
next time.

An entry begins when the song that is playing ends, or at once, or at the end of
the running order. Nobody is talked over: while your microphone is open, what
waits for a song waits for you too, and Space starts it. The same is true when
Automatic is off. "At once" always means at once. Control+Z takes out again what
the schedule added. Talk breaks inside a playlist are left out.

The schedule goes on when the window is closed. After the computer was
restarted, open the program once. It plays the songs, and it does not go on air
by itself.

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

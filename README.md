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

- Control+N adds songs. Space starts the first one, and the others follow. When
  you add very many, you hear every 5 seconds how many are ready.
- Control+M opens and closes your microphone. The music is lower meanwhile.
- Control+K puts a talk break between two songs: the show waits there for you.
- Control+Shift+T is a whole talk break on one key: the music goes and your
  microphone opens; the same key closes it and starts the next song.
- F1 to F12 play your jingles. Control+Enter in the list of jingles (Alt+2) puts
  a sound on a key.
- Two short beeps, which only you hear, come 10 seconds before a song ends. The
  settings (Control+Comma) change that, from never to 2 minutes.

## Leaving a stream alone

Control+Shift+M mutes the show on this computer. Your stations, a recording and
the output for the finished show still get everything. The same key lets you
hear it again. It stays muted until then, also when the program was closed.

While a song plays and you are in another window, or have closed this one, a
quiet beep comes every 5 seconds. It is low at the beginning of a song and high
at its end. No beeps mean that no song is playing. In the program's own window
there are none. Only you hear them, also when the show is muted.

Control+Shift+P switches these beeps off and on. The settings change how often
they come, from every second to once a minute.

## On the air

Control+B goes on air. The first time it asks for the address and the password
of your station: an Icecast server, or AzuraCast. "You are on the air" is said
when the station has taken the show. After a cut it connects again by itself.
You can have several stations: Control+Shift+B opens the list of them. Each is a
check box. Up and Down go from one to the next, and Space checks those that
should get your show. The button "Broadcast to the selected stations" sends it to
all of them at the same time, and so does Control+B in the main window. When one
of them is cut, the others go on. While you are on the air, a box counts at once:
checking a station connects it, and before one loses the show you are asked.

Control+Shift+G, in the main window and in the list, also sends the show to all
that are checked. It only starts: it never takes you off the air. When you are on
the air at some of them already, it adds those that are missing.

Each station has two names. "Name in your list" is what you call it, and only you
see it. The other is what listeners see, such as on a status page. Without a name
in your list, the one for listeners is shown there. You can change your own name
for a station while you are on the air, and nothing is interrupted.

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

### A playlist that starts its own recording

Go to the song that the recording should start before, mostly the first one, and
press Control+Shift+R, or the button Start recording here. Type a name for the
recording and choose its folder. Then "Start recording" stands in the running
order, and you go on adding songs and talk breaks as usual. Enter on that place
changes the name and the folder, and Delete takes it out. It is saved with the
playlist, and it works in the playlists of the schedule too.

When the show gets there, the song before it plays to its end, the recording
starts, and then the next song. It also starts when you begin with a song
further down. The cue sheet has the same name and is in the same folder. Without
a name, the recording is called after the day and the time. When there is one
with that name already, the new one gets a number, such as "Friday show (2)".

A recording that runs already ends at that place, and the new one goes on
without a gap.

To end the recording by itself too, go to the last song that belongs into it and
press Control+Shift+F, or the button Stop recording here. Then "Stop recording"
stands after that song. When that song is over, the recording ends, and the show
goes on. Without that, a recording goes on when the playlist is over, until you
press Control+R.

### Cue sheets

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
restarted, open the program once, or let it start with the computer. It goes on
the air by itself only when you choose a station for that: see "Going on the air
by itself".

Every entry can also have a time of the year: only some months, or only from one
date to another, every year. Outside of that time it does not play.

### A rotation that fills every hour

Control+Shift+N in the schedule makes a rotation. Add folders and playlists to
it. One song comes from each of them in turn, until the hour is full.

- When you add a folder, playlist or song, you hear how many songs are in it.
  When that takes a while, you hear every 5 seconds how many were found so far.
  You need not wait for it: you can go on and save.
- It makes a playlist for each hour of the next day, and says so: "Generating
  playlists". During a long run you hear every 5 seconds how many songs were
  found in the folders, how many were read, and how many playlists are ready.
  When fewer than 12 hours are left, it makes more.
- A playlist is called, for example, "Saturday January 2nd, 2027 1:00 PM". They
  are in the folder Sona Broadcast Playlists in your music folder, in a folder
  with the name of the rotation.
- At the top of the hour its playlist comes into the running order, in the place
  of what is left of the hour before. Songs that you added yourself stay.
- "A new playlist every" says how often one is made and loaded: every hour, or
  every 2, 3, 4, 6, 8, 12 or 24 hours, always at the top of the hour. One for 6
  hours begins at midnight, 6 AM, noon and 6 PM.
- When playlists are made or loaded, the message at the end says "No errors", or
  how many songs could not be loaded, with some of their names. The others play.
- When nothing of a playlist can be loaded, it is tried again for 2 minutes, as a
  drive can come late. Then the whole schedule is switched off, and you hear why.
  What is in the running order plays on. Put it right, and press Control+Shift+D.
- With every day and all day, it runs around the clock. You can also choose
  some days, some hours, or a time of the year. Then it plays only then.
- When two rotations have the same hour, the more special one plays. A rotation
  for December comes before one for the whole year.
- The folders are looked into all the time. When new songs or folders come into
  one, or songs are gone, every rotation with that folder gets new playlists for
  the hours to come, within about 2 minutes. The hour that is playing stays as
  it is. A slow network folder can take longer.
- You can change a playlist before its hour comes. Then it plays as you changed
  it, and is not made anew.
- Playlists are deleted when they are older than 7 days. The settings change the
  number of days; 0 is never. Only playlists that the program made, and that
  nobody changed, are deleted. Your own playlists are never touched.

Control+Shift+D switches the whole schedule off, for a show with your own
playlists, and on again. What the rotation still had in the running order goes
out with it. While it is off, no playlists are made. When you switch it on, the
missing ones are made, and it goes into the hour that is running. What you do not
want in the running order goes with Delete, and Control+Delete empties it. While
the schedule is off, nothing comes back by itself.

### Starting with the computer

Check "Start with the computer" in the schedule (Control+Shift+S). Then this
program opens when you are logged in. If the schedule is switched on, it goes
into the hour that is running. If it is switched off, nothing plays by itself.
It goes on the air only when you chose a station for that.

### Going on the air by itself

In the schedule (Control+Shift+S), Alt+G goes to "Go on the air by itself at".
Choose one of your stations, or every station that is checked in your list. At first it is no
station. The schedule connects there:

- when the program starts with the computer, and the schedule is switched on;
- each time you switch the schedule on, such as with Control+Shift+D after a live
  show.

You hear which station is being connected, and then that you are on the air.
When the station or the internet does not answer yet, it is tried again until it
does. Where you are on the air already, you stay.

The station for this needs not be checked in your list. So Control+B can send your
live shows to one station, and the schedule goes to another.

"Record every show by itself" counts only for the shows that you start with
Control+B. The schedule can go on for months, and would fill the disk.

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

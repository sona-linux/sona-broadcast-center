# Sona Broadcast Center: the plan

For people and AI helpers who carry on from here.

## What it is

A window to run a radio show with the keyboard and a screen reader. It takes
the place of Station (sona-linux/station), the old text program. It is meant
to feel familiar to people who come from StationPlaylist on Windows.

It is done when such a person can run a whole live show with it, with their
playlists, songs and cue points from StationPlaylist; when listeners hear the
music, the jingles, the voice and the callers, and never the screen reader;
and when it works on Sona.

## How it is made

- `engine/`: the sound part, in Go, with only its standard library. It is
  Station's mixer, and it owns the show. It runs in the background, one for
  each person, and takes orders from a socket (`engine/link.go`). ffmpeg reads
  the songs, `pacat` plays and records.
- `sona_broadcast/`: the window, in Python and GTK 3 like Sona's other
  programs. It only shows what the engine says and passes on what the person
  wants. When it closes or crashes, the show goes on.

Three mixes are made of the same sound, so nothing has to be kept out later:

- the program: music, jingles, microphone. This is what goes on the air.
- the monitor: what the person hears of it, without their own voice.
- the cue: what only the person hears (listening ahead, warning tones).

The screen reader is in none of them: the engine never takes sound from the
computer's output.

## The steps, each one pull request

1. The show: the running order, play and next, jingles on the function keys,
   the microphone on one key, listening ahead, the time that is left.
   Done when a hidden computer plays a show, the recording has the music, a
   jingle and the voice in the right places and not the screen reader, and the
   sound goes on when the window is closed by force.
2. What comes from StationPlaylist: its playlists, the cue points inside the
   song files, cue sheets, songs whose folders have moved. A search in the
   music folders (Station has one) belongs here too.
   Done when files made after the maker's guide are read right, and then real
   ones.
3. On the air. Icecast works, with MP3, AAC, Opus, song titles, connecting
   again by itself, and several stations at once. Still to come: a try with
   AzuraCast, and Shoutcast.
   Done when two test servers get the show, and get it again after a cut.
4. Recording, with a cue sheet made by itself, and the play log. Recording
   and the cue sheet work. Still to come: the play log.
   Done when every song in the cue sheet starts where the recording has it.
5. Callers from TeamTalk (Station has this).
   Done when a caller is on the air, and is not in what goes back to them.
6. Cue points by ear, and voice tracks.
   Done when a voice track lies where it was put and no intro is talked over.
7. The station runs by itself: groups of songs, a plan for each hour, rules,
   advertisements with dates, playlists for days ahead. The biggest step.
   Done when it makes a week of playlists that keep every rule, and plays on
   after a restart in the middle. Begun: a schedule by the day of the week and the
   time, with rotations (`engine/schedule.go`), dates, and a playlist for each hour of
   the next day (`engine/hours.go`). Still to come: a plan for what an hour is made
   of, rules, advertisements, playlists for a week ahead, and starting by itself
   with the computer.
8. Station retires: its settings are taken over, nothing of anyone's is
   deleted.

Not in this plan: requests from a website, running a show from far away, the
number of listeners, Windows sound plugins.

## Where it stands

Step 1: the sound part and the window are built, and tested with a display, a
sound system and the file manager Caja of their own (`tests/`), and with Linda
in a hidden Sona computer (`tests/linda-steps.py`; what Linda says was read from
its log). Songs, folders and playlists are copied and pasted between the file
manager and the running order, both ways, as people do on Windows. Nobody has run a show with it on a real computer yet.

Step 3 was begun before step 2 (December 30, 2026), because without it nobody
hears a show: `engine/stream.go`, a stream for each station, after the method of
Virtual Cables. It is tested with a real Icecast server (`tests/sound_test.py`,
part "station", and the same part of the window test), not yet with AzuraCast or
a station on the internet. In the window, "on the air" only means that the
station has the show; what plays is called "playing".

Recording (`engine/record.go`) takes the same copy of the program as a station
does. ffmpeg writes the file, and finishes it also when the engine is killed.
The cue sheet (`engine/cue.go`) is written anew with each song. It and the sound
file carry the same number, by which they find each other.

A place where a recording starts (`engine/place.go`) is a line of the running
order whose path is a remark for other programs, with the name and the folder in
it. So is a place where the recording stops, without them. So playlists, copying and the schedule carry it as they carry a song.

Not everybody who runs a show is at home with computers. So the window shows
only the most important buttons (SIMPLE in `sona_broadcast/keys.py`); the menus
have everything, and Control+Shift+K shows a button for everything. Keep it so:
a new action goes in there only when every show needs it.

Many shows are talked live between the songs, in an order made before. A talk
break is a line of the running order without a file: the show stops there, and
Space starts the next song. Control+Shift+T is a whole talk break on one key
(Chase's idea), planned or not. In a playlist it is a remark that other programs
skip. Two beeps, only for the person, come before the end of every song
(`warn` in `engine/show.go`; the time is a setting).

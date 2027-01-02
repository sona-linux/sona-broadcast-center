"""Everything the window can do: its words, its keys, and where it stands in
the menus and among the buttons. Menus, buttons, keys and the help are all made
from this one list, so no key can be without its button.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

from collections import namedtuple

import gi

gi.require_version("Gdk", "3.0")
from gi.repository import Gdk  # noqa: E402

# name    the method of the window that does it: act_NAME ("do_" belongs to GTK)
# words   on its button and in the menu; the underscore marks its letter in the menu
# keys    the first is shown; all of them work
# part    "" works wherever the keyboard is; "order" and "jingles" only there
#         (never a letter alone: in a list, a screen reader takes letters to go
#         to the line that begins with them, as on Windows)
# row     the row of buttons it stands in
# about   one line for the help, and read after the name of the button
Action = namedtuple("Action", "name words keys part row about")

ACTIONS = [
    # The show
    Action("broadcast", "_Go on air", ["Control+B"], "", "show",
           "Connects to your stations, so that listeners hear the show. The same key takes you off the air."),
    Action("broadcast_checked", "_Broadcast to the selected stations", ["Control+Shift+G"], "", "show",
           "Goes on the air at every station that is checked in your list, also at those that are missing while you are "
           "on the air already. This key never takes you off the air."),
    Action("next", "Ne_xt song", ["Space"], "", "show", "Starts the next song now. What is playing fades out."),
    Action("stop", "_Stop", ["Control+BackSpace"], "", "show", "Stops everything that plays, fading out. You stay connected to your station."),
    Action("stop_now", "S_top at once", ["Control+Shift+BackSpace"], "", "show", "The same without fading."),
    Action("automatic", "_Automatic", ["Control+Shift+A"], "", "show",
           "On: each song starts by itself when the one before ends. Off: you start each with Space."),
    Action("microphone", "_Microphone", ["Control+M"], "", "show",
           "Opens and closes your microphone. The music is lower while it is open. A rising tone: it is open."),
    Action("talk", "Tal_k", ["Control+Shift+T"], "", "show",
           "Your talk break, all on one key. First the music fades out and your microphone opens. Press it again when "
           "you are done: the microphone closes and the next song starts."),
    Action("record", "_Record", ["Control+R"], "", "show",
           "Records what listeners hear into a file, and ends the recording. You need not be on the air for it."),
    Action("mute", "M_ute the show here", ["Control+Shift+M"], "", "show",
           "You do not hear the show on this computer any more, for when you leave it alone. Your stations and a "
           "recording go on as before. The same key lets you hear it again."),
    Action("time_left", "Time _left", ["Control+T"], "", "show", "How much of this song is left."),
    Action("status", "_What is going on", ["Control+I"], "", "show",
           "Whether you are on the air, what is playing, what comes next, and whether the microphone is open."),
    Action("show_end", "When the show _ends", ["Control+E"], "", "show", "How many songs are left, and when the last one is over."),
    # One song
    Action("play", "_Play", ["Enter"], "order", "song",
           "Plays the selected song. While another one is playing, it becomes the next one."),
    Action("play_now", "Play it _now", ["Control+Enter"], "order", "song",
           "Plays the selected song at once, instead of what is playing."),
    Action("listen", "_Listen ahead", ["Control+L"], "", "song",
           "Plays the selected song or jingle only for you, never for listeners. The same key stops it."),
    Action("listen_end", "Listen to the en_d", ["Control+Shift+L"], "", "song", "The last 15 seconds of it."),
    Action("back", "_Back", ["Left"], "", "song", "5 seconds back in what you listen to ahead."),
    Action("forward", "_Forward", ["Right"], "", "song", "5 seconds forward in it."),
    Action("up", "Move _up", ["Alt+Up"], "order", "song", "Moves the selected song up."),
    Action("down", "Move do_wn", ["Alt+Down"], "order", "song", "Moves it down."),
    Action("copy", "_Copy", ["Control+C"], "", "song",
           "Copies the selected songs, or the selected jingle. Paste them here, or in a folder in the file manager."),
    Action("pick_up", "Cu_t", ["Control+X"], "order", "song",
           "Marks the selected songs to be moved: go where they belong and press Control+V. They stay until then."),
    Action("remove", "_Remove", ["Delete"], "order", "song", "Takes the selected songs out of the running order. The files stay where they are."),
    Action("select_all", "Select _all", ["Control+A"], "order", "song",
           "Selects every song. Shift with Up and Down selects several."),
    Action("to_key", "Put on a _jingle key", ["Control+J"], "order", "song", "Puts this sound on a function key."),
    # The running order
    Action("add", "_Add songs", ["Control+N"], "", "order", "Adds songs after the selected one."),
    Action("add_folder", "Add a _folder", ["Control+Shift+N"], "", "order", "Adds all songs of a folder."),
    Action("talk_break", "Add a tal_k break", ["Control+K"], "", "order",
           "Puts a place to talk after the selected song. The show stops there, and Space starts the next song."),
    Action("record_here", "Start _recording here", ["Control+Shift+R"], "", "order",
           "Puts a place before the selected song where a recording starts by itself. You choose its name and its folder. "
           "Enter on that place changes them."),
    Action("record_stop_here", "Stop re_cording here", ["Control+Shift+F"], "", "order",
           "Puts a place after the selected song where the recording stops by itself."),
    Action("paste", "_Paste", ["Control+V"], "", "order",
           "Adds the songs, folders or playlists you copied in the file manager after the selected song, or puts the "
           "songs there that you copied or cut here. In the jingles: puts a copied sound on the selected key."),
    Action("open", "_Open", ["Control+O"], "", "order", "Opens a running order or a playlist from a file."),
    Action("save", "_Save", ["Control+S"], "", "order",
           "Saves this running order as a file. The show itself is always kept, also without this."),
    Action("clear", "_Empty it", ["Control+Delete"], "", "order", "Takes out everything but the song that is playing."),
    Action("undo", "_Undo", ["Control+Z"], "", "order", "Takes back the last change of the running order."),
    Action("find", "Fi_nd", ["Control+F"], "", "order", "Goes to a song with the words you type."),
    Action("on_air", "_Go to the song that is playing", ["Control+G"], "", "order", "Or to the next one, when nothing is playing."),
    # The jingles
    Action("jingle", "_Play or stop", ["Enter"], "jingles", "jingle",
           "The same as pressing its function key, which works everywhere in this window."),
    Action("choose_jingle", "_Choose a sound", ["Control+Enter"], "jingles", "jingle",
           "Puts a sound file on the selected function key."),
    Action("clear_jingle", "_Take it off", ["Delete"], "jingles", "jingle", "Makes the selected function key empty."),
    # The rest
    Action("station", "_Your stations", ["Control+Shift+B"], "", "rest",
           "The list of stations your show can go to: add, change and remove them, and check those that get it."),
    Action("schedule", "Sche_dule", ["Control+Shift+S"], "", "rest",
           "Songs, folders and playlists that play by themselves, every day or on some days, at the time you choose."),
    Action("schedule_use", "Switch the schedule _off", ["Control+Shift+D"], "", "rest",
           "For a show with your own playlists. The same key switches it on again, and then playlists are made again."),
    Action("progress", "Switch the _progress beeps off", ["Control+Shift+P"], "", "rest",
           "Quiet beeps that only you hear, while a song plays and you are in another window. They rise with the song."),
    Action("settings", "S_ettings", ["Control+Comma"], "", "rest",
           "The headphones, the microphone, how songs follow each other, and what is said."),
    Action("all_buttons", "Show all _buttons", ["Control+Shift+K"], "", "rest",
           "Shows a button for everything, or only the most important ones. The menus always have everything."),
    Action("help", "_Help", ["Control+H"], "", "rest", "All keys."),
    Action("close", "_Close", ["Control+Q"], "", "rest",
           "Closes the window. If a show is running, it asks whether it goes on."),
]

BY_NAME = {a.name: a for a in ACTIONS}

# The menus: the row that each has its entries from.
MENUS = [("_Show", "show"), ("S_ong", "song"), ("_Running order", "order"), ("_Jingles", "jingle"), ("_Help", "rest")]

# The buttons that are there until somebody asks for all of them.
SIMPLE = {"broadcast", "record", "talk", "talk_break", "record_here", "record_stop_here", "next", "stop", "microphone", "play", "remove", "add", "paste", "jingle", "choose_jingle",
          "settings", "station", "schedule", "all_buttons", "help", "close"}

# Keys that do not repeat while they are held down.
ONCE = {"broadcast", "record", "talk", "station", "all_buttons", "next", "stop", "stop_now", "automatic", "microphone", "play", "play_now", "jingle", "listen", "listen_end",
        "clear", "copy", "pick_up", "paste", "talk_break", "record_here", "record_stop_here", "undo", "choose_jingle", "to_key", "close", "help", "settings", "schedule", "schedule_use", "mute", "progress"}

NAMES = {"space": "Space", "MenuKB": "Menu", "Return": "Enter", "KP_Enter": "Enter", "ISO_Enter": "Enter", "comma": "Comma",
         "KP_Delete": "Delete", "KP_Up": "Up", "KP_Down": "Down", "KP_Left": "Left",
         "KP_Right": "Right"}


def plain(words):
    return words.replace("_", "")


def key_of(event):
    """The key that was pressed as it is written in the list above."""
    ctrl, shift, alt = (bool(event.state & m) for m in (
        Gdk.ModifierType.CONTROL_MASK, Gdk.ModifierType.SHIFT_MASK, Gdk.ModifierType.MOD1_MASK))
    name = Gdk.keyval_name(event.keyval) or ""
    name = NAMES.get(name, name)
    if len(name) == 1:
        name = name.upper()     # Caps Lock changes nothing.
    return ("Control+" if ctrl else "") + ("Alt+" if alt else "") + ("Shift+" if shift else "") + name


def shown(key):
    """A key as it is said and written."""
    return key.replace("BackSpace", "Backspace")


def jingle_of(key):
    """The number of a jingle key, 1 to 24, or 0."""
    plain_key = key.removeprefix("Control+")
    if plain_key[:1] == "F" and plain_key[1:].isdigit() and 1 <= int(plain_key[1:]) <= 12:
        return int(plain_key[1:]) + (12 if plain_key != key else 0)
    return 0


def find(key, part):
    """What a key does in a part of the window, or None."""
    for a in ACTIONS:
        if key in a.keys and a.part == part:
            return a
    for a in ACTIONS:
        if key in a.keys and not a.part:
            return a
    return None


HELP = """Sona Broadcast Center runs a radio show. It goes on by itself when you close this window or when the window \
has a fault: open it again, and you are back in your show.

A show in five steps: add songs with Control+N, or paste them from the file manager. Control+B goes on air. Space starts \
the first song, and the others follow by themselves. Control+M opens your microphone, and closes it. Control+Shift+T \
is your talk break: the music goes and your microphone opens, and the same key brings the next song. To plan one ahead, \
Control+K puts a talk break between two songs: the music stops there and waits for you. At the \
end, Control+B again takes you off the air.
The first time, Control+B asks for the address and the password of your station. Listeners hear you only after "You are \
on the air" was said. When the connection is lost, that is said, and it is tried again by itself.
You can have several stations. Control+Shift+B opens the list of them. Each station is a check box: Up and Down go from one to the \
next, and Space checks those that should get your show. The button "Broadcast to the selected stations" sends it there, \
to all at the same time, and so do Control+B and Control+Shift+G in the main window. Control+Shift+G only starts: it \
never takes you off the air. While you are on the air, a box counts at once. A \
station has a name in your list that only you see, and another one for listeners, such as on a status page. Control+N adds a station, Enter changes one, and Delete \
removes it. To hear or see a password, change the station and check "Show the password".

Control+R records your show, and ends the recording. In the file is what listeners hear: the music, the jingles and \
your voice, never your screen reader. The recordings go into the folder Sona Broadcasts in your music folder. The \
settings can choose another folder, another kind of file, and that every show is recorded by itself while you are on \
the air.
A playlist can start its recording by itself. Go to the song it should start before, mostly the first one, and press \
Control+Shift+R. Type a name for the recording and choose its folder. Then "Start recording" stands in the running \
order, and you go on adding songs and talk breaks as usual. Enter on that place changes the name and the folder, Delete \
takes it out, and it is saved with the playlist. When the show gets there, the song before it plays to its end, the \
recording starts, and the next song follows. Its cue sheet has the same name and is in the same folder. Without a name \
it is called after the day and the time. When there is a recording with that name already, the new one gets a number, \
such as "Friday show (2)". A recording that runs already ends there, and the new one goes on without a gap.
To end it by itself too, go to the last song that belongs into it and press Control+Shift+F. Then "Stop recording" \
stands after that song. Without that, a recording goes on when the playlist is over, until you press Control+R.
Each recording has a cue sheet beside it, a small file that ends in .cue and says which song began when. Add a recording \
here as you add a song: while it plays, or while you listen to it ahead with Control+L, each title is said as its song \
begins, and Control+I says which one it is. A recording and its cue sheet find each other also when you move one of them \
inside your music folder or give it another name. You can also add or open the cue sheet itself.

Control+Shift+S opens your schedule: songs, folders and playlists that play by themselves, every day or on the days you \
choose. Control+N adds an entry, Enter changes its time and everything else, Space switches it on and off, and Delete \
removes it. An entry can play everything, or one of its playlists or folders in turn, or some songs each time, going on \
where it stopped the last time. It can wait for the song that is playing, start at once, or go to the end of the \
running order. While your microphone is open, what waits for a song waits for you too, and Space starts it. The schedule \
goes on when this window is closed. After the computer was restarted, open this program once, or check "Start \
with the computer" in the schedule: then it opens by itself, and goes on with the schedule if that is switched on. The \
schedule plays the \
songs. It connects to a station only when you choose one: in the schedule, go to "Go on the air by itself at" with Alt+G \
and choose one of your stations, or every station that is checked in your list. Then it is connected when the program starts with the \
computer, and each time you switch the schedule on, such as after a live show. When the station does not answer, it is \
tried again until it does. Where you are on the air already, you stay. The station needs not be checked in your list: so \
Control+B can go to one for your live shows, and the schedule to another.

A rotation fills every hour by itself. In the schedule, Control+Shift+N makes one. Add your folders and playlists to \
it, and you hear how many songs are in each: one song comes from each in turn, until the hour is full. While many songs are read, you hear every 5 seconds how far it is. For each hour of the next day it makes a playlist, called \
for example Saturday January 2nd, 2027 1:00 PM. At the top of the hour that playlist comes into the running order, in \
the place of what is left of the hour before. What you added yourself stays. Every day and all day is a station that \
plays round the clock. You can also choose days of the week, hours, months, or dates of the year. When two rotations \
have the same hour, the more special one plays: one for December comes before one for the whole year.

The playlists are in the folder Sona Broadcast Playlists in your music folder, and you can change or delete them. After \
7 days they are deleted. The settings change that. A playlist that you made or changed yourself is never deleted.

Put new songs or folders into a folder of a rotation, and within about 2 minutes the playlists of the hours to come are \
made again with them. The hour that is playing stays as it is, and so does a playlist that you changed.

A new playlist is made and loaded every hour. You can choose 2 to 24 hours for a rotation instead. At the end it is said \
whether there were errors, and which songs could not be loaded. When nothing of a playlist can be loaded for 2 minutes, \
the schedule is switched off, so that you can look what is wrong. What is in the running order plays on.

Control+Shift+D switches the whole schedule off, for a show with your own playlists, and on again. Control+Delete \
empties the running order for your own show. What the rotation had \
in the running order goes out, and Control+Z brings it back. While it is off, no playlists are made. When it is on again, \
they are made again, and it goes into the hour that is running.

Two short beeps mean that the song ends in 10 seconds. Only you hear them. In the settings you can make that up to 2 \
minutes, or switch it off.

Control+Shift+M mutes the show on this computer, for when you leave a stream running by itself. Your stations and a \
recording still get everything. It stays muted until you press the key again, also after the program was closed. Beeps \
and what you listen to ahead are still heard.

While a song plays and you are in another window, a quiet beep comes every 5 seconds. It rises with the song: low at the \
beginning, high at the end. No beeps mean that no song is playing. Only you hear them, also when the show is muted or \
this window is closed. In this window there are none. Control+Shift+P switches them off and on, and the settings \
change how often they come.

The window has these parts. Tab and Shift+Tab go from one to the next, and in a row of buttons Left and Right go from \
button to button.
Alt+1: the running order, the songs of your show, from top to bottom.
Alt+2: the jingles, on F1 to F12 and Control+F1 to Control+F12.
Alt+3: the messages, everything that happened.
In a row of buttons, Space and Enter press the button. Everywhere else in the window, Space starts the next song.

Songs from the file manager: select songs, folders or playlists there, press Control+C, come back here with Alt+Tab, \
go to a song, and press Control+V. They go in after that song. Control+C here and Control+V in a folder of the file \
manager copies the files there. Your files are never moved or deleted from here.

In the lists, a letter goes to the next line that begins with it, when your screen reader does that; Control+F finds a \
song by any words in it.

Alt alone opens the menus. The menu key opens a menu for the selected song.

Listeners never hear your screen reader, and never what you listen to ahead. But if you use speakers, your open \
microphone hears them: wear headphones.
While your microphone is open, only what is urgent is said. The rest is in the messages.
"""


def help_text():
    """The help, with every key from the list."""
    out = [HELP]
    titles = {"show": "The show", "song": "The selected song (in the running order)", "order": "The running order",
              "jingle": "The selected jingle (in the jingles)", "rest": "The rest"}
    for row, title in titles.items():
        out.append(title + ":")
        for a in ACTIONS:
            if a.row == row:
                out.append(f"{' or '.join(shown(k) for k in a.keys)}: {plain(a.words)}. {a.about}")
        if row == "show":
            out.append("F1 to F12, and the same with Control: Play a jingle, or stop it. They work in every window of "
                       "this program, as does Control+M.")
        if row == "song":
            out.append("Escape: Stops listening ahead.")
        out.append("")
    return "\n".join(out).strip() + "\n"

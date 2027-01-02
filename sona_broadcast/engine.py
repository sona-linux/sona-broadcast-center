"""The link to the sound part (sona-broadcast-engine), which owns the show and
runs in the background. It is started here when it does not run yet, and goes
on without us. engine/link.go says what is asked and answered.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import json
import os
import socket
import subprocess

from gi.repository import GLib

PROTOCOL = 11
PROGRAM = os.environ.get("SONA_BROADCAST_ENGINE", "sona-broadcast-engine")
WAIT = 10.0             # seconds that a new sound part may take until it answers
STEP = 30               # milliseconds between two tries


def socket_path():
    return os.path.join(os.environ.get("XDG_RUNTIME_DIR") or f"/run/user/{os.getuid()}", "sona-broadcast.sock")


def log_path():
    folder = os.path.join(os.environ.get("XDG_STATE_HOME") or os.path.expanduser("~/.local/state"), "sona-broadcast")
    os.makedirs(folder, exist_ok=True)
    return os.path.join(folder, "engine.log")


class Engine:
    """events(name, message) is called for everything the sound part tells, and
    lost(why) when it is gone or never came."""

    def __init__(self, events, lost):
        self.events, self.lost = events, lost
        self.link = None
        self.watch = 0
        self.rest = b""
        self.waiting = {}       # what to do with the answers, by their numbers
        self.asked = 0
        self.process = None

    def begin(self, ready):
        """Connects; starts the sound part first when there is none. ready(hello)
        is called when it has answered."""
        self.tries = int(WAIT * 1000 / STEP)

        def attempt():
            if self.connect():
                self.ask("hello", ready)
                return False
            if self.process is None:
                try:
                    self.start()
                except OSError as e:
                    self.lost(f"The sound part, {PROGRAM}, could not be started: {e.strerror}.")
                    return False
            self.tries -= 1
            if self.tries <= 0:
                self.lost("The sound part does not answer.")
                return False
            return True
        if attempt():
            GLib.timeout_add(STEP, attempt)

    def start(self):
        path = log_path()
        fresh = not os.path.exists(path) or os.path.getsize(path) > 1000000
        with open(path, "w" if fresh else "a") as log:
            # In a session of its own, so that nothing that ends the window
            # ends the show.
            self.process = subprocess.Popen([PROGRAM], stdin=subprocess.DEVNULL, stdout=log, stderr=log,
                                            start_new_session=True, cwd="/")

    def connect(self):
        link = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM | socket.SOCK_CLOEXEC)
        try:
            link.connect(socket_path())
        except OSError:
            link.close()
            return False
        link.settimeout(10)
        self.link, self.rest = link, b""
        self.watch = GLib.io_add_watch(link.fileno(), GLib.PRIORITY_DEFAULT,
                                       GLib.IOCondition.IN | GLib.IOCondition.HUP | GLib.IOCondition.ERR, self.read)
        return True

    def close(self):
        """Lets go of the sound part, which goes on."""
        if self.watch:
            GLib.source_remove(self.watch)
        if self.link:
            self.link.close()
        self.link, self.watch, self.process = None, 0, None
        self.waiting.clear()

    def ask(self, do, then=None, **more):
        """Asks for something. then(answer) is called with the answer."""
        if self.link is None:
            return
        self.asked += 1
        if then:
            self.waiting[self.asked] = then
        try:
            self.link.sendall(json.dumps(dict(more, id=self.asked, do=do)).encode() + b"\n")
        except OSError:
            self.gone()

    def read(self, _fd, _condition):
        try:
            got = self.link.recv(1 << 20)
        except OSError:
            got = b""
        if not got:
            self.watch = 0
            self.gone()
            return False
        *whole, self.rest = (self.rest + got).split(b"\n")
        for text in whole:
            message = json.loads(text)
            if "event" in message:
                self.events(message["event"], message)
            else:
                then = self.waiting.pop(message.get("id"), None)
                if then:
                    then(message)
            if self.link is None:       # closed by what was just done
                return False
        return True

    def gone(self):
        if self.link is None:
            return
        self.close()
        self.lost("")

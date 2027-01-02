"""Starts the window, or brings the one that is open to the front.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import signal
import sys

import gi

gi.require_version("Gtk", "3.0")
from gi.repository import Gio, GLib, Gtk  # noqa: E402

from . import VERSION, autostart  # noqa: E402


class Program(Gtk.Application):
    def __init__(self, with_computer=False):
        super().__init__(application_id="com.sonalinux.Broadcast", flags=Gio.ApplicationFlags.FLAGS_NONE)
        self.window = None
        self.with_computer = with_computer

    def do_activate(self):
        if self.window is None:
            from .window import Window
            self.window = Window(self, self.with_computer)
            self.window.connect("destroy", self.closed)
        self.window.present()

    def closed(self, _window):
        self.with_computer = False
        self.window = None


def main():
    if "--version" in sys.argv[1:]:
        print("Sona Broadcast Center", VERSION)
        return 0
    GLib.set_prgname("sona-broadcast")
    GLib.set_application_name("Sona Broadcast Center")
    signal.signal(signal.SIGINT, signal.SIG_DFL)
    return Program(autostart.OPTION in sys.argv[1:]).run(sys.argv[:1])


if __name__ == "__main__":
    sys.exit(main())

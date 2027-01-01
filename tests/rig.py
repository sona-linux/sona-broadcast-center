"""What the tests share: a private sound system, a link to the engine, and a
look at what was recorded. Everything here runs inside tests/private.sh."""

import json
import os
import shutil
import socket
import subprocess
import sys
import time
import urllib.request

import numpy

RATE = 48000
started = []        # every program a test started; they end with it
failed = []


def check(right, what, detail=""):
    print(("ok    " if right else "FAIL  ") + what + (f": {detail}" if detail and not right else ""), flush=True)
    if not right:
        failed.append(what)
    return bool(right)


def finish():
    for p in reversed(started):
        if p.poll() is None:
            p.terminate()
            try:
                p.wait(5)
            except subprocess.TimeoutExpired:
                p.kill()
    print(f"{len(failed)} failed" if failed else "all passed", flush=True)
    sys.exit(1 if failed else 0)


def wait_for(look, seconds=10.0, step=0.05):
    end = time.monotonic() + seconds
    while True:
        found = look()
        if found or time.monotonic() > end:
            return found
        time.sleep(step)


def start(*command, log="programs.log", **more):
    with open("/tmp/" + log, "a") as out:
        more.setdefault("stdin", subprocess.DEVNULL)
        more.setdefault("stdout", out)
        p = subprocess.Popen(command, stderr=out, **more)
    started.append(p)
    return p


def proved_private():
    """Ends at once unless this really is the world of tests/private.sh."""
    if os.path.isdir("/dev/snd") or [n for _i, n in socket.if_nameindex()] != ["lo"] \
            or os.environ.get("XDG_RUNTIME_DIR") != "/tmp/run" \
            or any(k in os.environ for k in ("DISPLAY", "WAYLAND_DISPLAY", "PULSE_SERVER", "PIPEWIRE_REMOTE")):
        raise SystemExit("Run this with tests/private.sh.")


def out(*command):
    return subprocess.run(command, capture_output=True, text=True, timeout=20).stdout


class Sound:
    """A PipeWire of its own. The outputs lead nowhere and can be recorded; the
    microphone hears what is played into "mic_in"."""

    def __init__(self, outputs=("speakers",), microphone=True):
        self.outputs = outputs
        self.microphone = microphone
        self.modules = {}
        self.parts = []
        for variable, program, share in (("PIPEWIRE_CONFIG_DIR", "pipewire", "pipewire"),
                                         ("WIREPLUMBER_CONFIG_DIR", "wireplumber", "wireplumber")):
            prefix = os.path.dirname(os.path.dirname(os.path.realpath(shutil.which(program))))
            os.environ[variable] = f"{prefix}/share/{share}"
        self.begin()

    def begin(self):
        self.parts = [start("pipewire", log="sound.log")]
        if not wait_for(lambda: os.path.exists("/tmp/run/pipewire-0")):
            raise SystemExit("The private PipeWire did not start.")
        self.parts += [start("wireplumber", "-p", "policy", log="sound.log"), start("pipewire-pulse", log="sound.log")]
        info = wait_for(lambda: out("pactl", "info"), 15)
        if "Server String: /tmp/run/pulse/native" not in info:
            raise SystemExit("pactl does not talk to the private sound system:\n" + info)
        for name in self.outputs:
            self.plug_in(name)
        out("pactl", "set-default-sink", self.outputs[0])
        if not wait_for(lambda: out("pactl", "get-default-sink").strip() == self.outputs[0]):
            raise SystemExit("The private sound system has no outputs.")
        if self.microphone:
            self.plug_in("mic_in")
            self.make_microphone()

    def end(self):
        for p in reversed(self.parts):
            p.terminate()
            p.wait(10)

    def plug_in(self, name):
        self.modules[name] = out("pactl", "load-module", "module-null-sink", "sink_name=" + name, f"rate={RATE}",
                                 "channels=2", "sink_properties=device.description=" + name).strip()

    def make_microphone(self):
        self.modules["mic"] = out("pactl", "load-module", "module-remap-source", "master=mic_in.monitor", "source_name=mic",
                                  "source_properties=device.description=Microphone").strip()
        out("pactl", "set-default-source", "mic")
        if not wait_for(lambda: out("pactl", "get-default-source").strip() == "mic"):
            raise SystemExit("The private sound system has no microphone.")

    def remove_microphone(self):
        self.unplug("mic")
        self.unplug("mic_in")

    def unplug(self, name):
        out("pactl", "unload-module", self.modules.pop(name))

    def media_center(self):
        """The output Sona Media Center makes while it is open, as it makes it."""
        p = start("pw-loopback", "-n", "sona-media-center", "--channels", "2", "--capture-props",
                  '{ media.class=Audio/Sink node.name=sona-media-center node.description="Sona Media Center" '
                  'audio.position=[ FL FR ] }', "--playback-props",
                  '{ node.name=sona-media-center.playback node.description="Sona Media Center" media.role=Music '
                  'audio.position=[ FL FR ] }', log="media.log")
        if not wait_for(lambda: "\tsona-media-center\t" in out("pactl", "list", "short", "sinks")):
            raise SystemExit("The output of Sona Media Center is not there.")
        return p

    def record(self, name):
        """Records an output from now on, into /tmp/NAME.raw."""
        path = f"/tmp/{name}.raw"
        with open(path, "wb") as f:
            started.append(subprocess.Popen(
                ["parec", "--device=" + name + ".monitor", "--format=float32le", f"--rate={RATE}", "--channels=2",
                 "--raw", "--latency-msec=20"], stdout=f, stderr=subprocess.DEVNULL))
        if not wait_for(lambda: os.path.getsize(path) > 0):
            raise SystemExit(f"{name} can't be recorded.")
        return path

    def tone(self, output, frequency, level=0.1):
        """Plays a steady tone into an output until its program is ended."""
        source = subprocess.Popen(
            ["ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i",
             f"aevalsrc={level}*sin(2*PI*{frequency}*t)|{level}*sin(2*PI*{frequency}*t):s={RATE}",
             "-f", "f32le", "-"], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        started.append(source)
        return start("pacat", "--playback", "--raw", "--format=float32le", f"--rate={RATE}", "--channels=2",
                     "--device=" + output, stdin=source.stdout)


def song(name, frequency, seconds, level=0.1, sides=2, silence=0, title="", artist=""):
    """A sound file with one tone, in the format its name says."""
    path = f"/tmp/{name}"
    t = numpy.arange(int(44100 * seconds)) / 44100
    side = numpy.concatenate((level * numpy.sin(2 * numpy.pi * frequency * t), numpy.zeros(int(44100 * silence))))
    command = ["ffmpeg", "-v", "error", "-y", "-f", "f32le", "-ar", "44100", "-ac", str(sides), "-i", "-"]
    for tag, words in (("title", title), ("artist", artist)):
        if words:
            command += ["-metadata", f"{tag}={words}"]
    subprocess.run(command + (["-b:a", "192k"] if name.endswith(".mp3") else []) + [path], check=True,
                   input=numpy.repeat(side.astype("<f4"), sides).tobytes())
    return path


class Heard:
    """What was recorded: how loud each tone was, every 20 milliseconds."""

    def __init__(self, path, frequencies):
        sound = numpy.fromfile(path, dtype="<f4")
        sound = sound[:len(sound) // 2 * 2].reshape(-1, 2).mean(axis=1)
        self.step = RATE // 50
        parts = sound[:len(sound) // self.step * self.step].reshape(-1, self.step)
        self.length = len(sound) / RATE
        t = numpy.arange(self.step) / RATE
        window = numpy.hanning(self.step)
        self.tones = {}
        for f in frequencies:
            wave = numpy.exp(-2j * numpy.pi * f * t) * window
            self.tones[f] = numpy.abs(parts @ wave) * 2 / window.sum()
        self.loud = numpy.sqrt((parts ** 2).mean(axis=1))

    def when(self, frequency, over=0.02):
        """The stretches in which a tone was heard: [(from, to)], in seconds."""
        on = self.tones[frequency] > over
        edges = numpy.flatnonzero(numpy.diff(numpy.concatenate(([0], on.astype(int), [0]))))
        return [(a / 50, b / 50) for a, b in zip(edges[::2], edges[1::2])]

    def level(self, frequency, begin, end):
        part = self.tones[frequency][int(begin * 50):int(end * 50)]
        return float(numpy.median(part)) if len(part) else 0.0

    def quiet(self, begin, end, below=0.01):
        """The stretches between two moments in which nothing was heard."""
        off = self.loud[int(begin * 50):int(end * 50)] < below
        edges = numpy.flatnonzero(numpy.diff(numpy.concatenate(([0], off.astype(int), [0]))))
        return [(begin + a / 50, begin + b / 50) for a, b in zip(edges[::2], edges[1::2])]


class Station:
    """A real Icecast server, on the loopback of this private world."""

    PORT, PASSWORD = 8123, "hush"

    def __init__(self):
        share = os.path.join(os.path.dirname(os.path.dirname(os.path.realpath(shutil.which("icecast")))), "share/icecast")
        with open("/tmp/icecast.xml", "w") as f:
            f.write(f"""<icecast><limits><sources>4</sources><source-timeout>5</source-timeout></limits>
<authentication><source-password>{self.PASSWORD}</source-password><admin-user>admin</admin-user>
<admin-password>admin</admin-password></authentication><hostname>localhost</hostname>
<listen-socket><port>{self.PORT}</port><bind-address>127.0.0.1</bind-address></listen-socket>
<paths><logdir>/tmp</logdir><webroot>{share}/web</webroot><adminroot>{share}/admin</adminroot></paths>
<logging><errorlog>icecast.log</errorlog><loglevel>3</loglevel></logging></icecast>""")
        self.begin()

    def begin(self):
        self.process = start("icecast", "-c", "/tmp/icecast.xml", log="icecast.out")

        def there():
            with socket.socket() as s:
                return s.connect_ex(("127.0.0.1", self.PORT)) == 0
        if not wait_for(there):
            raise SystemExit("There is no Icecast:\n" + open("/tmp/icecast.out").read())

    def end(self):
        self.process.kill()
        self.process.wait()

    def status(self):
        """What the server says about the show, or None when there is none."""
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{self.PORT}/status-json.xsl", timeout=5) as a:
                return json.loads(a.read())["icestats"].get("source")
        except OSError:
            return None

    def listen(self, name, seconds):
        """What a listener hears for some seconds, as a recording."""
        return subprocess.Popen(["ffmpeg", "-nostdin", "-v", "error", "-y", "-i", f"http://127.0.0.1:{self.PORT}/live",
                                 "-t", str(seconds), "-f", "f32le", "-ar", str(RATE), "-ac", "2", f"/tmp/{name}.raw"])


class Engine:
    """A window, as far as the engine can tell."""

    def __init__(self, program):
        self.program = program
        self.id = 0
        self.told = []

    def start(self):
        self.process = start(self.program, log="engine.log")
        self.connect()

    def connect(self):
        self.link = socket.socket(socket.AF_UNIX)

        def there():
            try:
                self.link.connect("/tmp/run/sona-broadcast.sock")
                return True
            except OSError:
                return False
        if not wait_for(there):
            raise SystemExit("The engine did not start.")
        self.rest = b""
        self.hello = self.ask("hello")

    def read(self, seconds):
        """What the engine sends within some seconds, one after the other."""
        end = time.monotonic() + seconds
        while True:
            while b"\n" in self.rest:
                line, self.rest = self.rest.split(b"\n", 1)
                m = json.loads(line)
                if m.get("event") == "note":
                    self.told.append(m)
                yield m
            left = end - time.monotonic()
            if left <= 0:
                return
            self.link.settimeout(left)
            try:
                self.rest += self.link.recv(1 << 20)
            except TimeoutError:
                return

    def ask(self, do, **more):
        self.id += 1
        self.link.sendall(json.dumps(dict(more, id=self.id, do=do)).encode() + b"\n")
        for m in self.read(20):
            if m.get("id") == self.id:
                return m
        raise SystemExit(f"No answer to {do}.")

    def wait(self, seconds):
        for _ in self.read(seconds):
            pass

    def note(self, what, seconds=10):
        """The next note of a kind that was not asked for before."""
        def look():
            for i, n in enumerate(self.told):
                if n["what"] == what:
                    del self.told[:i + 1]
                    return n
            return None
        end = time.monotonic() + seconds
        while True:
            found = look()
            if found or time.monotonic() > end:
                return found
            self.wait(0.1)

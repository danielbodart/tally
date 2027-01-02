"""Runs zig-out/bin/tally-remote in qemu-arm, with files in place of the devices and a small tally in place of the real one.
  emulate.py QEMU OUT_DIR CASE                        one case of CASES. It saves the screens as OUT_DIR/CASE*.png
  emulate.py QEMU OUT_DIR sim --peer HOST:PORT        the same program with `tally sim` as tally (docs/harmony-remote.md)
  emulate.py ... sim --peer HOST:PORT --dongle PATH --key FILE   over a simulated radio, with the file of tally that has the key
Each case waits for what the program does, and not for a fixed time where that is possible."""
import argparse, atexit, hashlib, os, random, re, socket, struct, subprocess, sys, tempfile, threading, time, zlib
import secure

HERE = os.path.dirname(os.path.abspath(__file__))
KEY = bytes(range(32))  # of the remote and tally
UP, DOWN, OK, BACK, EXIT, MENU, INFO, PLAY, FORWARD, POWER, STAR = 103, 108, 352, 412, 174, 139, 358, 207, 159, 116, 364
PRESS, HOLD_KEY, REPEAT, RELEASE, TAP, HOLD, FOUND = 1, 2, 3, 4, 5, 6, 7
BLINK, LAP, HOLDABLE, PAD, HELD, IN_VIEW, THUMB = 1, 2, 4, 8, 16, 32, 256
SHORT, LONG, REPEATS, KEY_HELD = 1, 2, 4, 8


def fnv(b):
    h = 0x811C9DC5
    for c in b:
        h = (h ^ c) * 0x01000193 & 0xFFFFFFFF
    return h or 1


class Blocks(dict):
    """The blocks of the books, by their ids. tools/assets made the faces."""

    def __init__(self):
        self.faces = {}
        for line in open(os.path.join(HERE, "faces.txt")):
            if line[0] != "#":
                name, data = line.split()
                self.faces[name] = self.add(bytes.fromhex(data))

    def add(self, b):
        self[fnv(b)] = b
        return fnv(b)

    def page(self, name, title, items, height=None, bar=26):
        """items: (face, x, y, touch, motion, second face)"""
        b = b"".join(struct.pack("<IIIHHBHB", self.faces[f], self.faces[alt] if alt else 0, 0, x, y, touch, motion, touch) for f, x, y, touch, motion, alt in items)
        height = height or max(y for _, _, y, *_ in items) + 118
        return self.add(struct.pack("<BBBBBBBBHHI", name, 50, 10, 30, 20, 50, bar, len(items), height, 0, self.faces[title]) + b)

    def book(self, pages, keys=(), turn=0, open_=0, stay=False, app=False):
        """keys: (code, flags, hold in 20 ms, protocol, frames, signal)"""
        k = self.add(bytes([len(keys)]) + b"".join(struct.pack("<HBBBBI", *x) for x in keys))
        return self.add(struct.pack("<BBBBIB", 6, turn, open_, len(pages), k, stay + 2 * app) + b"".join(struct.pack("<I", p) for p in pages))


ALL = ("sky", "googletv", "bluray", "alloff", "switch", "pc", "playstation", "lights")
SOUNDS = ("movie", "music", "stereo", "game", "direct")
KEYS = [(UP, SHORT | REPEATS, 0, 1, 3, 0x81658), (DOWN, SHORT | REPEATS, 0, 1, 3, 0x81659), (OK, SHORT, 0, 1, 3, 0x8165C), (BACK, SHORT, 0, 1, 3, 0x81683),
        (PLAY, SHORT, 0, 1, 3, 0x8163E), (FORWARD, SHORT | LONG, 25, 0, 0, 0), (POWER, LONG, 50, 0, 0, 0), (EXIT, SHORT, 0, 0, 0, 0), (STAR, SHORT, 0, 1, 3, 0x81630)]


def rows(faces):
    return [(f if isinstance(f, str) else f[0], n % 2 * 120 + 2, n // 2 * 120 + 2, n + 1, 0 if isinstance(f, str) else f[1], None if isinstance(f, str) else f[2]) for n, f in enumerate(faces)]


class Tally(threading.Thread):
    """The part of tally that a player needs: Root, Part, Ack and Feedback."""

    def __init__(self, news):
        super().__init__(daemon=True)
        self.news, self.blocks = news, Blocks()
        self.sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.sock.bind(("127.0.0.1", 0))
        self.sock.settimeout(0.2)
        self.port, self.peer = self.sock.getsockname()[1], None
        self.session, self.gen, self.book, self.next = 7, 0, None, 1
        self.known, self.sessions, self.hello = None, [], None
        self.events, self.pointers, self.tilts, self.seconds, self.buzzes = [], [], [], [], 0
        self.muted, self.acks, self.closed = False, True, False
        self.file, self.size, self.asked = b"", 0, 0  # of an update
        self.secure = secure.Secure(KEY)
        self.frames = [0, 0, 0, 0]  # the frames and the bytes to tally, then to the remote
        self.start()

    def pages(self, live="sky", warming=None, turn=0, open_=0, keys=KEYS, stay=False):
        """The book of the sources and of the sound modes."""
        faces = []
        for s in ALL:
            if s == "alloff":
                faces.append(("alloff-on", HOLDABLE, "alloff-hold8"))
            elif s == "lights":
                faces.append("lights-off")
            elif s == warming:
                faces.append((s + "-warming", LAP, s + "-ring"))
            else:
                faces.append((s + "-live", IN_VIEW, None) if s == live else s + "-standby")
        b = self.blocks
        self.sources = b.page(1, "title-sources", rows(faces))
        self.sounds = b.page(2, "title-sky", rows([SOUNDS[0] + "-live", *SOUNDS[1:]]))
        return b.book([self.sources, self.sounds], keys, turn, open_, stay)

    def show(self, book):
        self.gen, self.book = self.gen % 255 + 1, book
        self.root()
        return self.gen

    def shown(self):
        return self.hello and self.hello[6] == self.gen

    def send(self, kind, data):
        if self.peer and not self.muted:
            self.put(self.secure.seal(bytes([kind] if kind == 0x82 else [kind, self.session]) + data))

    def put(self, b):
        if b:
            self.frames[2:] = self.frames[2] + 1, self.frames[3] + len(b)
            self.sock.sendto(b, self.peer)

    def root(self):
        if self.book:
            self.send(0x81, struct.pack("<BIB", self.gen, self.book, self.next))
        else:
            self.send(0x83, bytes([self.next]))

    def buzz(self, what):
        self.buzzes += 1
        self.send(0x84, bytes([self.buzzes, what]))

    def restart(self):
        """tally starts again: another session, and no memory of the remote."""
        self.session, self.known, self.gen = self.session + 1, None, 0
        self.secure.restart()

    def run(self):
        beat = time.monotonic() + 1
        while not self.closed:
            if time.monotonic() > beat:
                beat += 1
                if self.known is not None:
                    self.root()
            try:
                frame, peer = self.sock.recvfrom(100)
            except OSError:
                continue
            if not self.muted:
                self.peer = peer
                with self.news:
                    self.frames[:2] = self.frames[0] + 1, self.frames[1] + len(frame)
                    frame = self.secure.open(frame, self.put)
                    if frame:
                        self.take(frame[0], frame[1], frame[2:])
                    self.news.notify_all()

    def take(self, kind, session, d):
        if kind == 0x41 and self.file:  # an update (internal/player/wire/frozen)
            self.put(self.secure.seal(struct.pack("<BII", 0xC1, self.size, len(self.file)) + self.file[:6]))
        elif kind == 0x42:
            first, count = session + 256 * d[0], d[1]
            self.asked += count
            for n in range(first, min(first + count, -(-len(self.file) // 12))):
                self.put(self.secure.seal(struct.pack("<BH", 0xC2, n) + self.file[12 * n:12 * n + 12]))
        if kind & 0x70 == 0x40:
            return
        if kind == 1:
            self.hello = struct.unpack("<BBHHBBBBH", d)
            if session != self.known:
                self.known = session
                self.sessions.append(session)
                self.next = self.hello[7]
            elif 0 < (self.hello[7] - self.next) % 255 < 128:
                self.next = self.hello[7]
            self.root()
        elif session != self.known:
            return
        elif kind == 2:
            ref, id_, first, count = struct.unpack("<BIBB", d)
            b = self.blocks.get(id_, b"")
            last = max(len(b) - 1, 0) // 12
            for n in range(first, min(last + 1, first + count)) if b else [first]:
                self.send(0x82, bytes([ref, n, last]) + b[12 * n:12 * n + 12])
        elif kind == 3 and self.acks:
            e = struct.unpack("<BBBHIBH", d)[:6]  # seq, age, kind, code, page, touch, and the time
            if e[0] == self.next:
                self.next = self.next % 255 + 1
                self.events.append(e[2:])
            self.send(0x83, bytes([self.next]))
        elif kind == 4:
            self.pointers.append(struct.unpack("<HBBBHHbbH", d))  # seq, buttons, taps, holds, x, y, wheel, pan, millis
        elif kind == 5:
            seq, held, one, two, g, _ = struct.unpack("<BHHHIH", d)
            self.seconds.append(two)
            right, up, out = [((g >> 10 * i & 1023 ^ 512) - 512) * 4 for i in range(3)]
            self.tilts.append((seq, held, one, right, up, out))

    def keys(self):
        return [(k, code) for k, code, _, _ in self.events if k <= RELEASE]

    def touches(self):
        return [(k, page, touch) for k, _, page, touch in self.events if k >= TAP]


def codes(data):
    """The codes in a pattern of 36 kHz frames"""
    bits = "".join(f"{b:08b}" for b in data)
    n = next((n for n in range(18, 34, 2) if bits.find("1", bits.find("1" * 3 + "0") + 12) - bits.find("1") == n), 0)
    if not n:
        return []
    cyc = [int("1" in bits[i:i + n]) for i in range(0, len(bits) - n, n)]
    out, i = [], 0
    while i < len(cyc):
        if not cyc[i]:
            i += 1
            continue
        half = lambda k: cyc[min(i + int((8 + k + .5) * 444 * 36 / 1000), len(cyc) - 1)]
        out.append(int("".join(str(half(12 + 2 * b)) for b in range(28)), 2))
        i += int(80 * 444 * 36 / 1000)
    return out


def built(package):
    """Builds a Go program of tally. test.py builds them once, before the cases, in the directory TALLY_BUILT."""
    kept = os.environ.get("TALLY_BUILT")
    exe = os.path.join(kept or tempfile.gettempdir(), (os.path.basename(package) or "tally") + ("" if kept else f"-{os.getpid()}"))
    if not os.path.exists(exe):
        subprocess.run(["go", "build", "-o", exe, "./" + package], cwd=os.path.join(HERE, "..", ".."), env={**os.environ, "CGO_ENABLED": "0"}, check=True)
        if not kept:
            atexit.register(os.remove, exe)
    return exe


class Cable(threading.Thread):
    """The cable between the remote and a tally of Go. Somebody can pull it out."""

    def __init__(self, remote, own, tally):
        super().__init__(daemon=True)
        self.plugged, self.cut = True, False
        self.carried, self.last = 0, None  # frames, and the number of the last one before somebody pulls the cable out
        self.to_remote, self.to_tally = (socket.socket(socket.AF_INET, socket.SOCK_DGRAM) for _ in range(2))
        self.to_remote.bind(("127.0.0.1", 0))
        self.to_tally.bind(("127.0.0.1", own))
        self.peer = self.to_remote.getsockname()
        for s, to in ((self.to_remote, ("127.0.0.1", tally)), (self.to_tally, ("127.0.0.1", remote))):
            threading.Thread(target=self.carry, args=(s, to), daemon=True).start()

    def carry(self, s, to):
        back = self.to_tally if s is self.to_remote else self.to_remote
        while True:
            try:
                b = s.recv(100)
            except ConnectionError:
                continue
            except OSError:
                return
            if self.plugged:
                self.carried += 1
                if self.carried == self.last:
                    self.plugged = False
                try:
                    back.sendto(b, to)
                except OSError:
                    pass
                if self.cut and b[0] == secure.PAIR + 1:  # out in the middle of the pairing
                    self.plugged = self.cut = False


def free():
    """A free port below the ones that the system gives to other programs, so that no other test takes it first."""
    while True:
        port = random.randrange(10000, 32768)
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
            try:
                s.bind(("127.0.0.1", port))
                return port
            except OSError:
                pass


class Remote:
    def __init__(self, qemu, folder, out, name, news, peer, battery=False, idle=30000, event="key", limit=50000, key=None, key_file="remote.key", starter=False, air=None, chip=True):
        self.folder, self.out, self.name, self.news, self.log, self.at = folder, out, name, news, "", 0
        path = lambda n: os.path.join(folder, n)
        open(path("fb"), "wb").write(bytes(240 * 320 * 2 * 3))
        open(path("ir"), "wb").close()
        self.key_file = path(key_file)
        if key:
            open(self.key_file, "wb").write(key)
        power = "sys/bus/i2c/devices/1-0048/tps6507x-juniper/"
        self.source = path("root/" + power + "powersource")
        for f, v in {power + "powersource": "battery" if battery else "usb", power + "vbat": "4.05 0x0290", "sys/power/state": "", "dev/drv2605": "",
                     "sys/bus/i2c/devices/1-0019/xyz": "160 364 -1000", "sys/bus/i2c/devices/1-0019/data_rate": "", "proc/uptime": "11563.37 52477.74",
                     "proc/meminfo": "MemTotal: 61000 kB\nMemAvailable: 44032 kB", "mnt/data/x": "",
                     "sys/class/backlight/ap3156_backlight/brightness": "", "sys/class/leds/tps6507x:white/brightness": "", "sys/class/input/event2/device/inhibited": "",
                     "sys/bus/i2c/devices/1-0034/time": "1000", "sys/bus/i2c/devices/1-0034/wakeup_event": event}.items():
            os.makedirs(os.path.dirname(path("root/" + f)), exist_ok=True)
            open(path("root/" + f), "w").write(v + ("\n" if v else ""))
        self.chip, self.places = path("root/touch-chip") if chip else None, [None, None]
        self.place(0, None)
        self.pipes, self.code = [], 0
        os.makedirs(path("root/dev/input"))
        for n in ("keys", "touch", "root/dev/input/event1"):
            os.mkfifo(path(n))
            self.pipes.append(os.open(path(n), os.O_RDWR))
        port = free()
        self.air, self.port, rfspi = None, port, []
        if air is not None:  # the radio: internal/radio/airsim has the dongle and the air
            air = dict(air)
            device, self.dongle = path("rfspi"), air.pop("dongle", None)
            if not air.pop("off", None):
                open(self.key_file + ".radio", "w").write("on")
            to = ["--dongle", self.dongle or path("dongle")] if self.dongle or "tool" in air else ["--bridge", f"{peer[0]}:{peer[1]}"]
            if air.pop("tool", None):  # `tally radio` has the dongle and the other end of the cable
                self.dongle, self.tool = path("dongle"), port + 1
                peer = ("127.0.0.1", self.tool)
            elif air.pop("cable", None):  # the link of tally in Go, over the radio and a cable
                own, tally = free(), free()
                self.cable = Cable(port, own, tally)
                self.cable.cut = air.pop("cut", False)
                peer, self.tally_key = self.cable.peer, path("tally.key")
                to = ["--tally", f"127.0.0.1:{tally},127.0.0.1:{own}", "--key", self.tally_key]
            else:
                peer = ("127.0.0.1", 9)  # nothing answers there: no cable
            self.air = subprocess.Popen([built("internal/radio/airsim"), "--remote", device, *to, *(f"--{k}={v}" for k, v in air.items())], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
            assert self.air.stdout.readline() == "ready\n"
            self.said = ""  # by tally in Go
            self.hearer = threading.Thread(target=self.hear, daemon=True)
            self.hearer.start()
            self.rfspi = socket.socket(socket.AF_UNIX, socket.SOCK_SEQPACKET)
            self.rfspi.setsockopt(socket.SOL_SOCKET, socket.SO_SNDBUF, 1)  # the least: the device takes few frames
            self.rfspi.connect(device)
            rfspi = [self.rfspi.fileno()]
        exe = os.path.join(HERE, "..", "zig-out", "bin", "tally-remote")
        device = str(rfspi[0]) if rfspi else path("rfspi")
        args = [str(limit), path("fb"), path("keys"), path("touch"), path("ir"), str(idle), path("root"), str(port), peer[0], str(peer[1]), device, self.key_file]
        env = dict(os.environ)
        if starter:  # a starter that takes no update
            os.makedirs(path("root/data/tally"))
            open(path("root/data/tally/start"), "w").write("#!/bin/sh\nexit 7\n")
            os.chmod(path("root/data/tally/start"), 0o755)
            env.update(TALLY_RUNS="0a" * 32, TALLY_ROOT=path("root"))
        self.process = subprocess.Popen([qemu, "-cpu", "arm926", "-r", "2.6.37", exe, *args], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, errors="replace", pass_fds=rfspi, env=env)
        self.reader = threading.Thread(target=self.read, daemon=True)
        self.reader.start()

    def read(self):
        for line in self.process.stdout:
            with self.news:
                self.log += line
                self.news.notify_all()

    def hear(self):
        for line in self.air.stdout:
            with self.news:
                self.said += line
                self.news.notify_all()

    def wait(self, what, seconds=8):
        """Waits for a pattern in the log after the last one that came, or for a function to be true."""
        def found():
            m = re.compile(what).search(self.log, self.at)
            self.at = m.end() if m else self.at
            return m
        true = found if isinstance(what, str) else what
        with self.news:
            if not self.news.wait_for(true, seconds):
                import inspect
                raise AssertionError("no " + (what if isinstance(what, str) else inspect.getsource(what).strip()))

    def send(self, pipe, *events):
        os.write(self.pipes[pipe], b"".join(struct.pack("<iiHHi", 0, 0, *e) for e in (*events, (0, 0, 0))))

    def key(self, code, seconds=0.03):
        self.send(0, (1, code, 1))
        time.sleep(seconds)
        self.send(0, (1, code, 0))

    def place(self, n, at):
        """What the touch chip tells of finger n: a place on the sensor, or None."""
        self.places[n] = at
        if not self.chip:
            return
        d = bytearray(11)
        for k, p in enumerate(self.places):
            if p:
                x, y = p[0], 1009 - p[1]  # from the lower edge
                d[0] |= 1 << 2 * k
                d[1 + 5 * k:4 + 5 * k] = x >> 4, y >> 4, (y & 15) << 4 | x & 15
        fd = os.open(self.chip, os.O_WRONLY | os.O_CREAT)
        os.write(fd, d)  # at once, so that no reading has a part of it
        os.close(fd)

    def second(self, x, y):
        """The second finger: the kernel driver says nothing of it."""
        self.place(1, (x * 783 // 240 + 2, y * 1010 // 320 + 2))

    def raw(self, x, y, *more):
        self.place(0, (x, y))
        self.send(1, (3, 0, x), (3, 1, y), *more)

    def finger(self, x, y, new=False):
        self.raw(x * 783 // 240 + 2, y * 1010 // 320 + 2, *([(3, 24, 50)] if new else []))

    def lift(self):
        self.place(0, None)
        self.send(1, (3, 24, 0))

    def tap(self, x, y, seconds=0.03):
        self.finger(x, y, True)
        time.sleep(seconds)
        self.lift()

    def slide(self, a, b, steps=6, pause=0.012):
        self.finger(*a, True)
        for n in range(1, steps + 1):
            time.sleep(pause)
            self.finger(*(p + (q - p) * n // steps for p, q in zip(a, b)))
        self.lift()

    def file(self, name):
        with open(os.path.join(self.folder, name), "rb") as f:
            return f.read()

    def dark(self):
        """The last values of the backlight and of the key light are 0."""
        return all(self.file("root/sys/class/" + f + "/brightness")[-2:] in (b"60", b"20", b"00") for f in ("backlight/ap3156_backlight", "leds/tps6507x:white"))

    def infrared(self):
        return codes(self.file("ir"))

    def pulses(self):
        """The length of each vibration, in ms"""
        return list(self.file("root/dev/drv2605")[1::3])

    def pulsed(self, *want):
        self.wait(lambda: True)
        end = time.monotonic() + 3
        while self.pulses() != list(want):
            assert time.monotonic() < end, f"vibration {self.pulses()}, not {list(want)}"
            time.sleep(0.02)

    def sleeps(self):
        return self.file("root/sys/power/state").count(b"mem")

    def pixels(self):
        return struct.unpack("<76800H", self.file("fb")[:153600])

    def shot(self, name="", still=True):
        """Saves the screen, when it does not change any more."""
        fb, end = None, time.monotonic() + 2
        while still and fb != (fb := self.file("fb")[:153600]) and time.monotonic() < end:
            time.sleep(0.12)
        px = self.pixels()
        line = lambda y: b"\0" + b"".join(bytes(((v >> 11) * 255 // 31, (v >> 5 & 63) * 255 // 63, (v & 31) * 255 // 31)) for v in px[y * 240:y * 240 + 240])
        chunk = lambda t, q: struct.pack(">I", len(q)) + t + q + struct.pack(">I", zlib.crc32(t + q))
        with open(os.path.join(self.out, self.name + (name and "-" + name) + ".png"), "wb") as f:
            f.write(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 240, 320, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(b"".join(map(line, range(320))))) + chunk(b"IEND", b""))
        return px

    def end(self):
        """Closes the inputs: the program then ends by itself."""
        for p in self.pipes:
            os.close(p)
        try:
            code = self.process.wait(10)
        except subprocess.TimeoutExpired:
            self.process.kill()
            code = "the program did not end"
        self.reader.join(5)
        if self.air:
            self.rfspi.close()
            self.air.stdin.close()
            self.air.wait(5)
            self.hearer.join(5)
            self.log += "air: " + self.said
            assert "KEY ON THE AIR" not in self.said, "a key went over the radio"
        assert code == self.code and (code or "crash" not in self.log), f"exit {code}"


def started(t, r, **book):
    """The first book shows. What the log said before is not for the case: a slow computer can lose the link."""
    t.show(t.pages(**book))
    r.wait(t.shown)
    r.at = len(r.log)


def first(t, r):
    r.wait("tally: gone" if t.muted else "tally: connected")
    r.shot("waiting")
    started(t, r)
    assert t.hello[:4] == (6, 31, 240, 320) and t.hello[5] == 1 and 90 < t.hello[4] <= 100, t.hello
    for _ in range(5):  # a slow computer can need a second for the first picture
        px = r.shot()
        if px[60 * 240 + 60] and px[307 * 240 + 206]:
            break
    else:
        raise AssertionError("no key, or no dot of a page")


def paired(t, r):
    """The first contact gives the key. It stays in a file that only root can read, and never comes in the log."""
    started(t, r)
    assert secure.PAIR in t.secure.kinds
    assert r.file("remote.key") == b"TRK2" + KEY and os.stat(r.key_file).st_mode & 0o777 == 0o600
    assert not os.path.exists(r.key_file + ".new") and KEY.hex() not in r.log


def known(t, r):
    """A start with a key: tally gives none, and the file does not change."""
    started(t, r)
    assert secure.PAIR not in t.secure.kinds
    assert r.file("remote.key") == KNOWN


def stranger(t, r):
    """A key of another tally: the cable gives a new one."""
    started(t, r)
    assert r.file("remote.key") == KNOWN
    r.key(PLAY)
    r.wait(lambda: t.keys() == [(PRESS, PLAY)])


def unsaved(t, r):
    """The remote cannot write the key: no link, the screen tells it, and the log has one line."""
    # On a slow computer, the link can be gone before the key comes.
    r.wait(lambda: "cannot write the file with the key" in r.log and "tally: gone" in r.log)
    time.sleep(2.5)
    r.shot()
    assert not t.hello and secure.ACCEPT not in t.secure.kinds and r.log.count("cannot write") == 1


def alone(t, r):
    t.muted = True
    r.wait("tally: gone")
    r.shot()
    r.key(OK)
    r.pulsed(30, 30)
    r.key(INFO)
    r.wait("info screen on")
    r.shot("info")
    t.muted = False
    r.wait("tally: connected")
    r.key(BACK)
    r.wait("info screen off")
    started(t, r)


def change(t, r):
    """The content changes while a finger scrolled the page: the page and the scroll stay."""
    started(t, r)
    r.slide((100, 280), (100, 80))
    r.wait("speed:")
    before = r.shot()
    t.show(t.pages(warming="switch"))
    r.wait(t.shown)
    time.sleep(0.6)
    r.shot("ring", still=False)
    t.show(t.pages(live="switch"))
    r.wait(t.shown)
    after = r.shot("live")
    assert before != after and before[240 * 294:] == after[240 * 294:]
    t.show(t.pages(live="switch", turn=1, open_=1))
    r.wait(r"book \d+: 2 pages, page 1")
    r.shot("turn")
    parts = len(t.blocks)
    assert "load:" not in r.log and parts


def tap(t, r):
    started(t, r)
    r.finger(180, 60, True)
    time.sleep(0.15)
    r.shot("down")
    r.lift()
    r.wait(lambda: t.touches() == [(TAP, t.sources, 2)])
    r.pulsed(30)
    r.tap(120, 60)  # between two items
    r.tap(60, 180)
    r.wait(lambda: t.touches()[1:] == [(TAP, t.sources, 3)])


def hold(t, r):
    started(t, r)
    r.finger(180, 180, True)
    time.sleep(0.5)
    r.shot("half", still=False)
    r.wait(lambda: t.touches() == [(HOLD, t.sources, 4)])
    r.lift()
    r.pulsed(80)
    r.tap(180, 180)
    r.wait(lambda: t.touches()[1:] == [(TAP, t.sources, 4)])


def swipe(t, r):
    started(t, r)
    r.slide((200, 100), (60, 100))
    r.wait("page 1")
    r.shot()
    r.tap(180, 60)
    r.wait(lambda: t.touches() == [(TAP, t.sounds, 2)])
    r.slide((60, 100), (200, 100))
    r.wait("page 0")


def scroll(t, r):
    started(t, r)
    r.slide((100, 300), (100, 60), 12)
    r.wait("speed:")
    r.shot()
    assert not t.events
    r.tap(60, 230)  # the last row
    r.wait(lambda: t.touches() == [(TAP, t.sources, 7)])


def in_view(t, r):
    """The live source shows when its page comes back, and the page does not move while a person looks at it."""
    def away_and_back(live):
        r.slide((60, 200), (200, 200))
        r.wait("page 1")
        t.show(t.pages(live=live))
        r.wait(t.shown)
        time.sleep(0.6)  # the page is off the screen
        r.slide((200, 200), (60, 200))
        r.wait("page 0")
        time.sleep(0.6)

    started(t, r)
    first = r.shot("sky")
    away_and_back("playstation")  # the last row
    last = r.shot("playstation")
    r.tap(60, 230)
    r.wait(lambda: t.touches() == [(TAP, t.sources, 7)])
    t.show(t.pages(live="sky"))
    r.wait(t.shown)
    r.tap(60, 230)  # the page did not move
    r.wait(lambda: t.touches()[1:] == [(TAP, t.sources, 7)])
    away_and_back("sky")
    assert first != last and r.shot("back") == first, "the first row does not show"


def keyboard(t, r):
    """A page with 26 small keys, which scrolls."""
    letters(t, r)
    r.shot()
    r.tap(210, 90)
    r.slide((100, 280), (100, 40), 12)
    r.wait("speed:")
    r.wait("speed:")
    time.sleep(0.8)
    r.tap(90, 270)  # Z
    r.wait(lambda: [e[2] for e in t.touches()] == [8, 26])


KEY_A, KEY_F, KEY_K = (30, 30), (90, 90), (150, 150)  # of the page of letters()


def letters(t, r):
    b = t.blocks
    items = [(f"key-{chr(65 + n)}", n % 4 * 60 + 2, n // 4 * 60 + 2, n + 1, 0, None) for n in range(26)]
    t.show(b.book([b.page(5, "title-keyboard", items, 420)], [(EXIT, SHORT, 0, 0, 0, 0), (STAR, SHORT, 0, 0, 0, 0)]))
    r.wait(t.shown)


def pressed(t):
    return "".join(chr(64 + e[2]) for e in t.touches())


def rollover(t, r):
    """Two thumbs that overlap: no letter gets lost, and they come in the order in which the thumbs came down."""
    letters(t, r)
    for _ in range(5):
        r.finger(*KEY_A, True)
        time.sleep(0.05)
        r.second(*KEY_F)
        time.sleep(0.05)
        r.lift()
        time.sleep(0.05)
        r.finger(*KEY_K, True)
        time.sleep(0.05)
        r.place(1, None)
        time.sleep(0.05)
        r.lift()
        time.sleep(0.05)
    r.wait(lambda: pressed(t) == "AFK" * 5)


def thumb(t, r):
    """A thumb that rests between two keys blocks nothing: the other finger presses, scrolls, and presses Star."""
    letters(t, r)
    r.finger(60, 60, True)
    time.sleep(0.1)
    for seconds in (0.06, 2.5):  # before and after the program sees that the thumb rests
        r.second(*KEY_K)
        time.sleep(0.06)
        r.place(1, None)
        time.sleep(seconds)
    r.wait(lambda: pressed(t) == "KK")
    for n in range(13):
        r.second(200, 280 - 10 * n)
        time.sleep(0.02)
    r.place(1, None)
    r.wait("speed:")
    time.sleep(0.8)
    r.second(90, 270)  # Z
    time.sleep(0.06)
    r.place(1, None)
    r.wait(lambda: pressed(t) == "KKZ")
    r.place(1, (100, -80))
    time.sleep(0.06)
    r.place(1, None)
    r.wait(lambda: t.keys() == [(PRESS, STAR)])
    r.lift()
    time.sleep(0.2)
    assert pressed(t) == "KKZ" and "cancelled" not in r.log


def second_scroll(t, r):
    """A second finger during a scroll presses nothing, and the scroll goes on. The same page works after that."""
    letters(t, r)
    r.finger(100, 280, True)
    for n in range(1, 13):
        time.sleep(0.02)
        r.finger(100, 280 - 10 * n)
        if n == 4:
            r.second(*KEY_A)
        if n == 9:
            r.place(1, None)
    r.second(*KEY_F)
    time.sleep(0.06)
    r.lift()
    time.sleep(0.06)
    r.place(1, None)
    r.wait("speed:")
    time.sleep(0.8)
    assert not t.touches(), t.touches()
    r.tap(90, 270)  # Z: the page is at its end
    r.wait(lambda: pressed(t) == "Z")


def pad(t, r):
    b = t.blocks
    page = b.page(9, "title-trackpad", [("pad", 0, 0, 28, PAD, None)], 320, 0)  # with edges of 28 px that scroll
    t.show(b.book([page], [(EXIT, SHORT, 0, 0, 0, 0)]))
    r.wait(t.shown)
    r.wait(lambda: t.pointers)
    zero = t.pointers[0]
    r.shot()
    r.raw(200, 200, (3, 24, 50))
    for n in range(1, 12):
        time.sleep(0.013)
        r.raw(200 + 20 * n, 200 + 10 * n)
    r.lift()
    moved = lambda n: (t.pointers[-1][n] - zero[n] + 0x8000) % 0x10000 - 0x8000
    r.wait(lambda: (moved(4), moved(5)) == (180, 90))
    r.tap(120, 120)
    r.wait(lambda: moved(2) == 1)
    r.key(DOWN)
    r.wait(lambda: t.pointers[-1][6] == -1)
    at = t.pointers[-1][4:6]
    for x, y, dx, dy, want in (700, 200, 0, 20, (1, 0)), (200, 960, 20, 0, (1, -2)):  # the page follows the finger
        r.raw(x, y, (3, 24, 50))
        for n in range(1, 7):
            time.sleep(0.013)
            r.raw(x + dx * n, y + dy * n)
        r.lift()
        r.wait(lambda: t.pointers[-1][6:8] == want)
    assert t.pointers[-1][4:6] == at, "the pointer moved"
    r.key(OK)
    r.key(MENU)
    r.wait(lambda: [b for b, p in zip([p[1] for p in t.pointers][1:], t.pointers) if b != p[1]] == [1, 0, 2, 0])
    r.finger(120, 120, True)  # a rest is a right click
    r.wait(lambda: moved(3) == 1)
    r.lift()
    r.finger(60, 60, True)
    r.second(160, 60)
    time.sleep(0.1)
    for n in range(1, 11):  # two fingers that slide down 10 px each time
        r.second(160, 60 + 10 * n)
        r.finger(60, 60 + 10 * n)
        time.sleep(0.02)
    r.lift()
    r.place(1, None)
    r.wait(lambda: t.pointers[-1][6] >= 5)
    time.sleep(0.1)
    r.finger(60, 60, True)  # and a tap of two is a right click
    r.second(160, 60)
    time.sleep(0.1)
    r.place(1, None)
    r.lift()
    r.wait(lambda: moved(3) == 2)
    r.key(EXIT)
    r.wait(lambda: t.keys() == [(PRESS, EXIT)])
    assert not t.touches() and t.pointers[-1][4:6] == at, "the pointer moved"


def gamepad(t, r):
    """Two keys at the same time, a finger, the tilt, and nothing that stays down at the end."""
    b = t.blocks
    page = b.page(9, "title-trackpad", [("pad", 0, 0, 0, HELD, None), ("key-A", 90, 250, 7, HELD, "key-B"), ("key-C", 90, 90, 40, THUMB, None)], 320, 0)
    show = lambda: t.show(b.book([page], [(EXIT, SHORT, 0, 0, 0, 0), (UP, KEY_HELD, 0, 0, 0, 0), (OK, KEY_HELD, 0, 0, 0, 0)]))
    rates = lambda: r.file("root/sys/bus/i2c/devices/1-0019/data_rate")
    show()
    r.wait(lambda: t.tilts and t.tilts[-1][1:] == (0, 0, 364, 160, 1000))
    with open(os.path.join(r.folder, "root/sys/bus/i2c/devices/1-0019/xyz"), "w") as f:
        f.write("-500 -800 0\n")
    r.wait(lambda: all(abs(a - w) < 10 for a, w in zip(t.tilts[-1][3:], (-800, -500, 0))))
    r.send(0, (1, UP, 1))
    r.wait(lambda: t.tilts[-1][1] == 1)
    r.send(0, (1, OK, 1))
    r.wait(lambda: t.tilts[-1][1] == 3)
    r.send(0, (1, UP, 0))
    r.wait(lambda: t.tilts[-1][1] == 2)
    r.finger(120, 120, True)
    r.wait(lambda: t.tilts[-1][2] & 255 in (120, 121, 122) and t.tilts[-1][2] >> 8 in (59, 60, 61))
    r.second(200, 20)
    r.wait(lambda: t.seconds[-1] & 255 in (200, 201, 202))
    r.place(0, None)  # the driver says nothing of this lift
    r.wait(lambda: t.tilts[-1][2] == 0 and t.seconds[-1])
    r.place(1, None)
    r.wait(lambda: not t.seconds[-1])
    r.lift()
    r.finger(120, 120, True)
    r.wait(lambda: t.tilts[-1][2])
    before = r.shot("middle")
    t.send(0x85, struct.pack("<bbbbB", 0, 0, 127, -127, 7))
    r.wait(lambda: r.shot("moved") != before)
    n = len(t.tilts)
    time.sleep(0.4)
    assert len(t.tilts) - n <= 4, "a remote that is still sends all the time"
    assert rates() == b"0x50", rates()
    r.key(EXIT)
    r.wait(lambda: t.keys() == [(PRESS, EXIT)])
    t.show(t.pages())
    r.wait(lambda: t.tilts[-1][1:] == (0, 0, 0, 0, 0))
    r.wait("gamepad left")
    assert rates() == b"0x30" and not t.touches() and not r.pulses(), (rates(), r.pulses())


def gamepad_dark(t, r):
    """The display stays on for the time of a pause, and goes off with all keys up."""
    b = t.blocks
    t.show(b.book([b.page(9, "title-trackpad", [("pad", 0, 0, 3, HELD, None)], 320, 0)], [(OK, KEY_HELD, 0, 0, 0, 0)]))
    r.wait(lambda: t.tilts)
    start = time.monotonic()
    r.send(0, (1, OK, 1))
    r.wait(lambda: t.tilts[-1][1] == 1)
    r.wait("display off", 15)
    assert time.monotonic() - start > 2.8, "the display goes off too soon"
    r.wait(lambda: t.tilts[-1][1:] == (0, 0, 0, 0, 0))


def keys(t, r):
    started(t, r)
    r.key(PLAY)
    r.key(FORWARD)
    r.key(FORWARD, 0.7)
    r.key(UP, 0.6)
    r.key(STAR)
    r.key(STAR)  # the same touch, which came twice
    r.wait(lambda: t.keys()[-1:] == [(PRESS, STAR)])
    assert {e[2] for e in t.events if e[0] <= RELEASE} == {t.sources}, "a key does not tell the page"
    got = t.keys()
    assert got[:4] == [(PRESS, PLAY), (PRESS, FORWARD), (HOLD_KEY, FORWARD), (PRESS, UP)], got
    assert got[-2:] == [(RELEASE, UP), (PRESS, STAR)] and set(got[4:-2]) == {(REPEAT, UP)}, got
    r.key(128)  # Stop has no entry
    r.wait("no function")
    r.pulsed(80, 30, 30, 30)
    assert not r.infrared()


def infrared(t, r):
    """tally goes: a key is its infrared code, and tally never gets it."""
    started(t, r)
    t.muted = True
    r.wait("tally: gone")
    r.key(BACK)
    r.key(PLAY)
    r.wait(rf"key {PLAY}: infrared")
    time.sleep(0.8)
    r.key(DOWN, 0.8)
    r.wait(r"held, \d more")
    r.key(FORWARD)  # it has no infrared code
    r.pulsed(30, 30)
    got = r.infrared()
    assert got[:6] == [0x81683] * 3 + [0x8163E] * 3 and len(got) > 10 and set(got[6:]) == {0x81659}, [hex(c) for c in got]
    t.muted = False
    r.wait("tally: connected")
    r.key(BACK)
    r.wait(lambda: t.keys())
    assert t.keys() == [(PRESS, BACK)] and r.infrared() == got


def unanswered(t, r):
    """An event with no answer goes away, with no infrared code."""
    started(t, r)
    t.acks = False
    r.key(BACK)
    r.wait("tally: gone", 1.5)
    time.sleep(0.2)
    assert not r.infrared()
    t.acks = True
    r.wait("tally: connected")
    r.key(PLAY)
    r.wait(lambda: t.keys() == [(PRESS, PLAY)])


def gone(t, r):
    started(t, r, warming="googletv")
    t.muted = True
    r.wait("tally: gone")
    a = r.shot()
    time.sleep(0.3)
    assert a == r.pixels(), "something moves without tally"
    r.tap(60, 60)
    r.pulsed(30, 30)
    r.slide((100, 200), (100, 60))  # the pages still scroll and turn: they are in the memory of the remote
    b = r.shot("scrolled")
    assert a[:240 * 200] != b[:240 * 200] and a[240 * 294:] == b[240 * 294:]
    r.slide((200, 100), (60, 100))
    r.wait("page 1")
    r.shot("page")
    t.muted = False
    r.wait("tally: connected")
    time.sleep(0.2)
    r.shot("back", still=False)
    assert not t.events and "page 0" not in r.log.split("page 1")[-1], "tally moves the page"


def restart(t, r):
    started(t, r)
    t.restart()
    t.show(t.pages(live="pc"))
    r.key(PLAY)
    r.wait(t.shown)
    r.wait(lambda: t.keys() == [(PRESS, PLAY)])
    r.shot()


def info(t, r):
    started(t, r)
    r.key(MENU, 1.2)
    assert "info" not in r.log
    r.slide((100, 280), (100, 80), 12)
    r.key(INFO)  # no entry in the key table: at once
    r.wait("info screen on")
    time.sleep(0.3)
    r.shot()
    r.tap(120, 100)
    r.wait("info screen off")
    t.show(t.pages(keys=[*KEYS, (INFO, SHORT, 0, 0, 0, 0)]))
    r.wait(t.shown)
    time.sleep(0.2)  # the key table can come after the pages
    r.key(INFO)
    r.wait(lambda: t.keys() == [(PRESS, INFO)])
    r.key(INFO, 0.7)
    r.wait("info screen on")
    r.key(EXIT)
    r.wait("info screen off")
    assert t.keys() == [(PRESS, INFO)] and not t.touches()


def find(t, r):
    started(t, r)
    t.buzz(1)  # the first one of a session does nothing
    t.buzz(2)
    r.pulsed(120, 120)
    r.wait("display off")
    kinds = lambda: [e[0] for e in t.events]
    light = lambda: r.file("root/sys/class/backlight/ap3156_backlight/brightness")

    def alert():
        """It runs: the picture is white, and the pulses come."""
        before = r.pulses()
        t.buzz(3)
        r.wait("feedback 3")
        r.pulsed(*before, 250, 250)

    def motion():
        r.send(2, (3, 40, 1), (3, 40, 0))

    alert()
    assert "display on" in r.log and set(r.pixels()) == {0xFFFF} and light().endswith((b"31", b"310")), light()
    r.key(PLAY)
    r.wait("found")
    r.wait(lambda: kinds() == [FOUND])
    n = len(r.pulses())
    r.shot()
    assert light().endswith(b"26") and len(r.pulses()) == n, "it goes on"
    alert()
    motion()  # at a pulse: the remote feels its own vibration
    time.sleep(0.1)
    assert "found" not in r.log[r.at:]
    for _ in range(20):  # a person lifts it
        motion()
        time.sleep(0.05)
    r.wait("found")
    r.wait(lambda: kinds() == [FOUND] * 2)
    alert()
    r.tap(60, 60)
    r.wait("found")
    r.wait(lambda: kinds() == [FOUND] * 3)
    r.tap(60, 60)
    r.wait(lambda: kinds() == [FOUND] * 3 + [TAP])
    r.wait("display off")
    alert()
    r.tap(60, 60)  # while it wakes, or after it
    r.wait("found")
    alert()
    t.buzz(4)
    r.wait("feedback 4")
    n = len(r.pulses())
    time.sleep(0.8)
    assert len(r.pulses()) == n and kinds() == [FOUND] * 3 + [TAP, FOUND], kinds()


def wake(t, r):
    """The key of the wake works too, and a touch only wakes. A lap does not keep the display on."""
    started(t, r, warming="googletv")
    r.wait("display off")
    r.key(PLAY)
    r.wait("display on")
    r.wait(lambda: t.keys() == [(PRESS, PLAY)])
    r.wait("display off")
    r.tap(60, 60)
    r.wait("display on")
    r.wait("display off")
    t.muted = True
    r.key(BACK)
    r.wait("tally: gone")
    r.wait(f"key {BACK}: infrared")
    assert len(t.events) == 1


def stay(t, r):
    """A press that runs keeps the display on: not when tally is silent, and not longer than 20 times the time to dark."""
    t.show(t.pages(stay=True))
    while not t.shown():  # the limit is short, so the keys keep the display on until the page is there
        r.key(PLAY)
        time.sleep(0.2)
    r.at = len(r.log)
    time.sleep(3)
    assert "display off" not in r.log[r.at:]
    ended = time.monotonic()
    t.show(t.pages())
    r.wait("display off")
    assert time.monotonic() - ended > 0.8, "no time to dark after the end"
    t.show(t.pages(stay=True))
    r.key(PLAY)
    r.wait("display on")
    r.wait(t.shown)
    time.sleep(1.5)
    assert "display off" not in r.log[r.at:]
    t.muted = True
    r.wait("tally: gone")
    r.wait("display off", 5)
    t.muted = False
    r.key(PLAY)
    r.wait("display on")
    pressed = time.monotonic()
    r.wait("display off", 30)
    assert 19 < time.monotonic() - pressed < 25, "the limit"


def lift(t, r):
    """A lift wakes the display on USB too, but not in the first 2 seconds, when a person puts the remote down."""
    started(t, r)
    for _ in range(2):
        r.wait("display off")
        r.send(2, (3, 40, 1), (3, 40, 0))
        time.sleep(2.5)
        assert "display on" not in r.log[r.at:], "it did not wait"
        r.send(2, (3, 40, 1), (3, 40, 0))
        r.wait("display on")
    assert r.sleeps() == 0 and not t.events, t.events


def sleep(t, r):
    started(t, r)
    r.wait("deep sleep: end", 20)
    r.wait("display on")
    r.wait(lambda: len(t.sessions) == 2)
    assert t.sessions[0] != t.sessions[1] and r.sleeps() == 1


def usb(t, r):
    started(t, r)
    r.wait("display off")
    time.sleep(12.5)
    assert r.sleeps() == 0


def alarm(t, r):
    started(t, r)
    r.wait("woken by alarm", 20)
    r.wait("woken by alarm")
    assert "display on" not in r.log and len(t.sessions) == 1


def glitch(t, r):
    """"battery" for 3 seconds while the cable is in"""
    started(t, r)
    for source, seconds in (("battery", 3), ("usb", 11)):
        with open(r.source, "w") as f:
            f.write(source + "\n")
        time.sleep(seconds)
    r.wait("power: battery")
    r.wait("power: external")
    assert r.sleeps() == 0


def sim(_, r):
    """A walk through examples/avdeck/layout.json: the PC with its steps, its trackpad and its keyboard."""
    r.wait(r"book \d+: ", 20)
    r.shot()
    r.tap(60, 280)
    r.wait("pages, page 1", 20)
    time.sleep(0.5)
    r.shot("progress", still=False)
    r.wait("2 pages, page 0", 40)
    r.shot("live")
    r.slide((200, 100), (40, 100))
    r.shot("pc")
    r.tap(60, 60)
    r.wait("1 pages, page 0")
    r.shot("trackpad")
    r.slide((60, 60), (160, 120))
    r.tap(100, 100)
    r.key(OK)
    r.key(EXIT)
    r.wait("2 pages, page 1")
    r.tap(180, 60)
    r.wait("2 pages, page 0")
    r.shot("letters")
    r.slide((100, 280), (100, 40), 12)
    r.shot("scrolled")
    r.slide((200, 100), (40, 100))
    r.shot("numbers")
    r.tap(40, 30)
    r.key(OK)
    r.key(EXIT)
    r.wait("2 pages, page 1")


def rest(t, r):
    """The touch chip does not answer. After a finger that was cancelled, the next touch works."""
    started(t, r)
    r.finger(120, 60, True)  # between two items: the sensor says nothing more, and the program resets it
    r.wait("touch: no signal for 2 s")
    r.lift()
    r.tap(60, 60)
    r.wait(lambda: [e[2] for e in t.touches()] == [1])
    r.finger(60, 60, True)
    r.key(INFO)
    r.wait("info screen on")
    r.lift()
    r.key(BACK)
    r.wait("info screen off")
    r.tap(180, 60)
    r.wait(lambda: [e[2] for e in t.touches()] == [1, 2])
    r.finger(60, 60, True)
    t.muted = True
    end = time.monotonic() + 6
    while "gone" not in r.log and time.monotonic() < end:  # the finger moves a little, so the sensor is not reset
        r.finger(60, 61, True)
        time.sleep(0.2)
    r.wait("tally: gone")
    r.lift()
    t.muted = False
    r.wait("tally: connected")
    r.tap(60, 180)
    r.wait(lambda: [e[2] for e in t.touches()] == [1, 2, 3])


def update(t, r):
    """An update does not load or start while an app shows, or while "find me" runs."""
    pack = zlib.compressobj(9, zlib.DEFLATED, -15)
    program = os.urandom(3000)
    file = hashlib.sha256(program).digest() + pack.compress(program) + pack.flush()
    started(t, r)
    app = lambda: t.show(t.blocks.book([t.blocks.page(200, "title-keyboard", [("key-A", 2, 2, 1, 0, None)])], app=True))
    app()
    r.wait(t.shown)
    t.buzz(1)
    t.size, t.file = len(program), file
    time.sleep(1.5)
    assert t.asked == 0, "it loads while an app shows"
    t.buzz(3)
    r.wait("feedback 3")
    t.show(t.pages())
    r.wait(t.shown)
    time.sleep(1.5)
    assert t.asked == 0, "it loads during find me"
    r.key(PLAY)
    r.wait("found")
    r.wait(lambda: t.asked >= len(file) // 12)
    app()
    r.wait(t.shown)
    assert "update: " not in r.log
    r.wait("display off")
    dark = time.monotonic()
    time.sleep(3)
    assert "update: " not in r.log, "it starts while an app shows"
    r.wait("update: " + hashlib.sha256(program).hexdigest()[:8])  # tally closed the app
    r.wait("update: not taken, code 7")
    assert time.monotonic() - dark > 3.5


def crash(t, r):
    r.code = 2
    started(t, r)
    assert not r.dark()
    r.wait("crash: a test")
    r.process.wait(5)
    assert r.dark(), "a light stays on"


def signal(t, r):
    """A signal of the processor also ends in the log."""
    r.code = 2
    started(t, r)
    r.process.send_signal(11)
    r.wait("crash: signal SEGV")
    r.process.wait(5)
    assert r.dark(), "a light stays on"


def radio(t, r):
    """The first book, a press, a change with no press, and a wake, over a radio that loses frames."""
    r.wait(lambda: t.hello)
    t.show(t.pages())
    r.wait(t.shown, 40)
    r.shot()
    r.key(PLAY)
    r.wait(lambda: t.keys() == [(PRESS, PLAY)])
    t.show(t.pages(live="pc"))
    r.wait(t.shown)
    r.shot("change")
    for n in range(3):
        r.wait("display off", 20)
        time.sleep(2)  # the radios lose each other
        r.key(PLAY)  # it waits for tally, and does not go as infrared
        r.wait("display on")
        r.wait(lambda: len(t.keys()) == n + 2)
    assert set(t.keys()) == {(PRESS, PLAY)} and not r.infrared()


def switch(_, r):
    """The cable goes out and in, and each press comes once and in order. The radio takes over with the same key."""
    events = lambda: [int(n) for n in re.findall(r"event (\d+)", r.said)]
    r.wait(lambda: "link.Connected" in r.said)
    r.wait("book 1: ")
    r.wait(lambda: "radio: on" in r.log)  # tally calls the remote, and tells that it has a radio
    assert "paired with the remote over the cable" in r.said and r.file("remote.key.radio") == b"on"
    count = 0
    for n in range(10):
        r.cable.plugged = n % 2 == 1
        for pause in (0.05, 0.3, 0.1, 0.7, 1.2 * (n % 3)):
            time.sleep(pause)
            r.key(PLAY)
            count += 1
        r.wait(lambda: len(events()) >= count, 3)
        time.sleep(1.5 * (n % 3))  # sometimes the radios lose each other
    time.sleep(0.5)
    assert events() == list(range(1, count + 1)) and "Dropped" not in r.said and not r.infrared(), (events(), count)
    assert "link.Lost" not in r.said, "the session ended"


def cut(_, r):
    """The cable goes in the middle of the pairing: the radio does not end it. The cable does, later."""
    r.wait("paired over the cable")
    r.wait("radio: on")
    time.sleep(3)
    assert "link.Connected" not in r.said and not os.path.exists(r.tally_key) and "another key" in r.said, r.said
    r.cable.plugged = True
    r.wait(lambda: "link.Connected" in r.said)
    r.wait("book 1: ")
    r.cable.plugged = False
    r.key(PLAY)
    r.wait(lambda: "event 1 " in r.said)


def pair(_, r):
    """`tally radio`: it takes the remote from a Hub only when it may, then pairs and measures."""
    home = {**os.environ, "XDG_STATE_HOME": r.folder}
    tool = lambda *a: subprocess.run([built(""), "radio", "--surface", "sofa", "--port", r.dongle, "--listen", f"127.0.0.1:{r.tool}", "--remote", f"127.0.0.1:{r.port}", *a], capture_output=True, text=True, timeout=100, env=home)
    r.wait("start:")
    for a in ((), ("--check",)):
        p = tool(*a)
        assert "PAIRED WITH ANOTHER HUB, 01020304" in p.stdout and ("--replace" in p.stderr) == (a == ()), p
    p = tool("--replace")
    r.log += p.stdout + p.stderr
    assert p.returncode == 0 and "pairing: done, place 1" in p.stdout and "result: good" in p.stdout and "paired with the remote" in p.stdout, p
    p = tool("--check")
    assert p.returncode == 0 and "paired with this dongle" in p.stdout, p


# The display must not go off before the first book is there, also on a slow computer.
SHORT_IDLE = {"idle": 2000}
ON_BATTERY = {**SHORT_IDLE, "battery": True}
KNOWN = b"TRK2" + KEY
CASES = {first: {}, paired: {}, known: {"key": KNOWN}, unsaved: {"key_file": "no/remote.key"}, stranger: {"key": b"TRK2" + bytes(32)},
         alone: {}, change: {}, tap: {}, hold: {}, swipe: {}, scroll: {}, in_view: {}, keyboard: {}, rollover: {}, thumb: {}, second_scroll: {}, pad: {}, gamepad: {}, gamepad_dark: SHORT_IDLE, keys: {}, infrared: {}, unanswered: {}, gone: {}, restart: {},
         info: {}, find: SHORT_IDLE, wake: SHORT_IDLE, stay: {"idle": 1000}, lift: SHORT_IDLE, sleep: ON_BATTERY, usb: SHORT_IDLE, alarm: {**ON_BATTERY, "event": "alarm"}, glitch: SHORT_IDLE,
         rest: {"chip": False}, update: {"idle": 5000, "starter": True}, radio: {"idle": 6000, "air": {"loss": 0.05, "repeat": 0.05, "relink": "400ms"}, "key": KNOWN},
         switch: {"air": {"cable": True, "off": True, "loss": 0.02}}, cut: {"air": {"cable": True, "cut": True}}, pair: {"air": {"tool": True, "off": True, "hub": 1, "loss": 0.02}}, crash: {"limit": -2000}, signal: {}}


def run(qemu, out, case, options, peer=None):
    """Runs a case. Gives what is wrong, or None, and the log."""
    news = threading.Condition()
    t = None if peer else Tally(news)
    with tempfile.TemporaryDirectory() as folder:
        r = Remote(qemu, folder, out, case.__name__, news, peer or ("127.0.0.1", t.port), **options)
        wrong = None
        for step in (lambda: case(t, r), r.end):
            try:
                step()
            except AssertionError as e:
                wrong = wrong or f"{e or 'wrong'} (line {e.__traceback__.tb_next.tb_lineno if e.__traceback__.tb_next else '?'})"
        if t:
            t.closed = True
        return wrong, r.log + (f"events: {t.events}\nframes and bytes to tally and to the remote: {t.frames}\n" if t else "")


if __name__ == "__main__":
    a = argparse.ArgumentParser()
    a.add_argument("qemu")
    a.add_argument("out")
    a.add_argument("case", choices=[c.__name__ for c in (*CASES, sim)])
    a.add_argument("--peer", help="HOST:PORT of another tally")
    a.add_argument("--dongle", help="PATH: with --peer, a simulated radio in place of the cable. PATH is the \"radio\" of the surface")
    a.add_argument("--key", help="FILE: the key of tally, because a radio gives none")
    a = a.parse_args()
    peer = a.peer and (a.peer.rsplit(":", 1)[0], int(a.peer.rsplit(":", 1)[1]))
    case = globals()[a.case]
    options = {"air": {"dongle": a.dongle}} if a.dongle else {}
    if a.key:
        options["key"] = b"TRK1" + bytes.fromhex(open(a.key).read()) + bytes(4)
    wrong, log = run(a.qemu, a.out, case, CASES.get(case, options), peer)
    print(log)
    sys.exit(wrong and "wrong: " + wrong)

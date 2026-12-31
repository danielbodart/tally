"""Tests an update over the link: tally-start and tally-remote in qemu-arm, and the real `tally sim`:
  update.py QEMU TALLY_DIR CASE
TALLY_DIR gets the programs of tally: build() makes them. A folder is the remote (tools/starter.py).
A program is a shell script that starts the real one, and then has as many bytes as a test wants."""
import json, os, re, signal, socket, struct, subprocess, sys, tempfile, threading, time
import emulate, install, starter

HERE = os.path.dirname(os.path.abspath(__file__))
REAL = os.path.join(HERE, "..", "zig-out", "bin", "tally-remote")
UP, INFO = 103, 358
VERSIONS = {"tally": None, "tally-other": 99}  # of the messages


def build(folder):
    """tally, and a tally with another version of the messages."""
    root = os.path.abspath(os.path.join(HERE, "..", ".."))
    wire = os.path.join(root, "internal", "player", "wire", "wire.go")
    for name, version in VERSIONS.items():
        more = []
        if version:
            with open(wire) as f:
                text, n = re.subn(r"\nconst Version = \d+\n", f"\nconst Version = {version}\n", f.read())
            assert n == 1, "no version in wire.go"
            with open(os.path.join(folder, "wire.go"), "w") as f:
                f.write(text)
            with open(os.path.join(folder, "overlay.json"), "w") as f:
                json.dump({"Replace": {wire: os.path.join(folder, "wire.go")}}, f)
            more = ["-overlay", os.path.join(folder, "overlay.json")]
        subprocess.run(["go", "build", *more, "-o", os.path.join(folder, name), "."], cwd=root, check=True)


def port():
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class Room:
    """A remote and its tally."""

    def __init__(self, qemu, tallies, folder, second=150, loss=None):
        """loss: with a simulated radio that loses this part of the packets."""
        self.folder, self.tallies, self.process, self.log = folder, tallies, None, ""
        self.b = b = starter.Box(qemu, folder)
        chip = "sys/bus/i2c/devices/1-0048/tps6507x-juniper/"
        self.source, self.voltage = chip + "powersource", chip + "vbat"
        for f, v in {"fb": bytes(240 * 320 * 6), "ir": b"", self.source: b"usb\n", self.voltage: b"4.05 0x0290\n", "sys/power/state": b""}.items():
            b.write(f, v)
        self.pipes = []
        for n in ("keys", "touch"):
            os.mkfifo(b.path(n))
            self.pipes.append(os.open(b.path(n), os.O_RDWR))
        self.ports = port(), port()  # of tally, and of the remote
        self.peer, more, address = self.ports[0], {}, self.ports[1]
        self.air = None
        if loss is not None:
            address = port()
            self.cable = emulate.Cable(self.ports[1], address, self.ports[0])
            self.peer, more = self.cable.peer[1], {"radio": os.path.join(folder, "dongle")}
            device = os.path.join(folder, "rfspi")
            self.air = subprocess.Popen([emulate.built("internal/radio/airsim"), "--remote", device, "--dongle", more["radio"], f"--loss={loss}"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
            assert self.air.stdout.readline() == "ready\n"
            self.radio = socket.socket(socket.AF_UNIX, socket.SOCK_SEQPACKET)
            self.radio.setsockopt(socket.SOL_SOCKET, socket.SO_SNDBUF, 1)  # the least: the device takes few frames
            self.radio.connect(device)
            b.fds = (self.radio.fileno(),)
        b.env["TALLY_SECOND_MS"] = str(second)  # the signs of life of the real program come each real second
        b.env["TALLY_LOADER"] = os.path.join(b.stubs, "loader")
        with open(b.env["TALLY_LOADER"], "w") as f:
            f.write(f'#!/bin/sh\nexec {qemu} -cpu arm926 -r 2.6.37 {b.path("data/tally/start")} "$@"\n')
        os.chmod(b.env["TALLY_LOADER"], 0o755)
        with open(os.path.join(folder, "config.json"), "w") as f:
            json.dump({"version": 2, "keys": [{"id": "TV", "label": "TV", "press": ["true"]}],
                       "surfaces": {"sofa": {"kind": "harmony", "listen": f"127.0.0.1:{self.ports[0]}", "remote": f"127.0.0.1:{address}", **more}}}, f)

    def program(self, name, size=30_000, idle=1500, reach=True):
        """The real program. The bytes at the end are its own, so they pack as it does."""
        b = self.b
        args = [b.qemu, "-cpu", "arm926", "-r", "2.6.37", os.path.abspath(REAL), "0", *(b.path(x) for x in ("fb", "keys", "touch", "ir")), str(idle), b.root,
                str(self.ports[1]), "127.0.0.1", str(self.peer if reach else 9), *map(str, b.fds)]
        with open(REAL, "rb") as f:
            return b"#!/bin/sh\necho version " + name.encode() + b"\nexec " + " ".join(args).encode() + b"\n" + f.read(size)

    def tally(self, program, name="tally"):
        """Starts tally with this program for the remote."""
        self.stop()
        path, waited = os.path.join(self.folder, "program"), self.log.count("waits for the remote on")
        with open(path, "wb") as f:
            f.write(program)
        self.process = p = subprocess.Popen([os.path.join(self.tallies, name), "sim", "--no-deck", "--config", os.path.join(self.folder, "config.json"), "--program", path],
                                            env={**os.environ, "XDG_STATE_HOME": os.path.join(self.folder, "state")}, stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True)

        def read():
            for line in p.stderr:
                self.log += line
        threading.Thread(target=read, daemon=True).start()
        self.b.wait(lambda: self.log.count("waits for the remote on") > waited)
        self.key(UP)  # tally says nothing to a remote with a dark display

    def stop(self):
        if self.process:
            self.process.kill()
            self.process.wait()
            self.process = None

    def end(self):
        self.stop()
        self.b.off()
        if self.air:
            self.air.kill()
            self.air.wait()
        for p in self.pipes:
            os.close(p)

    def key(self, code):
        for down in (1, 0):
            os.write(self.pipes[0], struct.pack("<iiHHi", 0, 0, 1, code, down) + struct.pack("<iiHHi", 0, 0, 0, 0, 0))
            time.sleep(0.03)

    def first(self, *a, **k):
        """The first version, good and on its own."""
        self.b.install(self.program("one", *a, **k))
        self.free()
        assert self.b.boot()
        self.b.wait("version a is good")

    def free(self):
        """As if the version came from tally, and not from a person."""
        os.remove(self.b.path("data/tally/kept"))

    def good(self, version, slot, seconds=40):
        self.b.wait(f"\nversion {version}\n", seconds)
        self.b.wait(lambda: self.b.state() == (slot, "-", 0), seconds)

    def said(self, what, seconds=20):
        self.b.wait(lambda: what in self.log, seconds)

    def refused(self):
        return self.b.read("data/tally/refused").split()


def whole(r):
    """An update of the full size, and a downgrade with the key of the same tally. A person can use the remote during the load."""
    old = r.program("one", os.path.getsize(REAL))
    r.b.install(old)
    r.free()
    r.b.boot()
    r.b.wait("version a is good")
    new = r.program("two", os.path.getsize(REAL))
    r.tally(new)
    r.said(": an update to " + install.digest(new)[:8] + " starts")
    start = time.monotonic()
    r.key(UP)
    r.b.wait("a key with no function")
    r.b.wait("update: " + install.digest(new)[:8], 60)
    print(f"{len(new)} bytes in {time.monotonic() - start:.1f} s")
    r.good("two", "b")
    assert r.b.read("data/tally/b/program") == new
    r.said("runs the program of this tally, " + install.digest(new)[:8])
    r.tally(old)
    r.b.wait(lambda: r.b.state() == ("a", "-", 0), 60)
    assert not r.refused() and "did not work" not in r.log


def version(r):
    """tally has other messages. Only the update works between them."""
    r.first()
    r.tally(new := r.program("two"), "tally-other")
    r.said("another version of the messages: it can only get an update")
    r.said("an update to")
    r.good("two", "b")
    r.said("runs the program of this tally, " + install.digest(new)[:8])
    assert "the remote is there" not in r.log
    r.tally(r.program("three"))  # and back
    r.good("three", "a")
    r.said("the remote is there")


def broken(r):
    """The new version crashes: the old one comes back, and tally does not send it again. The next one goes."""
    r.first()
    r.tally(starter.CRASH + os.urandom(2000))
    r.b.wait(lambda: r.refused()[1:] == [b"3"])
    r.b.wait(lambda: r.b.starts("one") == 2)
    r.said("did not work on the remote, which stays with")
    written = os.stat(r.b.path("data/tally/b/program")).st_ino
    r.key(UP)
    time.sleep(3)
    assert r.b.starts("crash") == 3 and written == os.stat(r.b.path("data/tally/b/program")).st_ino
    r.tally(r.program("two"))
    r.good("two", "b")


def alone(r):
    """The new version works, but does not reach tally: the old one comes back. It reaches tally, so there is one more trial."""
    r.first()
    r.tally(r.program("deaf", reach=False))
    r.b.wait("version deaf")
    time.sleep(8)
    assert r.b.state() == ("a", "b", 1), "good without a link"
    r.b.wait("it does not reach tally", 50)
    r.b.wait(lambda: r.b.starts("one") == 2)
    assert r.refused()[1:] == [b"1"]
    written = os.stat(r.b.path("data/tally/b/program")).st_ino
    r.b.wait(lambda: r.b.starts("deaf") == 2, 20)
    assert written == os.stat(r.b.path("data/tally/b/program")).st_ino, "written again"


def later(r):
    """tally goes off right after the update: the new version waits for it, also over two restarts of the remote."""
    r.first()
    r.tally(r.program("two"))
    r.b.wait("version two")
    r.process.kill()  # before the program is up
    for n in (1, 2):
        r.b.wait(lambda: r.b.starts("two") == 1)
        time.sleep(10)
        assert r.b.state() == ("a", "b", n)
        r.b.boot()
    r.tally(r.program("two"))
    r.good("two", "b")


def link(r):
    """The link is cut again and again: the load goes on where it was."""
    r.first(idle=16000)
    new = r.program("two", 200_000)
    r.tally(new)
    r.said("an update to")
    r.key(INFO)
    r.b.wait("info screen on")
    for _ in range(3):
        r.process.send_signal(signal.SIGSTOP)
        time.sleep(3.5)
        r.process.send_signal(signal.SIGCONT)
        time.sleep(0.3)
    assert "update: " not in r.b.log(), "too fast for this test"
    r.tally(new)  # the same program, from a tally that starts again
    r.said("the remote has the program")
    r.b.wait(lambda: "display off" in r.b.log(), 70)
    r.good("two", "b")


def power(r):
    """The remote loses its power during the load, during the write, and on trial."""
    r.first()
    loader = r.b.env["TALLY_LOADER"]
    with open(loader) as f:
        whole = f.read()
    cut = r.b.path("tmp/cut")
    r.tally(new := r.program("two", 200_000))
    r.said("an update to")
    r.b.boot()
    inside = 0
    for ms in (1, 5, 10, 15, 20, 25, 30, 40, 50, 70, 100, 150, 200):
        with open(loader, "w") as f:  # the power goes this long after the start of the write
            f.write(whole.replace("exec ", f"timeout -s KILL {ms / 1000} ") + f": > {cut}\nexec sleep 9\n")
        r.b.wait(lambda: os.path.exists(cut) or r.b.state()[1] == "b", 30)
        # Five restarts without a minute of work are a rest, and a fast computer does them all here.
        r.b.write("data/tally/state", re.sub(rb"tries \d+", b"tries 0", r.b.read("data/tally/state")))
        r.b.boot()
        s = r.b.state()
        assert s[:2] in (("a", "-"), ("a", "b")), s
        if s[1] == "b":
            break
        inside += os.path.exists(r.b.path("data/tally/b/program.new")) or os.path.exists(r.b.path("data/tally/b/program"))
        os.remove(cut)
    print(inside, "cuts with a part of the new version on the flash")
    with open(loader, "w") as f:
        f.write(whole)
    r.b.wait("version two")
    r.b.boot()  # on trial
    r.good("two", "b")
    assert r.b.read("data/tally/b/program") == new


def full(r):
    """The flash is full: the old version stays, and there is one try."""
    r.first()
    before = r.b.state()
    for d in ("data/tally/a", "data/tally/b"):
        os.makedirs(r.b.path(d), exist_ok=True)
        os.chmod(r.b.path(d), 0o555)
    try:
        r.tally(r.program("two"))
        r.b.wait("update: not taken, code 1")
        r.key(UP)
        r.said("could not store the program")
        time.sleep(2)
        assert r.b.state() == before and r.b.log().count("not taken") == 1 and r.b.starts("one") == 1
    finally:
        for d in ("data/tally/a", "data/tally/b"):
            os.chmod(r.b.path(d), 0o755)


def battery(r):
    """A battery that is low takes no update. A program that a person started takes none too."""
    r.first(idle=60000)
    r.b.write(r.source, b"battery\n")
    r.b.write(r.voltage, b"3.65 0x0290\n")
    time.sleep(8)  # the voltage is a mean
    r.tally(r.program("two"))
    r.said("waits: the battery of the remote is low")
    r.b.write(r.voltage, b"4.05 0x0290\n")
    r.said("an update to")
    r.said("the remote has the program")
    r.b.off()
    time.sleep(1)
    p = subprocess.Popen(["sh", "-c", r.program("two").split(b"\n")[2]], env=r.b.env, stdout=subprocess.DEVNULL)
    try:
        r.said("the remote takes no update")
    finally:
        p.kill()
        p.wait()


def on_air(r):
    """The remote has the key and the permission for the radio, and its cable."""
    # The display must stay on until the remote sees that the way changed.
    one = r.program("one", idle=6000)
    r.b.install(one)
    r.free()
    r.b.boot()
    r.b.wait("version a is good")
    r.tally(one)
    r.said("the remote is there")
    r.b.wait("radio: on")
    r.b.wait(lambda: r.b.read("mnt/data/tally-remote.key.radio") == b"on")


def radio(r):
    """An update with no cable, over a radio that loses 5% of the packets."""
    on_air(r)
    r.cable.plugged = False
    r.tally(new := r.program("two"))
    r.said("an update to")
    start = time.monotonic()
    r.b.wait("update: ", 60)
    print(f"{len(new)} bytes over the radio in {time.monotonic() - start:.1f} s")
    r.good("two", "b")
    r.said("runs the program of this tally, " + install.digest(new)[:8])


def away(r):
    """The cable goes in the middle of a load: it goes on over the radio."""
    on_air(r)
    r.stop()
    r.cable.last = r.cable.carried + 800  # of 1700
    r.tally(new := r.program("two"))
    r.b.wait(lambda: not r.cable.plugged)
    assert "update: " not in r.b.log(), "too fast for this test"
    r.b.wait("update: ", 60)
    r.good("two", "b")
    assert r.b.read("data/tally/b/program") == new


def kept(r):
    """A person loads a version. tally does not replace it by the program that it has then, but by the next one."""
    r.b.install(r.program("one"))
    r.b.boot()
    r.b.wait("version a is good")
    r.tally(two := r.program("two"))
    r.said("a person installed the program")
    r.b.wait(lambda: r.b.read("data/tally/kept").endswith(install.digest(two)[:12].encode() + b"\n"))
    r.b.boot()
    r.b.wait("tally: connected")
    time.sleep(4)
    assert r.b.state()[:2] == ("a", "-") and "an update to" not in r.log
    r.tally(three := r.program("three"))
    r.good("three", "b")
    r.b.install(four := r.program("four"))  # the same one as tally
    r.tally(four)
    r.good("four", "a")
    r.key(UP)
    r.b.wait(lambda: r.b.read("data/tally/kept").endswith(b" 000000000000\n"))
    r.tally(r.program("five"))
    r.b.wait("version five")


CASES = (radio, away, kept, alone, later, power, whole, link, broken, version, battery, full)  # the longest first

if __name__ == "__main__":
    qemu, tallies, name = sys.argv[1:4]
    with tempfile.TemporaryDirectory() as folder:
        r = Room(qemu, tallies, folder, 100 if name == "alone" else 150, 0.05 if name in ("radio", "away") else None)
        try:
            globals()[name](r)
        except AssertionError as e:
            tb = e.__traceback__.tb_next
            sys.exit(f"{r.b.log()}\n{r.log}\nwrong: {e or 'wrong'} (line {tb.tb_lineno if tb else '?'})")
        finally:
            r.end()

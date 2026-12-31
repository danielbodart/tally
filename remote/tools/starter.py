"""Tests zig-out/bin/tally-start in qemu-arm and tools/install.py, with a folder in place of the remote:
  starter.py QEMU OUT_DIR CASE
The programs that it starts are small shell scripts, and one time the real one. A second of the starter takes SECOND ms here."""
import inspect, os, re, signal, socket, subprocess, sys, tempfile, threading, time
import emulate, install

HERE = os.path.dirname(os.path.abspath(__file__))
SECOND = 50
START = open(os.path.join(HERE, "..", "zig-out", "bin", "tally-start"), "rb").read()
INIT = open(os.path.join(HERE, "..", "init.sh"), "rb").read()
OLD_INIT = b"#!/bin/sh\necho the program of Harmony-NG\n"
LIVE = b"while :; do printf '\\000'; sleep 0.1; done\n"


def program(name, body=b"printf '\\001'\n" + LIVE):
    return b"#!/bin/sh\necho version " + name.encode() + b"\n" + body


GOOD, BETTER = program("one"), program("two")
CRASH = program("crash", b"echo crash: a test\necho more\nexit 2\n")
HANG = program("hang", b"printf '\\000\\001'\nexec sleep 1000\n")
HANG_LATER = program("hang later", b"printf '\\001'\nfor n in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do printf '\\000'; sleep 0.2; done\nexec sleep 1000\n")
NOT_READY = program("not ready", LIVE)


class Box:
    """The remote: a folder with its files, and rcS."""

    def __init__(self, qemu, folder):
        self.root, self.qemu, self.steps, self.cut, self.boots, self.processes = os.path.join(folder, "root"), qemu, 0, None, 0, []
        self.backup = os.path.join(folder, "backup")
        self.stubs = os.path.join(folder, "stubs")
        for f, v in {"data/init.sh": OLD_INIT, "mnt/data/kernel6/ui-upgrade-pending": b"", "dev/watchdog": b"", "dev/i2c-1": b"", "tmp/x": b"", "proc/sys/kernel/random/boot_id": b"0",
                     "sys/class/backlight/ap3156_backlight/brightness": b"", "sys/class/leds/tps6507x:white/brightness": b""}.items():
            self.write(f, v)
        os.makedirs(self.stubs)
        for name in ("killall", "watchdog", "reboot"):  # never the ones of this computer
            path = os.path.join(self.stubs, name)
            open(path, "w").write(f'#!/bin/sh\necho {name} "$@" >> {self.root}/tmp/calls\n')
            os.chmod(path, 0o755)
        self.fds = ()  # that the programs keep: the radio
        self.env = {**os.environ, "PATH": self.stubs + ":" + os.environ["PATH"], "TALLY_ROOT": self.root, "TALLY_SECOND_MS": str(SECOND)}

    def path(self, name):
        return os.path.join(self.root, name)

    def write(self, name, data):
        os.makedirs(os.path.dirname(self.path(name)), exist_ok=True)
        with open(self.path(name), "wb") as f:
            f.write(data)

    def read(self, name):
        try:
            with open(self.path(name), "rb") as f:
                return f.read()
        except FileNotFoundError:
            return b""

    def here(self, command):
        """The command, with the paths of the folder, and the starter in qemu."""
        command = re.sub(r"(?<!put )(?<![\w/.])/(data|tmp|mnt|sys|proc|dev/watchdog)\b", self.root + r"/\1", command)
        return re.sub(r"(\S*/(?:tally/start|tally-start)) (?=run|put|load|use|stop|status)", rf"{self.qemu} -cpu arm926 -r 2.6.37 \1 ", command)

    def ssh(self, command, data=b""):
        """The connection, or the remote, ends after `cut` commands."""
        self.steps += 1
        if self.cut is not None and self.steps > self.cut:
            return 255, b""
        p = subprocess.run(["sh", "-c", self.here(command)], input=data, stdout=subprocess.PIPE, env=self.env)
        return p.returncode, p.stdout

    def installer(self, dry=False):
        self.said = []
        return install.Installer(self.ssh, self.backup, dry, self.said.append)

    def install(self, data, **more):
        self.installer().install(data, START, INIT, **more)

    def boot(self):
        """What rcS does. /tmp is RAM."""
        self.off()
        for name in ("calls", "tally/log", "tally/log.1", "tally/pid", "tally/now", "tally-start"):
            if os.path.exists(self.path("tmp/" + name)):
                os.remove(self.path("tmp/" + name))
        self.write("dev/watchdog", b"")
        self.write("proc/sys/kernel/random/boot_id", b"%d" % time.monotonic_ns())
        if os.path.exists(self.path("mnt/data/kernel6/ui-upgrade-pending")) or not os.access(self.path("data/init.sh"), os.X_OK):
            return False
        text = self.here(self.read("data/init.sh").decode())
        p = subprocess.Popen(["sh", "-c", text, "init.sh", "start"], env=self.env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True, pass_fds=self.fds)
        self.processes.append(p)
        return True

    def pid(self):
        return int(self.read("tmp/tally/pid") or 0)

    def children(self, paths=rb"root/data/tally/[ab]/program"):
        """The programs that run from this folder."""
        out, here = [], re.escape(os.path.dirname(self.root)).encode() + b"/"
        for p in filter(str.isdigit, os.listdir("/proc")):
            try:
                line = open(f"/proc/{p}/cmdline", "rb").read().split(b"\0")
            except OSError:
                continue
            if any(re.fullmatch(here + rb"(" + paths + rb")", x) for x in line):
                out.append(int(p))
        return out

    def off(self):
        """The power goes: all processes of the remote end at once."""
        for p in self.processes:
            try:
                os.killpg(p.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            p.wait()
            p.stdout.close()
        self.processes = []
        for pid in self.children(rb"stubs/loader|root/data/tally/start"):  # in other groups. They must not write after the end
            try:
                os.kill(pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
        end = time.monotonic() + 3
        while self.children() and time.monotonic() < end:
            time.sleep(0.02)

    def log(self):
        return (self.read("tmp/tally/log.1") + self.read("tmp/tally/log")).decode(errors="replace")

    def starts(self, version):
        return self.log().count(f"\nversion {version}\n")

    def wait(self, what, seconds=30):
        end = time.monotonic() + seconds
        true = (lambda: re.search(what, self.log())) if isinstance(what, str) else what
        while not true():
            assert time.monotonic() < end, "no " + (what if isinstance(what, str) else inspect.getsource(what).strip())
            time.sleep(0.02)

    def state(self):
        w = self.read("data/tally/state").split()
        return (w[1].decode(), w[3].decode(), int(w[5])) if len(w) > 5 else None

    def fed(self, yes=True):
        """The watchdog gets food in the time of three feeds, or none."""
        time.sleep(6 * SECOND / 1000)
        n = len(self.read("dev/watchdog"))
        time.sleep(15 * SECOND / 1000)
        assert (len(self.read("dev/watchdog")) > n) == yes, "the watchdog"

    def restart(self, program):
        """The restart of the installer."""
        i = self.installer()
        remote = threading.Thread(target=lambda: (self.wait(lambda: b"reboot" in self.read("tmp/calls")), self.boot()))
        remote.start()
        try:
            i.restart(program, 20, 0.1)
        finally:
            remote.join()

    def raises(self, action, text):
        try:
            action()
        except install.Wrong as e:
            assert text in str(e), f"{e}, and not {text}"
        else:
            raise AssertionError("no error: " + text)


def ready(b, *versions):
    """Installed, and each version became good."""
    b.install(versions[0])
    assert b.boot()
    b.wait("is good")
    for n, v in enumerate(versions[1:], 2):
        b.install(v)
        b.wait(lambda: b.log().count("is good") == n)


def start(b):
    """The first version, an update, a rollback, and a stop."""
    ready(b, GOOD)
    assert b.state() == ("a", "-", 0)
    b.fed()
    b.restart(GOOD)
    assert "Done." in b.said[1], b.said
    b.install(BETTER)
    b.wait("version two")
    assert b.state()[:2] == ("a", "b")
    b.wait(lambda: b.state() == ("b", "-", 0))
    b.installer().rollback()
    b.wait(lambda: b.starts("one") == 2)
    assert b.state()[:2] == ("b", "a")
    b.wait(lambda: b.state() == ("a", "-", 0))
    assert b.pid() and b.ssh("/data/tally/start stop")[0] == 0
    b.wait(lambda: b"watchdog -T 60" in b.read("tmp/calls"))
    assert not b.children()
    assert b.read("sys/class/backlight/ap3156_backlight/brightness").startswith(b"0")


def crashes(b):
    """A version on trial that crashes three times."""
    ready(b, GOOD)
    b.install(CRASH)
    b.wait(lambda: b.starts("one") == 2)
    assert b.starts("crash") == 3 and b.state()[:2] == ("a", "-")
    failure = b.read("data/tally/failure").decode()
    assert "version b on trial" in failure and "with exit code 2. crash: a test\n" in failure, failure
    b.fed()


def bad(b):
    """The good version fails too: the starter rests, and feeds the watchdog. The next start of the remote tries again."""
    ready(b, GOOD)
    b.write("data/tally/a/program", CRASH)
    b.write("data/tally/a/sha256", install.digest(CRASH).encode())
    for n in range(2):
        b.boot()
        b.wait("only waits for SSH")
        assert b.starts("crash") == 5
    b.fed()
    writes = os.stat(b.path("data/tally/state")).st_mtime_ns
    time.sleep(0.5)
    assert writes == os.stat(b.path("data/tally/state")).st_mtime_ns and b.starts("crash") == 5
    b.install(BETTER)  # SSH helps
    b.wait("version b is good")


def hang(b):
    """No sign of life: on trial, and later."""
    ready(b, GOOD)
    b.install(HANG)
    b.wait(lambda: b.starts("one") == 2)
    assert b.starts("hang") == 3 and b.log().count("it hangs") == 3
    b.install(HANG_LATER)
    b.wait(lambda: b.starts("hang later") == 2)
    assert b.state()[0] == "b" and "it hangs" in b.read("data/tally/failure").decode()
    b.fed()


def not_ready(b):
    """The screen or the touch chip does not work: no other try."""
    ready(b, GOOD)
    b.install(NOT_READY)
    b.wait(lambda: b.starts("one") == 2)
    assert b.starts("not ready") == 1 and "touch chip" in b.read("data/tally/failure").decode()


def silent(b):
    """The touch chip is silent, also with the good version: a new version is not refused for that."""
    ready(b, GOOD)
    os.remove(b.path("dev/i2c-1"))
    b.install(NOT_READY)
    b.wait("version b is good")
    assert not b.read("data/tally/refused")


def back(b):
    """A rollback to a version that failed needs a word more, and is a trial. An install of the good version ends a trial."""
    ready(b, GOOD)
    b.install(CRASH)
    b.wait(lambda: b.starts("one") == 2)
    b.raises(lambda: b.installer().rollback(), "failed on this remote")
    assert b.starts("crash") == 3
    b.installer().rollback(True)
    b.wait(lambda: b.starts("one") == 3)
    assert b.starts("crash") == 6
    b.wait(lambda: b.state() == ("a", "-", 0))
    b.install(BETTER)
    b.wait("version two")
    b.install(GOOD)
    b.wait(lambda: b.starts("one") == 4)
    assert b.state()[:2] == ("a", "-") and "the good version already" in "".join(b.said)
    b.installer().rollback()  # nothing is wrong with this one
    b.wait(lambda: b.state() == ("b", "-", 0))


def elsewhere(b):
    """An uninstall from another computer uses the copy on the remote, and leaves nothing of tally."""
    ready(b, GOOD)
    for end in ("", ".new", ".radio"):
        b.write("mnt/data/tally-remote.key" + end, b"x")
    os.remove(os.path.join(b.backup, "init.sh"))
    b.write("data/tally/init.sh.before", INIT)
    b.raises(lambda: b.installer().uninstall(START), "an init.sh of tally")
    b.write("data/tally/init.sh.before", OLD_INIT)
    b.installer().uninstall(START)
    assert b.read("data/init.sh") == OLD_INIT and not os.path.exists(b.path("data/tally"))
    assert not [n for n in os.listdir(b.path("mnt/data")) if "tally" in n]


def restarts(b):
    """Versions that hang the remote itself: only the watchdog ends that."""
    ready(b, GOOD)
    b.install(BETTER)
    b.wait("version two")
    for n in (2, 3):
        b.boot()
        b.wait("version two")
        assert b.state() == ("a", "b", n)
    b.boot()
    b.wait("version one")
    assert b.state() == ("a", "-", 1)
    for n in (2, 3, 4, 5):
        b.boot()
        b.wait(lambda: b.state() == ("a", "-", n))
    b.boot()
    b.wait("only waits for SSH")
    b.boot()
    b.wait("is good|version one")


def damaged(b):
    """A slot, the state, or the starter is damaged."""
    ready(b, GOOD, BETTER)
    b.write("data/tally/b/program", BETTER[:-9])
    b.boot()
    b.wait("version one")
    b.write("data/tally/state", b"\0" * 40)
    b.boot()
    b.wait("version one")
    b.write("data/tally/a/program", b"")
    b.boot()
    b.wait("only waits for SSH")
    b.fed()
    b.write("data/tally/start", b"")
    b.boot()
    b.wait(lambda: b"watchdog -T 60" in b.read("tmp/calls"))


def full(b):
    """The flash takes nothing: no install, no trial, and the good version runs."""
    ready(b, GOOD)
    b.off()
    b.install(BETTER)
    before = b.state()
    limited = lambda command, data=b"": Box.ssh(b, "ulimit -f 0; trap '' XFSZ; " + command, data)
    i = b.installer()
    i.ssh = limited
    b.raises(lambda: i.install(CRASH, START, INIT), "the flash did not take it")
    assert b.state() == before
    for d in ("data/tally", "data/tally/a", "data/tally/b"):
        os.chmod(b.path(d), 0o555)
    b.boot()
    b.wait("version one")
    assert b.state() == before
    for d in ("data/tally", "data/tally/a", "data/tally/b"):
        os.chmod(b.path(d), 0o755)


def clock(b):
    """The starter does not use the date: the files are from 1970, and from 2100."""
    ready(b, GOOD, BETTER)
    for t in (0, 4102444800):
        for folder, _, files in os.walk(b.path("data")):
            for f in files:
                os.utime(os.path.join(folder, f), (t, t))
        b.boot()
        b.wait("version b")
        b.wait(lambda: b.state() == ("b", "-", 0))
    assert b"realtime" not in START.lower()


def refuses(b):
    """What the installer does not do."""
    b.installer(True).install(GOOD, START, INIT)  # the dry run
    assert not os.path.exists(b.path("data/tally")) and not os.path.exists(b.backup) and b.read("data/init.sh") == OLD_INIT
    assert os.path.exists(b.path("mnt/data/kernel6/ui-upgrade-pending")) and not os.path.exists(b.path("tmp/tally-start")) and "would do" in b.said[0]
    b.raises(lambda: b.installer().uninstall(START), "backups")
    os.makedirs(b.backup)
    open(os.path.join(b.backup, "init.sh"), "w").write("of another remote")
    b.raises(lambda: b.install(GOOD), "of another remote")
    os.remove(os.path.join(b.backup, "init.sh"))
    ssh = b.ssh
    for part in ("put /data/tally/start ", "put /data/tally/init.sh.before ", "load ", "put /data/init.sh "):
        def broken(command, data=b""):
            """The bytes of this one step change on the way."""
            if part in command:
                command, data = command.replace("< /data/init.sh", "< /data/tally/start"), data[:-1] + b"?"
            return ssh(command, data)
        b.ssh = broken
        b.raises(lambda: b.install(GOOD), "checksum is wrong")
        assert not b.boot() and b.read("data/init.sh") == OLD_INIT
    b.ssh = ssh
    b.write("mnt/data/kernel6/no-ui", b"")
    b.raises(lambda: b.install(GOOD), "no-ui")
    os.remove(b.path("mnt/data/kernel6/no-ui"))
    b.install(GOOD)
    b.boot()
    b.wait("is good")
    b.install(GOOD)
    assert "the good version already" in "".join(b.said)


def cut(b):
    """The cable, or the remote, goes after each command of an install and of an uninstall. All can go on after that."""
    n = 0
    while True:
        b.steps, b.cut = 0, n
        try:
            b.install(GOOD)
            done = True
        except install.Wrong:
            done = False
        b.cut = None
        started = b.boot()
        if started:
            b.wait("version one")
        assert started == done or (started and b.state()), n
        if not started:
            assert b.read("data/init.sh") in (OLD_INIT, INIT)
        if done:
            break
        n += 1
    assert n > 20 and b.state()
    n = 0
    while True:
        b.steps, b.cut = 0, n
        try:
            b.installer().uninstall(START)
            done = True
        except install.Wrong:
            done = False
        b.cut = None
        started = b.boot()
        assert not started or b.read("data/init.sh") == INIT
        if done:
            break
        n += 1
    assert not started and b.read("data/init.sh") == OLD_INIT and not os.path.exists(b.path("data/tally")) and not os.path.exists(b.path("tmp/tally-start"))


def real(b):
    """The real program tells the starter that it is ready and that it lives."""
    for f, v in {"fb": bytes(240 * 320 * 6), "ir": b"", "sys/bus/i2c/devices/1-0048/tps6507x-juniper/powersource": b"usb\n"}.items():
        b.write(f, v)
    for n in ("keys", "touch"):
        os.mkfifo(b.path(n))
    pipes = [os.open(b.path(n), os.O_RDWR) for n in ("keys", "touch")]
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    exe = os.path.abspath(os.path.join(HERE, "..", "zig-out", "bin", "tally-remote"))
    args = [b.qemu, "-cpu", "arm926", "-r", "2.6.37", exe, "0", b.path("fb"), b.path("keys"), b.path("touch"), b.path("ir"), "30000", b.root, str(port), "127.0.0.1", "9"]
    b.env["TALLY_SECOND_MS"] = "150"  # its signs of life come each real second
    b.install(b"#!/bin/sh\nexec " + " ".join(args).encode() + b"\n")
    b.boot()
    b.wait("version a is good", 25)
    log = b.read("tmp/tally/log")
    assert b"start: pan=" in log and b"\0" not in log and b"\1" not in log
    for p in pipes:
        os.close(p)


def result(b):
    """A restart tells the truth about a version that fails, with and without another one."""
    b.install(CRASH)
    b.raises(lambda: b.restart(CRASH), "Nothing runs on the remote")
    b.raises(lambda: b.installer().restart(GOOD), "does not have this program")
    b.install(GOOD)
    b.wait("is good")
    b.off()
    b.install(CRASH)
    b.raises(lambda: b.restart(CRASH), "The remote runs a\n")


def chatty(b):
    """A program that writes without pause: the watchdog gets its food, and with no sign of life it ends."""
    b.install(program("chatty", b"exec yes word\n"))
    b.boot()
    b.wait(lambda: "it hangs" in b.read("data/tally/failure").decode())
    b.fed()
    b.wait(lambda: b.read("tmp/tally/now") == b"rests\n")
    assert len(b.log()) < 600000


def late(b):
    """A version from tally that does not reach it, and ends after more than a minute: three starts, and never again."""
    ready(b, GOOD)
    bad = program("late", b"printf '\\001'\nfor n in $(seq 40); do printf '\\000'; sleep 0.1; done\nexit 2\n")
    p = subprocess.run([b.qemu, "-cpu", "arm926", "-r", "2.6.37", b.path("data/tally/start"), "load", install.digest(bad), "link"], input=bad, env=b.env, stdout=subprocess.DEVNULL)
    assert p.returncode == 0
    b.wait(lambda: b.starts("one") == 2, 40)
    assert b.starts("late") == 3 and b.read("data/tally/refused").split() == [install.digest(bad).encode(), b"3"]
    b.wait(lambda: b.state() == ("a", "-", 0))


def older(b):
    """The good version fails later: the older one runs. If that one fails too, the remote rests, and then tries the good one."""
    fails = lambda n: program(n, f"[ -e {b.path('tmp/book')} ] && exit 2\nprintf '\\001'\n".encode() + LIVE)
    ready(b, one := fails("one"), fails("two"))
    b.write("tmp/book", b"")
    b.boot()
    b.wait("only waits for SSH")
    assert b.starts("two") == 10 and b.starts("one") == 3
    assert b.state() == ("b", "-", 0) and b.read("data/tally/refused").split() == [install.digest(one).encode(), b"3"]
    os.remove(b.path("tmp/book"))
    b.boot()
    b.wait("version two")
    b.wait(lambda: b.state() == ("b", "-", 0))


def early(b):
    """The first version, and a person who restarts the remote before the minute is over: it still starts."""
    b.install(GOOD)
    for n in range(1, 6):
        b.boot()
        b.wait(lambda: b.state() == ("-", "a", n))
    b.boot()
    b.wait("only waits for SSH")
    b.boot()
    b.wait("version a is good")


def battery(b):
    """At rest on battery: deep sleep after 10 minutes. Only a key gives one more try. On USB it stays on."""
    source, event = "sys/bus/i2c/devices/1-0048/tps6507x-juniper/powersource", "sys/bus/i2c/devices/1-0034/wakeup_event"
    sleeps = lambda: b.log().count("deep sleep for")
    b.env["TALLY_SECOND_MS"] = "10"
    b.write("sys/power/state", b"")
    b.write(source, b"usb\n")
    b.write(event, b"touch\n")
    b.install(CRASH)
    b.boot()
    b.wait("only waits for SSH")
    time.sleep(7)
    assert not sleeps(), "deep sleep on USB"
    b.write(source, b"battery\n")
    time.sleep(3)
    assert not sleeps(), "deep sleep too soon"
    b.wait(lambda: sleeps() > 2)
    assert b.read("sys/power/state") == b"mem\n"
    assert b.starts("crash") == 5, "motion is no key"
    b.write(event, b"key\n")
    b.wait(lambda: b.starts("crash") == 6)
    b.wait(lambda: b.log().count("only waits for SSH") == 2)
    time.sleep(0.5)
    assert b.starts("crash") == 6


def messages(b):
    """What ssh says, in words that help."""
    for text, hint in (("no matching key exchange method found. Their offer: curve25519-sha256", "KexAlgorithms"), ("Permission denied (publickey)", "--key FILE"), ("x", "does not answer")):
        run = install.over_ssh(f"sh -c 'echo \"{text}\" >&2; exit 255'")
        b.raises(lambda: run("true"), hint)
    assert install.over_ssh("sh -c")("echo yes; exit 3") == (3, b"yes\n")


CASES = (battery, back, silent, elsewhere, late, older, chatty, early, result, messages, hang, clock, real, start, bad, damaged, not_ready, crashes, refuses, restarts, full, cut)  # the longest first

if __name__ == "__main__":
    qemu, _, name = sys.argv[1:4]
    with tempfile.TemporaryDirectory() as folder:
        b = Box(qemu, folder)
        try:
            globals()[name](b)
        except AssertionError as e:
            where = e.__traceback__.tb_next
            sys.exit(f"{b.log()}\n{b.read('data/tally/failure').decode()}wrong: {e or 'wrong'} (line {where.tb_lineno if where else '?'})")
        finally:
            b.off()

"""Puts tally on a Harmony remote with SSH, so that the remote starts it by itself (docs/harmony-remote.md).
  ./run harmony install     the first time, or a new version. The new version is on trial
  ./run harmony status      what is on the remote
  ./run harmony rollback    the other version
  ./run harmony uninstall   the remote as it was before the first install
--dry-run reads the remote, and says what it would write. It writes nothing.
src/start.zig, on the remote, checks each file that it writes against the checksum of this computer."""
import argparse, hashlib, os, re, shlex, subprocess, sys, time

HERE = os.path.dirname(os.path.abspath(__file__))
INIT, BEFORE, START, RAM = "/data/init.sh", "/data/tally/init.sh.before", "/data/tally/start", "/tmp/tally-start"
HOLD, NO_UI = "/mnt/data/kernel6/ui-upgrade-pending", "/mnt/data/kernel6/no-ui"


class Wrong(Exception):
    pass


def digest(data):
    return hashlib.sha256(data).hexdigest()


def over_ssh(command):
    """A function that runs a command on the remote: gives its exit code and its output."""
    def run(what, data=b""):
        p = subprocess.run([*shlex.split(command), what], input=data, stdout=subprocess.PIPE)
        return p.returncode, p.stdout
    return run


class Installer:
    def __init__(self, ssh, backup, dry=False, out=print):
        self.ssh, self.backup, self.dry, self.out = ssh, os.path.join(backup, "init.sh"), dry, out

    def ask(self, command):
        """Reads something. A connection that fails is never an answer."""
        code, text = self.ssh(command + "; echo; echo end")
        if not text.endswith(b"\nend\n"):
            raise Wrong("the remote does not answer")
        return text[:-5]

    def there(self, path):
        return self.ask(f"[ -e {path} ] && echo yes").strip() == b"yes"

    def file(self, path):
        """The file, or None. Two reads must be equal."""
        if not self.there(path):
            return None
        a = self.ask(f"cat {path}")
        if a != self.ask(f"cat {path}"):
            raise Wrong(f"two reads of {path} are different")
        return a

    def change(self, what, command, data=b""):
        self.out(("would do: " if self.dry else "") + what)
        if self.dry:
            return ""
        code, text = self.ssh(command, data)
        text = text.decode(errors="replace").strip()
        if code != 0:
            raise Wrong(f"{what}: failed ({code}). {text}")
        return text

    def put(self, path, data):
        self.change(f"write {path}", f"{RAM} put {path} 755 {digest(data)}", data)
        if not self.dry and self.file(path) != data:
            raise Wrong(f"{path} is not what was sent")

    def starter_to_ram(self, starter):
        self.change("copy the starter to RAM", f"cat > {RAM} && chmod 755 {RAM}", starter)
        if not self.dry and self.file(RAM) != starter:
            raise Wrong("the copy of the starter in RAM is not right")

    def saved(self):
        try:
            with open(self.backup, "rb") as f:
                return f.read()
        except FileNotFoundError:
            return None

    def slots(self):
        """What each slot has: {"a": ("good", checksum), ...}"""
        text = self.ask(f"{START} status").decode(errors="replace")
        return {m[1]: (m[2], m[3]) for m in re.finditer(r"^([ab]): ([a-z ]+)(?:, (\w{64}))?$", text, re.M)}

    def install(self, program, starter, init, replace=False):
        if self.there(NO_UI):
            raise Wrong(f"{NO_UI} is there: the remote starts no program")
        now, first = self.file(INIT), False
        if now is None:
            raise Wrong(f"{INIT} is not there: this remote is not as this tool expects")
        if now != init:
            if b"/data/tally/start" not in now:
                first = True
            elif not replace:
                raise Wrong(f"{INIT} is an older one of tally. Use --starter to replace it and the starter")
        held = self.there(HOLD)
        if first:
            if not held:
                raise Wrong(f"{HOLD} is not there, so another program starts on this remote")
            old = self.saved()
            if old not in (None, now):
                raise Wrong(f"{self.backup} is of another remote, or of another time. Move it away")
            self.out(("would do: " if self.dry else "") + f"copy {INIT} to {self.backup}")
            if not self.dry:
                os.makedirs(os.path.dirname(self.backup), exist_ok=True)
                with open(self.backup, "wb") as f:
                    f.write(now)
                    f.flush()
                    os.fsync(f.fileno())
                if self.saved() != now:
                    raise Wrong("the backup is not right")
        elif held and (self.saved() is None or self.file(BEFORE) != self.saved()):
            raise Wrong(f"an install did not end, and the backups {BEFORE} and {self.backup} are not equal")

        there = self.file(START)
        if first or replace or there is None:
            self.starter_to_ram(starter)
            self.change("make /data/tally", "mkdir -p /data/tally && sync")
            self.put(START, starter)
        elif there != starter:
            self.out("the starter on the remote is another one, and stays. Use --starter to replace it")
        if first:
            # The remote itself compares its file with the copy on this computer.
            self.change(f"copy {INIT} to {BEFORE}", f"{RAM} put {BEFORE} 755 {digest(now)} < {INIT}")
        text = self.change(f"load the program, {digest(program)[:12]}", f"{START} load {digest(program)}", program)
        if text:
            self.out(text)
        if now != init:
            self.put(INIT, init)
        if held:
            self.release(program, starter if first or replace else None, init)
        elif not self.dry:
            self.has(program)

    def has(self, program):
        if digest(program) not in [s for word, s in self.slots().values() if word in ("good", "on trial")]:
            raise Wrong("the remote does not have the program")

    def release(self, program, starter, init):
        """The last step. Only from here on, the remote starts tally."""
        if not self.dry:
            self.has(program)
            if self.file(INIT) != init or self.file(BEFORE) != self.saved() or (starter and self.file(START) != starter):
                raise Wrong("a file on the remote is not right")
        self.change(f"remove {HOLD}", f"rm {HOLD} && sync")
        self.out("Done. The remote starts tally at its next restart: ./run harmony restart")

    def rollback(self):
        s = self.slots()
        good = next((k for k, v in s.items() if v[0] == "good"), None)
        trial = next((k for k, v in s.items() if v[0] == "on trial"), None)
        spare = next((k for k, v in s.items() if v[0] == "spare"), None)
        to = good if trial else spare
        if not to:
            raise Wrong("there is no other version that is whole")
        self.out(self.change(f"use version {to}, {s[to][1][:12]}", f"{START} use {to}"))

    def uninstall(self, starter):
        old, there = self.saved(), self.file(BEFORE)
        if old is None or there not in (None, old):
            raise Wrong(f"the backups {self.backup} and {BEFORE} are not there or not equal")
        self.starter_to_ram(starter)
        self.change("hold the start", f": > {HOLD} && sync && [ -e {HOLD} ]")  # from here on, a restart starts nothing
        self.change("stop tally", f"{RAM} stop")
        self.put(INIT, old)
        self.change("remove /data/tally", f"rm -rf /data/tally {RAM} && sync")

    def status(self):
        self.out(self.ask(f"{START} status").decode(errors="replace").strip() if self.there(START) else "tally is not on this remote")
        self.out("the remote starts " + ("nothing by itself" if self.there(HOLD) or self.there(NO_UI) else "its program by itself"))

    def boot(self):
        return self.ask("cat /proc/sys/kernel/random/boot_id")

    def restart(self, wait=240, pause=5):
        if self.there(HOLD) or self.there(NO_UI) or not self.there(START):
            raise Wrong("tally is not installed, so it would not start")
        before = self.boot()
        self.change("restart the remote", "sync; (sleep 1; reboot) >/dev/null 2>&1 &")
        end = time.monotonic() + wait
        while not self.dry:
            time.sleep(pause)
            try:
                text = self.ask(f"{START} status")
                if self.boot() != before and b"starter: runs" in text and b"on trial" not in text:
                    return self.status()
            except Wrong:
                pass
            if time.monotonic() > end:
                raise Wrong("no good version after 4 minutes. See ./run harmony status")


def main():
    state = os.environ.get("XDG_STATE_HOME") or os.path.expanduser("~/.local/state")
    a = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    a.add_argument("command", choices=("install", "status", "rollback", "uninstall", "restart"))
    a.add_argument("--dry-run", action="store_true", help="write nothing")
    a.add_argument("--starter", action="store_true", help="also replace the starter")
    a.add_argument("--backup", default=os.path.join(state, "tally", "harmony"), help="the folder for the files of the remote (%(default)s)")
    a.add_argument("--ssh", default="ssh -o BatchMode=yes -o ConnectTimeout=5 root@192.168.2.1", help="how to run a command on the remote (%(default)s)")
    a.add_argument("--files", default=os.path.join(HERE, "..", "zig-out", "bin"), help="the folder of tally-remote and tally-start")
    a = a.parse_args()

    def local(*path):
        with open(os.path.join(*path), "rb") as f:
            return f.read()
    i = Installer(over_ssh(a.ssh), a.backup, a.dry_run)
    try:
        if a.command == "install":
            i.install(local(a.files, "tally-remote"), local(a.files, "tally-start"), local(HERE, "..", "init.sh"), a.starter)
        elif a.command == "uninstall":
            i.uninstall(local(a.files, "tally-start"))
        else:
            getattr(i, a.command)()
    except (Wrong, OSError) as e:
        sys.exit(f"Error: {e}")


if __name__ == "__main__":
    main()

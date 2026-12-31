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
LINK_KEY = "/mnt/data/tally-remote.key"  # with the count of the starts, and with ".radio" the permission for the radio
HOLD, NO_UI = "/mnt/data/kernel6/ui-upgrade-pending", "/mnt/data/kernel6/no-ui"


class Wrong(Exception):
    pass


def digest(data):
    return hashlib.sha256(data).hexdigest()


# The SSH server of the remote is old: it has no post-quantum key exchange, which a careful SSH configuration wants.
OPTIONS = ("BatchMode=yes", "ConnectTimeout=5", "ServerAliveInterval=5", "ServerAliveCountMax=3", "KexAlgorithms=+curve25519-sha256",
           "IgnoreUnknown=WarnWeakCrypto", "WarnWeakCrypto=no-pq-kex")
SSH = " ".join(["ssh", *(f"-o {o}" for o in OPTIONS), "root@192.168.2.1"])
KEY = os.path.expanduser("~/.ssh/harmony_owner_ed25519")  # the name that Harmony-NG gives it
HINTS = {
    "no matching key exchange": "SSH on this computer refuses the old key exchange of the remote. Allow it: -o KexAlgorithms=+curve25519-sha256",
    "Permission denied": "the remote does not accept the key. Give the right one with --key FILE",
    "not accessible": "the file of the key is not there. Give the right one with --key FILE",
    "Host key verification failed": "this computer does not know the remote, or the remote changed. Connect one time with ssh, and check its host key",
    "timed out": "the remote does not answer. Is its cable in, and does this computer have the address 192.168.2.2?",
    "No route": "there is no way to the remote. Is its cable in, and does this computer have the address 192.168.2.2?",
}


def trouble(text):
    """What to do about a message of ssh."""
    return next((hint for part, hint in HINTS.items() if part in text), "the remote does not answer") + "\n" + text.strip()


def over_ssh(command):
    """A function that runs a command on the remote: gives its exit code and its output."""
    def run(what, data=b""):
        p = subprocess.run([*shlex.split(command), what], input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        text = p.stderr.decode(errors="replace")
        if p.returncode == 255:  # of ssh itself
            raise Wrong(trouble(text))
        sys.stderr.write(text)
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
        self.out("tally does not replace this version, until it has another program than now")
        if now != init:
            self.put(INIT, init)
        if held:
            self.release(program, starter if first or replace else None, init)
        elif not self.dry:
            self.has(program)

    def has(self, program):
        if digest(program) not in [s for word, s in self.slots().values() if word in ("good", "on trial")]:
            raise Wrong("the remote does not have this program, as good or on trial")

    def release(self, program, starter, init):
        """The last step. Only from here on, the remote starts tally."""
        if not self.dry:
            self.has(program)
            if self.file(INIT) != init or self.file(BEFORE) != self.saved() or (starter and self.file(START) != starter):
                raise Wrong("a file on the remote is not right")
        self.change(f"remove {HOLD}", f"rm {HOLD} && sync")
        self.out("Done. The remote starts tally at its next restart: ./run harmony restart")

    def rollback(self, failed=False):
        s = self.slots()
        good = next((k for k, v in s.items() if v[0] == "good"), None)
        trial = next((k for k, v in s.items() if v[0] == "on trial"), None)
        spare = next((k for k, v in s.items() if v[0] == "spare"), None)
        to = good if trial else spare
        if not to:
            raise Wrong("there is no other version that is whole")
        if not failed and f"\nrefused: {s[to][1]}, it failed here\n" in self.text() + "\n":
            raise Wrong(f"the other version, {s[to][1][:12]}, failed on this remote. To put it on trial again, use --failed")
        self.out(self.change(f"use version {to}, {s[to][1][:12]}", f"{START} use {to}"))

    def uninstall(self, starter):
        old, there = self.saved(), self.file(BEFORE)
        old = there if old is None else old  # another computer did the install
        if old is None or there not in (None, old):
            raise Wrong(f"the backups {self.backup} and {BEFORE} are not there or not equal")
        if b"/data/tally/start" in old:
            raise Wrong("the backup is an init.sh of tally, and not the one from before the install")
        self.starter_to_ram(starter)
        self.change("hold the start", f": > {HOLD} && sync && [ -e {HOLD} ]")  # from here on, a restart starts nothing
        self.change("stop tally", f"{RAM} stop")
        self.put(INIT, old)
        self.change("remove the key of the link and /data/tally", f"rm -f {LINK_KEY} {LINK_KEY}.new {LINK_KEY}.radio {LINK_KEY}.radio.new && rm -rf /data/tally {RAM} && sync")

    def text(self):
        return self.ask(f"{START} status").decode(errors="replace").strip()

    def status(self):
        self.out(self.text() if self.there(START) else "tally is not on this remote")
        self.out("the remote starts " + ("nothing by itself" if self.there(HOLD) or self.there(NO_UI) else "its program by itself"))

    def boot(self):
        return self.ask("cat /proc/sys/kernel/random/boot_id")

    def restart(self, program, wait=240, pause=5):
        """Restarts the remote. Good only if this program then works for a minute."""
        if self.there(HOLD) or self.there(NO_UI) or not self.there(START):
            raise Wrong("tally is not installed, so it would not start")
        self.has(program)
        before = self.boot()
        self.change("restart the remote", "sync; (sleep 1; reboot) >/dev/null 2>&1 &")
        end, text = time.monotonic() + wait, "the remote does not answer"
        while not self.dry:
            time.sleep(pause)
            try:
                if self.boot() != before:
                    text = self.text()
            except Wrong:
                pass
            now = (re.search(r"^now: (.*)$", text, re.M) or ("", ""))[1]
            mine = re.search(rf"^([ab]): (good|on trial), {digest(program)}$", text, re.M)
            if mine and mine[2] == "good" and now == "runs " + mine[1] and "good work: 0" in text:
                return self.out(text + "\nDone. The remote runs this version")
            if now == "rests":
                raise Wrong("the version does not work. Nothing runs on the remote\n" + text)
            if re.search(rf"^{now[-1:]}: spare", text, re.M) and time.monotonic() < end:
                continue  # this one ended a moment ago, and the other one starts
            if now and not (mine and now == "runs " + mine[1]):
                raise Wrong(f"this version does not run. The remote {now}\n{text}")
            if time.monotonic() > end:
                raise Wrong(f"no good version after {wait // 60} minutes\n{text}")


def main():
    state = os.environ.get("XDG_STATE_HOME") or os.path.expanduser("~/.local/state")
    a = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    a.add_argument("command", choices=("install", "status", "rollback", "uninstall", "restart"))
    a.add_argument("--dry-run", action="store_true", help="write nothing")
    a.add_argument("--starter", action="store_true", help="also replace the starter")
    a.add_argument("--failed", action="store_true", help="rollback also to a version that failed here. It is on trial")
    a.add_argument("--backup", default=os.path.join(state, "tally", "harmony"), help="the folder for the files of the remote (%(default)s)")
    a.add_argument("--ssh", default=SSH, help="how to run a command on the remote (%(default)s)")
    a.add_argument("--key", help=f"the file of the SSH key for the remote. The default is {KEY}, if it is there")
    a.add_argument("--files", default=os.path.join(HERE, "..", "zig-out", "bin"), help="the folder of tally-remote and tally-start")
    a = a.parse_args()

    def local(*path):
        with open(os.path.join(*path), "rb") as f:
            return f.read()
    if not a.key and a.ssh == SSH and os.path.exists(KEY):
        a.key = KEY
    if a.key:
        program, _, rest = a.ssh.partition(" ")
        a.ssh = f"{program} -i {shlex.quote(os.path.expanduser(a.key))} -o IdentitiesOnly=yes {rest}"
    i = Installer(over_ssh(a.ssh), a.backup, a.dry_run)
    try:
        if a.command == "install":
            i.install(local(a.files, "tally-remote"), local(a.files, "tally-start"), local(HERE, "..", "init.sh"), a.starter)
        elif a.command == "uninstall":
            i.uninstall(local(a.files, "tally-start"))
        elif a.command == "restart":
            i.restart(local(a.files, "tally-remote"))
        elif a.command == "rollback":
            i.rollback(a.failed)
        else:
            getattr(i, a.command)()
    except (Wrong, OSError) as e:
        sys.exit(f"Error: {e}")


if __name__ == "__main__":
    main()

"""Moves the pointer of this computer with the trackpad of the remote: trackpad.py [--minutes 120] [--gain 1.0]
Makes a virtual mouse through /dev/uinput. It goes away when this program ends.
The remote chooses the imitated radio: no delay, 10 ms, or 50 ms with 15 of 100 messages lost."""
import argparse, collections, fcntl, os, random, select, socket, struct, sys, time

MODES = [(0, 0), (0.010, 0), (0.050, 0.15)]
LEFT, RIGHT = 0x110, 0x111


class Mouse:
    def __init__(self):
        self.fd = os.open("/dev/uinput", os.O_WRONLY | os.O_NONBLOCK)
        for req, vals in ((0x40045564, (1, 2)), (0x40045565, (LEFT, RIGHT)), (0x40045566, (0, 1, 8, 11))):
            for v in vals:
                fcntl.ioctl(self.fd, req, v)
        fcntl.ioctl(self.fd, 0x405c5503, struct.pack("<HHHH80sI", 3, 0x1209, 0x7a11, 1, b"Harmony remote trackpad", 0))
        fcntl.ioctl(self.fd, 0x5501)

    def emit(self, events):
        now = time.time()
        os.write(self.fd, b"".join(struct.pack("<qqHHi", int(now), int(now % 1 * 1e6), *e) for e in [*events, (0, 0, 0)]))

    def close(self):
        self.emit([(1, LEFT, 0), (1, RIGHT, 0)])
        fcntl.ioctl(self.fd, 0x5502)
        os.close(self.fd)


def pace(units, seconds):
    """Steps of the mouse for each sensor unit: few for a slow finger, so it can aim, and more for a fast one.
    A slow finger does about 0.5 units each ms (24 mm each second)."""
    v = units / max(seconds * 1000, 8)
    return 0.35 + min(max(v - 0.5, 0) / 4.5, 1) * 1.45


signed = lambda v, bits: (v + (1 << bits - 1)) % (1 << bits) - (1 << bits - 1)


class Tracker:
    """Turns the totals of the messages into steps of a mouse."""

    def __init__(self, mouse, gain):
        self.mouse, self.gain, self.prev, self.rest = mouse, gain, None, [0.0, 0.0]

    def apply(self, m):
        old, self.prev = self.prev, m
        if old is None or old["session"] != m["session"]:
            return
        if signed(m["seq"] - old["seq"], 16) <= 0:
            self.prev = old
            return
        ev = []
        step = [signed(m[k] - old[k], 16) for k in "xy"]
        gain = self.gain * pace((step[0] ** 2 + step[1] ** 2) ** .5, min(((m["time"] - old["time"]) & 0xffffffff) / 1e6, 0.05))
        for i in (0, 1):
            self.rest[i] += step[i] * gain
            n = int(self.rest[i])
            self.rest[i] -= n
            if n:
                ev.append((2, i, n))
        if w := signed(m["wheel"] - old["wheel"], 16):
            ev += [(2, 8, w), (2, 11, w * 120)]
        for bit, code in ((1, LEFT), (2, RIGHT)):
            if (m["buttons"] ^ old["buttons"]) & bit:
                ev.append((1, code, int(bool(m["buttons"] & bit))))
        if ev:
            self.mouse.emit(ev)
        for k, button in (("taps", LEFT), ("holds", RIGHT)):
            for _ in range(min((m[k] - old[k]) % 256, 3)):
                self.mouse.emit([(1, button, 1)])
                self.mouse.emit([(1, button, 0)])


def decode(b):
    if len(b) != 22 or b[:4] != b"TPS1":
        return None
    return dict(zip(("session", "seq", "buttons", "taps", "mode", "holds", "x", "y", "wheel", "time"), struct.unpack("<HHBBBBHHHI", b[4:])))


def run(mouse, host, port, seconds, gain):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.connect((host, port))
    s.setblocking(False)
    tracker, waiting = Tracker(mouse, gain), collections.deque()
    end, hello, report = time.monotonic() + seconds, 0, time.monotonic() + 10
    rtts, gaps, last, dropped = [], [], None, 0
    while (now := time.monotonic()) < end:
        if now >= hello:
            hello = now + 1
            try:
                s.send(b"TPH1" + struct.pack("<I", int(now * 1e6) & 0xffffffff))
            except OSError:
                pass  # the cable is out
        while waiting and waiting[0][0] <= now:
            tracker.apply(waiting.popleft()[1])
        if now >= report:
            report = now + 10
            if gaps:
                g = sorted(gaps)
                print(f"mode {tracker.prev['mode']}: {len(g)} movements, a message each {g[len(g) // 2]:.1f} ms (middle), {g[int(len(g) * .95)]:.1f} ms (95 of 100), {dropped} dropped; "
                      f"cable there and back {sorted(rtts)[len(rtts) // 2]:.2f} ms" if rtts else "", flush=True)
            rtts, gaps, dropped = [], [], 0
        due = min(hello, report, waiting[0][0] if waiting else end)
        if not select.select([s], [], [], max(0, due - time.monotonic()))[0]:
            continue
        try:
            b = s.recv(64)
        except OSError:
            continue
        now = time.monotonic()
        if len(b) == 8 and b[:4] == b"TPR1":
            rtts.append(((int(now * 1e6) - struct.unpack("<I", b[4:])[0]) & 0xffffffff) / 1000)
        elif m := decode(b):
            if last and m["session"] == last["session"] and (m["x"], m["y"]) != (last["x"], last["y"]):
                gap = ((m["time"] - last["time"]) & 0xffffffff) / 1000
                if gap < 100:
                    gaps.append(gap)
            last = m
            delay, loss = MODES[min(m["mode"], 2)]
            if random.random() < loss:
                dropped += 1
            elif delay or waiting:
                waiting.append((max(now + delay, waiting[-1][0] if waiting else 0), m))
            else:
                tracker.apply(m)


if __name__ == "__main__":
    a = argparse.ArgumentParser()
    a.add_argument("--minutes", type=float, default=120)
    a.add_argument("--gain", type=float, default=1.0)
    a.add_argument("--host", default="192.168.2.1")
    a.add_argument("--port", type=int, default=5577)
    a = a.parse_args()
    mouse = Mouse()
    try:
        run(mouse, a.host, a.port, a.minutes * 60, a.gain)
    except KeyboardInterrupt:
        pass
    finally:
        mouse.close()

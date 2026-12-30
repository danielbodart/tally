"""Runs zig-out/bin/tally-remote in qemu-arm with recorded touches and keys, and saves the last screen: emulate.py QEMU OUT.png tap|scroll|key|hold|sleep|usb|alarm|glitch|menu|info|swipe|alloff|skip|pad [ms]
It also reads the infrared pattern back into codes."""
import os, struct, subprocess, sys, tempfile, threading, zlib
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import trackpad

ev = lambda t, c, v: struct.pack("<iiHHi", 0, 0, t, c, v)
qemu, png_out, what = sys.argv[1:4]
ms = sys.argv[4] if len(sys.argv) > 4 else "5000"
at = lambda px, py: ev(3, 0, px * 783 // 240 + 2) + ev(3, 1, py * 1010 // 320 + 2)
touch, keys, pipes = b"", b"", []
if what == "tap":
    touch = at(180, 60) + ev(3, 24, 50) + ev(0, 0, 0) + ev(3, 24, 0) + ev(0, 0, 0)
if what == "scroll":
    touch = at(100, 300) + ev(3, 24, 50) + ev(0, 0, 0)
    for y in range(300, 80, -20):
        touch += at(100, y) + ev(0, 0, 0)
    touch += ev(3, 24, 0) + ev(0, 0, 0)
if what == "swipe":  # to the left: the next page
    touch = at(200, 100) + ev(3, 24, 50) + ev(0, 0, 0)
    for x in range(180, 60, -20):
        touch += at(x, 100) + ev(0, 0, 0)
    touch += ev(3, 24, 0) + ev(0, 0, 0)
if what == "key":
    for k in (412, 207, 103, 352, 158, 128, 115):
        keys += ev(1, k, 1) + ev(0, 0, 0) + ev(1, k, 0) + ev(0, 0, 0)
if what == "menu":
    keys = ev(1, 139, 1) + ev(0, 0, 0) + ev(1, 139, 0) + ev(0, 0, 0)
if what == "hold":
    keys = ev(1, 108, 1) + ev(0, 0, 0)


def codes(data):
    """The codes in a pattern of 36 kHz frames"""
    bits = "".join(f"{b:08b}" for b in data)
    n = next((n for n in range(18, 34, 2) if bits.find("1", bits.find("1" * 3 + "0") + 12) - bits.find("1") == n), 0)
    if not n:
        return "?"
    cyc = [int("1" in bits[i:i + n]) for i in range(0, len(bits) - n, n)]
    out, i = [], 0
    while i < len(cyc):
        if not cyc[i]:
            i += 1
            continue
        half = lambda k: cyc[min(i + int((8 + k + .5) * 444 * 36 / 1000), len(cyc) - 1)]
        out.append(f"{int(''.join(str(half(12 + 2 * b)) for b in range(28)), 2):07x}")
        i += int(80 * 444 * 36 / 1000)
    return " ".join(out)
with tempfile.TemporaryDirectory() as d:
    p = lambda n: os.path.join(d, n)
    open(p("fb"), "wb").write(bytes(240 * 320 * 2 * 3))
    open(p("keys"), "wb").write(keys)
    open(p("touch"), "wb").write(touch)
    open(p("ir"), "wb").close()
    for f, v in {"sys/bus/i2c/devices/1-0048/tps6507x-juniper/powersource": "battery" if what in ("sleep", "alarm") else "usb",
                 "sys/bus/i2c/devices/1-0048/tps6507x-juniper/vbat": "3.84 0x0290", "sys/power/state": "", "dev/drv2605": "",
                 "sys/bus/i2c/devices/1-0019/xyz": "160 364 -1000", "proc/uptime": "53463.37 52477.74", "proc/version": "Linux version 6.18.33 (x)",
                 "proc/meminfo": "MemTotal: 61000 kB\nMemAvailable: 44032 kB", "mnt/data/x": "",
                 "sys/bus/i2c/devices/1-0034/time": "1000", "sys/bus/i2c/devices/1-0034/wakeup_event": "alarm" if what == "alarm" else "key"}.items():
        os.makedirs(os.path.dirname(p("root/" + f)), exist_ok=True)
        open(p("root/" + f), "w").write(v + ("\n" if v else ""))
    if what in ("sleep", "usb", "alarm", "glitch", "info", "alloff", "skip", "pad"):  # inputs that stay open and silent
        for n in ("keys", "touch"):
            os.remove(p(n)); os.mkfifo(p(n))
            pipes.append(os.open(p(n), os.O_RDWR))
    if what == "info":  # Menu goes down, and up again after 2 seconds
        for after, v in ((0.5, 1), (2.5, 0)):
            threading.Timer(after, lambda v=v: os.write(pipes[0], ev(1, 139, v) + ev(0, 0, 0))).start()
    if what == "alloff":  # a hold on All off, then a key with no source
        for after, n, b in ((0.5, 1, at(180, 180) + ev(3, 24, 50) + ev(0, 0, 0)), (2.0, 1, ev(3, 24, 0) + ev(0, 0, 0)), (2.3, 0, ev(1, 103, 1) + ev(0, 0, 0))):
            threading.Timer(after, lambda n=n, b=b: os.write(pipes[n], b)).start()
    if what == "skip":  # Blu-ray, its page, then Forward short and Rewind held
        k = lambda c, v: ev(1, c, v) + ev(0, 0, 0)
        up = ev(3, 24, 0) + ev(0, 0, 0)
        for after, n, b in ((0.3, 1, at(60, 180) + ev(3, 24, 50) + ev(0, 0, 0)), (0.4, 1, up), (3.80, 1, at(200, 100) + ev(3, 24, 50) + ev(0, 0, 0)),
                            (3.90, 1, at(130, 100) + ev(0, 0, 0)), (4.00, 1, at(40, 100) + ev(0, 0, 0)), (4.10, 1, up),
                            (4.60, 0, k(159, 1)), (4.75, 0, k(159, 0)), (4.90, 0, k(168, 1)), (5.80, 0, k(168, 0))):
            threading.Timer(after, lambda n=n, b=b: os.write(pipes[n], b)).start()
    port = 20000 + os.getpid() % 20000
    mouse = type("FakeMouse", (), {"seen": [], "emit": lambda m, e: m.seen.append(e)})()
    if what == "pad":
        trackpad.pace = lambda *a: 1
    if what == "pad":  # PC opens it, then a slide, a tap, OK, Down and Exit
        put = lambda n, b: (lambda: os.write(pipes[n], b))
        press = lambda k: ev(1, k, 1) + ev(0, 0, 0)
        lift = lambda k: ev(1, k, 0) + ev(0, 0, 0)
        up = ev(3, 24, 0) + ev(0, 0, 0)
        on = ev(3, 24, 50) + ev(0, 0, 0)
        raw = lambda a, b: ev(3, 0, a) + ev(3, 1, b)
        plan = [(1.0, put(1, at(180, 280) + on)), (1.1, put(1, up)), (1.5, put(1, raw(200, 200) + on))]
        plan += [(1.6 + n * .02, put(1, raw(200 + 20 * n, 200 + 10 * n) + ev(0, 0, 0))) for n in range(1, 12)]
        plan += [(2.0, put(1, up)), (2.2, put(1, raw(400, 400) + on)), (2.3, put(1, up)), (2.5, put(0, press(352))), (2.6, put(0, lift(352))),
                 (2.7, put(0, press(108))), (2.8, put(0, lift(108))), (3.0, put(0, press(400))), (3.1, put(1, on)), (3.75, put(1, up))]
        for i, (after, f) in enumerate(plan):  # the PC needs 3 s to be live, and the page then slides in
            threading.Timer(after + (3.8 if i > 1 else 0), f).start()
        threading.Thread(target=trackpad.run, args=(mouse, "127.0.0.1", port, 8.1, 1), daemon=True).start()
    exe = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "zig-out", "bin", "tally-remote")
    if what == "glitch":  # "battery" for 3 seconds while the cable is in
        src = p("root/sys/bus/i2c/devices/1-0048/tps6507x-juniper/powersource")
        for after, v in ((3, "battery"), (6, "usb")):
            threading.Timer(after, lambda v=v: open(src, "w").write(v + "\n")).start()
    r = subprocess.run([qemu, "-cpu", "arm926", "-r", "2.6.37", exe, ms, p("fb"), p("keys"), p("touch"), p("ir"), "30000" if what in ("info", "alloff", "skip", "pad") else "300", p("root"), str(port)], capture_output=True, text=True, timeout=40)
    print(r.stdout + r.stderr, "exit", r.returncode)
    print("sleep requests:", open(p("root/sys/power/state")).read().split())
    print("vibration:", open(p("root/dev/drv2605"), "rb").read().hex(" "))
    if what == "pad":
        moves = [e for s in mouse.seen for e in s if e[0] == 2]
        print("moved", *(sum(v for _, c, v in moves if c == a) for a in (0, 1)), "wheel", sum(v for _, c, v in moves if c == 8), "buttons", [e[1:] for s in mouse.seen for e in s if e[0] == 1])
    print("infrared:", codes(open(p("ir"), "rb").read()))
    fb = open(p("fb"), "rb").read()[:153600]
rows = b"".join(b"\0" + b"".join(bytes(((v >> 11) * 255 // 31, (v >> 5 & 63) * 255 // 63, (v & 31) * 255 // 31)) for v in struct.unpack("<240H", fb[y * 480:y * 480 + 480])) for y in range(320))
c = lambda t, q: struct.pack(">I", len(q)) + t + q + struct.pack(">I", zlib.crc32(t + q))
open(png_out, "wb").write(b"\x89PNG\r\n\x1a\n" + c(b"IHDR", struct.pack(">IIBBBBB", 240, 320, 8, 2, 0, 0, 0)) + c(b"IDAT", zlib.compress(rows)) + c(b"IEND", b""))

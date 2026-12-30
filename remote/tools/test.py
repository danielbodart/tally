"""Runs each simulated case of tools/emulate.py at the same time, and checks what the program did: test.py QEMU [OUT_DIR]
OUT_DIR gets the last screen of each case as a PNG file."""
import os, re, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor

# case: how long it runs in ms, then the patterns that its output must have. "!" is a pattern that must not come.
CASES = {
    "tap": (4000, r"tap at 180,60 on sources", r"Google TV is live", r"vibration: 03 1e 00 03 14 00\n", r"display off"),
    "scroll": (4000, "!tap ", "!page ", r"speed: "),
    "key": (4000, r"key 207 Play: queued", r"key 128 Stop: no Sky code", r"infrared: 0081683 0081683 0081683 008163e 008163e 008163e"),
    "hold": (4000, r"key 108 Down", r"infrared: 0081659 0081659 0081659 0081659"),
    "sleep": (16000, r"sleep requests: \['mem'\]", r"woken by key", r"deep sleep: end[^\n]*\ndisplay on"),
    "usb": (14000, r"display off", r"sleep requests: \[\]"),
    "alarm": (16000, r"woken by alarm", "!display on"),
    "glitch": (20000, r"power: battery\npower: external", r"sleep requests: \[\]"),
    "menu": (4000, r"infrared: 008162c 008162c 008162c", "!info screen"),
    "info": (4000, r"info screen on", r"infrared: \?", r"vibration: 03 28 00\n"),
    "swipe": (4000, r"page controls", "!tap "),
    "alloff": (4000, r"all off", r"key 103 Up: no function for nothing", r"infrared: \?", "!tap "),
    "skip": (5400, r"Blu-ray is live", r"page controls", r"key 159 short: Next\nkey 168 held: Rewind", "!Previous"),
    "pad": (6600, r"PC is live", r"moved 180 90 wheel -1 buttons \[\(272, 1\), \(272, 0\), \(272, 1\), \(272, 0\), \(273, 1\), \(273, 0\)\]"),
}


def run(case, qemu, out):
    ms, *want = CASES[case]
    here = os.path.dirname(os.path.abspath(__file__))
    r = subprocess.run([sys.executable, os.path.join(here, "emulate.py"), qemu, os.path.join(out, case + ".png"), case, str(ms)], capture_output=True, text=True)
    text = r.stdout + r.stderr
    bad = [w for w in [r"exit 0\n", "!crash", *want] if bool(re.search(w.lstrip("!"), text)) == w.startswith("!")]
    return case, bad + ([f"emulate.py ended with {r.returncode}"] if r.returncode else []), text


if __name__ == "__main__":
    qemu = sys.argv[1]
    with tempfile.TemporaryDirectory() as tmp, ThreadPoolExecutor(len(CASES)) as pool:
        out = sys.argv[2] if len(sys.argv) > 2 else tmp
        os.makedirs(out, exist_ok=True)
        results = list(pool.map(lambda c: run(c, qemu, out), CASES))
    for case, bad, text in results:
        print("FAIL" if bad else "ok  ", case)
        for w in bad:
            print("     wrong:", w)
        if bad:
            print(text)
    sys.exit(any(bad for _, bad, _ in results))

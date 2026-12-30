"""Runs each simulated case of tools/emulate.py at the same time: test.py QEMU [OUT_DIR]
OUT_DIR gets the screens of the cases as PNG files."""
import os, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor
import emulate


def run(case, qemu, out):
    r = subprocess.run([sys.executable, emulate.__file__, qemu, out, case], capture_output=True, text=True)
    return case, r.returncode, r.stdout + r.stderr


if __name__ == "__main__":
    qemu = sys.argv[1]
    cases = [c.__name__ for c in emulate.CASES]
    with tempfile.TemporaryDirectory() as tmp, ThreadPoolExecutor(len(cases)) as pool:
        out = sys.argv[2] if len(sys.argv) > 2 else tmp
        os.makedirs(out, exist_ok=True)
        results = list(pool.map(lambda c: run(c, qemu, out), cases))
    for case, bad, text in results:
        print("FAIL" if bad else "ok  ", case)
        if bad:
            print(text)
    sys.exit(any(bad for _, bad, _ in results))

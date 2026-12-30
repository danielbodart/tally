"""Runs the simulated cases of tools/emulate.py, all at the same time, and beside them those of tools/starter.py,
four at a time, because the first ones need the processor: test.py QEMU [OUT_DIR]
OUT_DIR gets the screens of the cases as PNG files."""
import os, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor
import emulate, starter


def run(tool, case, qemu, out):
    r = subprocess.run([sys.executable, tool.__file__, qemu, out, case], capture_output=True, text=True)
    return f"{case} ({os.path.basename(tool.__file__)})", r.returncode, r.stdout + r.stderr


if __name__ == "__main__":
    qemu = sys.argv[1]
    with tempfile.TemporaryDirectory() as tmp, ThreadPoolExecutor(len(emulate.CASES)) as many, ThreadPoolExecutor(4) as few:
        out = sys.argv[2] if len(sys.argv) > 2 else tmp
        os.makedirs(out, exist_ok=True)
        results = [pool.submit(run, tool, c.__name__, qemu, out) for tool, pool in ((emulate, many), (starter, few)) for c in tool.CASES]
        results = [r.result() for r in results]
    for case, bad, text in results:
        print("FAIL" if bad else "ok  ", case)
        if bad:
            print(text)
    sys.exit(any(bad for _, bad, _ in results))

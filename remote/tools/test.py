"""Runs the simulated cases of tools/emulate.py, four for each processor, because they mostly wait, and beside them those
of tools/update.py and tools/starter.py, eight at a time: test.py QEMU [OUT_DIR]
OUT_DIR gets the screens of the cases as PNG files."""
import os, subprocess, sys, tempfile
from concurrent.futures import ThreadPoolExecutor
import emulate, starter, update


def run(tool, case, qemu, out):
    r = subprocess.run([sys.executable, tool.__file__, qemu, out, case], capture_output=True, text=True)
    return f"{case} ({os.path.basename(tool.__file__)})", r.returncode, r.stdout + r.stderr


if __name__ == "__main__":
    qemu = sys.argv[1]
    with tempfile.TemporaryDirectory() as tmp, ThreadPoolExecutor(4 * len(os.sched_getaffinity(0))) as many, ThreadPoolExecutor(8) as few:
        out = sys.argv[2] if len(sys.argv) > 2 else tmp
        os.makedirs(out, exist_ok=True)
        os.environ["TALLY_BUILT"] = tmp
        for package in ("", "internal/radio/airsim"):
            emulate.built(package)  # it needs the processor, and some cases are in a hurry
        tallies = os.path.join(tmp, "tallies")
        os.makedirs(tallies)
        update.build(tallies)
        results = [pool.submit(run, tool, c.__name__, qemu, tallies if tool is update else out) for tool, pool in ((emulate, many), (update, few), (starter, few)) for c in tool.CASES]
        results = [r.result() for r in results]
    for case, bad, text in results:
        print("FAIL" if bad else "ok  ", case)
        if bad:
            print(text)
    sys.exit(any(bad for _, bad, _ in results))

import { describe, expect, test } from "bun:test";
import { childEnv, show } from "../src/exec.ts";
import { debounce, isAudioEvent } from "../src/triggers.ts";

describe("audio events", () => {
  test("devices and defaults count, streams do not", () => {
    expect(isAudioEvent("Event 'change' on sink #56")).toBe(true);
    expect(isAudioEvent("Event 'change' on source #57")).toBe(true);
    expect(isAudioEvent("Event 'change' on server #-1")).toBe(true);
    expect(isAudioEvent("Event 'new' on card #3")).toBe(true);
    expect(isAudioEvent("Event 'change' on sink-input #120")).toBe(false);
    expect(isAudioEvent("Event 'new' on source-output #9")).toBe(false);
    expect(isAudioEvent("Event 'change' on client #4")).toBe(false);
  });

  test("a burst makes one call", async () => {
    let calls = 0;
    const d = debounce(() => calls++, 20);
    d();
    d();
    d();
    await Bun.sleep(40);
    expect(calls).toBe(1);
  });
});

describe("commands", () => {
  test("children do not get the wrapper's library path", () => {
    expect(childEnv({ LD_LIBRARY_PATH: "/a:/nix/udev:/b", TALLY_LIBRARY_PATH: "/nix/udev", HOME: "/h" })).toEqual({
      LD_LIBRARY_PATH: "/a:/b",
      HOME: "/h",
    });
    expect(childEnv({ LD_LIBRARY_PATH: "/nix/udev", TALLY_LIBRARY_PATH: "/nix/udev" })).toEqual({});
    expect(childEnv({ LD_LIBRARY_PATH: "/x" })).toEqual({ LD_LIBRARY_PATH: "/x" });
  });
  test("show quotes what needs it", () => {
    expect(show(["audio-switch", "Arctis Nova 3X"])).toBe("audio-switch 'Arctis Nova 3X'");
  });
});

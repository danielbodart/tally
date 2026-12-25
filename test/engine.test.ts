import { describe, expect, test } from "bun:test";
import type { FtbState } from "../src/atem.ts";
import { parseConfig, type Trigger } from "../src/config.ts";
import type { Surface } from "../src/deck.ts";
import { Engine, type FadeToBlack } from "../src/engine.ts";
import type { Result } from "../src/exec.ts";

class FakeSurface implements Surface {
  keys: string[] = [];
  panels: string[] = [];
  drawKey(i: number, svg: string) {
    this.keys[i] = svg;
  }
  drawPanel(i: number, svg: string) {
    this.panels[i] = svg;
  }
}

class FakeTriggers {
  listeners: [Trigger, () => void][] = [];
  on(t: Trigger, l: () => void) {
    this.listeners.push([t, l]);
  }
  fire(kind: string) {
    for (const [t, l] of this.listeners) if (t.kind === kind) l();
  }
}

function runner(outputs: Record<string, () => Partial<Result>>) {
  const calls: string[] = [];
  const run = async (argv: string[]): Promise<Result> => {
    const cmd = argv.join(" ");
    calls.push(cmd);
    const o = outputs[cmd]?.() ?? { code: 127, stderr: "not found" };
    return { code: 0, stdout: "", stderr: "", ...o };
  };
  return { run, calls };
}

const settle = () => Bun.sleep(5);

describe("Engine", () => {
  test("keys show their status and run it again after a press and on a trigger", async () => {
    let current = "Headset";
    const r = runner({
      "audio-switch --current": () => ({ stdout: `${current}\n` }),
      "audio-switch Speakers": () => {
        current = "Speakers";
        return {};
      },
    });
    const config = parseConfig({
      keys: [
        {
          label: "Speakers",
          press: ["audio-switch", "Speakers"],
          status: ["audio-switch", "--current"],
          states: { Speakers: { sub: "Active", tone: "active" }, default: { sub: "Ready" } },
          refresh: ["audio"],
        },
      ],
    });
    const s = new FakeSurface();
    const t = new FakeTriggers();
    const e = new Engine(config, s, r.run, t);
    e.start();
    await settle();
    expect(s.keys[0]).toContain("READY");
    expect(s.keys[1]).toBeDefined();
    e.keyDown(0);
    await settle();
    expect(r.calls).toEqual(["audio-switch --current", "audio-switch Speakers", "audio-switch --current"]);
    expect(s.keys[0]).toContain("ACTIVE");
    current = "Headset";
    t.fire("audio");
    await settle();
    expect(s.keys[0]).toContain("READY");
    await e.stop();
  });

  test("a failed press shows the warning, then the face again", async () => {
    const r = runner({ "playerctl next": () => ({ code: 1, stderr: "No players found" }) });
    const s = new FakeSurface();
    const e = new Engine(parseConfig({ keys: [{ label: "Next", press: ["playerctl", "next"] }] }), s, r.run, new FakeTriggers());
    e.start();
    e.keyDown(0);
    await settle();
    expect(s.keys[0]).toContain("FAILED");
    await Bun.sleep(1600);
    expect(s.keys[0]).not.toContain("FAILED");
    await e.stop();
  });

  test("dial ticks are coalesced and the panel shows the command's own output", async () => {
    let release!: () => void;
    let volume = 16;
    const r = runner({});
    const run = async (argv: string[]): Promise<Result> => {
      r.calls.push(argv.join(" "));
      if (argv[2] === "up") {
        await new Promise<void>((res) => (release = res));
        volume += Number(argv[3]);
      }
      return { code: 0, stdout: `live ${volume}\n`, stderr: "" };
    };
    const config = parseConfig({
      dials: [
        {
          turn: ["deck-audio", "sink", "{direction}", "{step}"],
          step: 2,
          status: ["deck-audio", "sink", "status"],
          panel: { kind: "level", label: "Volume" },
        },
      ],
    });
    const s = new FakeSurface();
    const e = new Engine(config, s, run, new FakeTriggers());
    e.start();
    await settle();
    expect(s.panels[0]).toContain(">16%<");
    e.dialTurn(0, 1);
    e.dialTurn(0, 1);
    e.dialTurn(0, 2);
    release();
    await settle();
    release();
    await settle();
    expect(r.calls).toEqual(["deck-audio sink status", "deck-audio sink up 2", "deck-audio sink up 6"]);
    expect(s.panels[0]).toContain(">24%<");
    await e.stop();
  });

  test("a command that prints nothing makes the dial ask its status", async () => {
    const r = runner({
      "playerctl position 5+": () => ({}),
      now: () => ({ stdout: "Playing\tspotify\t\tSong\tBand\t1000000\t10000000\n" }),
    });
    const config = parseConfig({
      dials: [
        null,
        null,
        null,
        {
          turn: ["playerctl", "position", "{step}{direction}"],
          directions: { left: "-", right: "+" },
          step: 5,
          status: ["now"],
          panel: { kind: "now-playing" },
        },
      ],
    });
    const s = new FakeSurface();
    const e = new Engine(config, s, r.run, new FakeTriggers());
    e.start();
    await settle();
    e.dialTurn(3, 1);
    await settle();
    expect(r.calls).toEqual(["now", "playerctl position 5+", "now"]);
    expect(s.panels[3]).toContain("SPOTIFY");
    expect(s.panels[3]).toContain(">Song<");
    await e.stop();
  });

  test("the ATEM key follows the switcher, and an offline press warns", async () => {
    let state: FtbState = "offline";
    let notify = () => {};
    const atem: FadeToBlack = {
      get state() {
        return state;
      },
      start() {},
      async toggle() {
        if (state === "offline") throw new Error("offline");
        state = state === "live" ? "black" : "live";
        notify();
      },
      async stop() {},
    };
    const s = new FakeSurface();
    const e = new Engine(
      parseConfig({ keys: [{ kind: "atem-fade-to-black", host: "10.0.0.227" }] }),
      s,
      runner({}).run,
      new FakeTriggers(),
      (_h, onChange) => {
        notify = onChange;
        return atem;
      },
    );
    e.start();
    expect(s.keys[0]).toContain("OFFLINE");
    e.keyDown(0);
    await settle();
    expect(s.keys[0]).toContain("FAILED");
    state = "live";
    notify();
    await Bun.sleep(1600);
    expect(s.keys[0]).toContain(">LIVE<");
    e.keyDown(0);
    await settle();
    expect(s.keys[0]).toContain(">BLACK<");
    expect(s.keys[0]).toContain("#D61F26");
    await e.stop();
  });
});

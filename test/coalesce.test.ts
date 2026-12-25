import { describe, expect, test } from "bun:test";
import { Serial, TickCoalescer, turnArgv } from "../src/coalesce.ts";

function gate() {
  let open!: () => void;
  const p = new Promise<void>((r) => (open = r));
  return { p, open };
}

describe("TickCoalescer", () => {
  test("sends at once when idle, then the sum of the ticks that came while it ran", async () => {
    const sent: number[] = [];
    const gates: ReturnType<typeof gate>[] = [];
    const c = new TickCoalescer(async (t) => {
      sent.push(t);
      const g = gate();
      gates.push(g);
      await g.p;
    });
    c.add(1);
    expect(sent).toEqual([1]);
    c.add(1);
    c.add(1);
    c.add(-1);
    c.add(2);
    expect(sent).toEqual([1]);
    gates[0]!.open();
    await Bun.sleep(0);
    expect(sent).toEqual([1, 3]);
    gates[1]!.open();
    await Bun.sleep(0);
    expect(sent).toEqual([1, 3]);
  });

  test("ticks that cancel out send nothing", async () => {
    const sent: number[] = [];
    let release!: () => void;
    const c = new TickCoalescer(async (t) => {
      sent.push(t);
      await new Promise<void>((r) => (release = r));
    });
    c.add(-1);
    c.add(2);
    c.add(-2);
    release();
    await Bun.sleep(0);
    expect(sent).toEqual([-1]);
  });

  test("a failing send does not stop it", async () => {
    const sent: number[] = [];
    const c = new TickCoalescer(async (t) => {
      sent.push(t);
      throw new Error("no");
    });
    c.add(1);
    await Bun.sleep(0);
    c.add(1);
    await Bun.sleep(0);
    expect(sent).toEqual([1, 1]);
  });
});

describe("Serial", () => {
  test("a run asked for while one runs makes one more, not many", async () => {
    let runs = 0;
    let release!: () => void;
    const s = new Serial(async () => {
      runs++;
      await new Promise<void>((r) => (release = r));
    });
    s.run();
    s.run();
    s.run();
    release();
    await Bun.sleep(0);
    expect(runs).toBe(2);
    release();
    await Bun.sleep(0);
    expect(runs).toBe(2);
  });
});

describe("turnArgv", () => {
  test("direction words by sign, step × ticks", () => {
    const t = ["deck-audio", "sink", "{direction}", "{step}"];
    expect(turnArgv(t, { left: "down", right: "up" }, 2, 3)).toEqual(["deck-audio", "sink", "up", "6"]);
    expect(turnArgv(t, { left: "down", right: "up" }, 2, -1)).toEqual(["deck-audio", "sink", "down", "2"]);
  });
  test("both in one argument", () => {
    expect(turnArgv(["playerctl", "position", "{step}{direction}"], { left: "-", right: "+" }, 5, -2)).toEqual([
      "playerctl",
      "position",
      "10-",
    ]);
  });
});

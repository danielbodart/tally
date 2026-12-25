import { describe, expect, test } from "bun:test";
import { ConfigError, loadConfig, parseConfig } from "../src/config.ts";

describe("parseConfig", () => {
  test("Dan's layout parses", async () => {
    const c = await loadConfig(`${import.meta.dir}/../examples/dan-desktop.json`);
    expect(c.keyArea).toEqual({ inset: 3, x: -3, y: -3 });
    expect(c.keys).toHaveLength(8);
    expect(c.dials).toHaveLength(4);
    expect(c.keys[7]).toMatchObject({ kind: "atem-fade-to-black", host: "10.0.0.227" });
    expect(c.keys[5]).toMatchObject({ kind: "media", art: true, artOverlay: 0.55, status: "media", refresh: [{ kind: "player" }] });
    expect(c.dials[2]?.directions).toEqual({ left: "voices", right: "music" });
    expect(c.dials[3]?.status).toBe("media");
    expect(c.dials[3]?.panel.kind).toBe("now-playing");
  });

  test("defaults: brightness, empty keys and dials, dial words and step", () => {
    const c = parseConfig({ dials: [{ turn: ["x", "{direction}"] }] });
    expect(c.brightness).toBe(70);
    expect(c.keys).toEqual(Array(8).fill(null));
    expect(c.dials[0]).toMatchObject({ directions: { left: "down", right: "up" }, step: 1, panel: { kind: "blank" } });
    expect(c.dials.slice(1)).toEqual([null, null, null]);
  });

  test("triggers", () => {
    const c = parseConfig({ keys: [{ status: ["s"], refresh: ["audio", "player", { interval: 30 }, { follow: ["f"] }] }] });
    const k = c.keys[0];
    expect(k?.kind === "command" && k.refresh).toEqual([
      { kind: "audio" },
      { kind: "player" },
      { kind: "interval", seconds: 30 },
      { kind: "follow", argv: ["f"] },
    ]);
  });

  test("now-playing hosts add to the defaults", () => {
    const c = parseConfig({ dials: [{ panel: { kind: "now-playing", hosts: { "Example.org": "Example" } } }] });
    const p = c.dials[0]?.panel;
    expect(p?.kind === "now-playing" && p.hosts["example.org"]).toBe("Example");
    expect(p?.kind === "now-playing" && p.hosts["youtube.com"]).toBe("YouTube");
  });

  const bad: [string, unknown, string][] = [
    ["unknown field", { keys: [{ pres: ["x"] }] }, "config.keys[0].pres: unknown field"],
    ["too many keys", { keys: Array(9).fill(null) }, "config.keys: has 9 entries"],
    ["argv not a list", { keys: [{ press: "playerctl next" }] }, "config.keys[0].press: must be a non-empty list"],
    ["unknown icon", { keys: [{ icon: "rocket" }] }, 'config.keys[0].icon: unknown icon "rocket"'],
    ["unknown tone", { keys: [{ status: ["s"], states: { a: { tone: "blue" } } }] }, 'config.keys[0].states.a.tone: unknown tone "blue"'],
    ["states without status", { keys: [{ states: { a: {} } }] }, "config.keys[0].states: needs a status command"],
    ["bad trigger", { keys: [{ status: ["s"], refresh: ["sometimes"] }] }, "config.keys[0].refresh[0]: must be"],
    ["brightness", { brightness: 150 }, "config.brightness: must be from 0 to 100"],
    ["panel kind", { dials: [{ panel: { kind: "pie" } }] }, "config.dials[0].panel.kind"],
    ["colour", { dials: [{ panel: { kind: "level", label: "V", color: "green" } }] }, "config.dials[0].panel.color"],
    ["atem host", { keys: [{ kind: "atem-fade-to-black" }] }, "config.keys[0].host: must be a string"],
  ];
  for (const [name, input, message] of bad) {
    test(`refuses: ${name}`, () => {
      expect(() => parseConfig(input)).toThrow(ConfigError);
      expect(() => parseConfig(input)).toThrow(message);
    });
  }
});

import { describe, expect, test } from "bun:test";
import { textWidth } from "../src/render/fonts.ts";
import { fitLabel, keySvg } from "../src/render/key.ts";
import { balance, ellipsize, panelSvg } from "../src/render/panel.ts";
import { rasterize } from "../src/render/raster.ts";

function pixel(img: { width: number; rgba: Uint8Array }, x: number, y: number): string {
  const i = (y * img.width + x) * 4;
  return `#${[0, 1, 2].map((c) => img.rgba[i + c]!.toString(16).padStart(2, "0")).join("")}`.toUpperCase();
}

describe("balance", () => {
  test("the marker goes toward the louder side", () => {
    expect(balance(-30)).toEqual({ left: 70, right: 100, marker: 0.65 });
    expect(balance(30)).toEqual({ left: 100, right: 70, marker: 0.35 });
    expect(balance(0)).toEqual({ left: 100, right: 100, marker: 0.5 });
    expect(balance(-100)).toEqual({ left: 0, right: 100, marker: 1 });
    expect(balance(500).marker).toBe(0);
  });
});

describe("keys", () => {
  test("SVG of the active Speakers key", () => {
    expect(keySvg({ icon: "speaker", label: "Speakers", sub: "Active", tone: "active" })).toMatchSnapshot();
  });

  test("the tone's colours reach the pixels", () => {
    const active = rasterize(keySvg({ icon: "speaker", label: "Speakers", sub: "Active", tone: "active" }));
    expect(active.width).toBe(120);
    expect(pixel(active, 10, 110)).toBe("#2BD46A");
    // Outside the rounded corner.
    expect(pixel(active, 0, 0)).toBe("#000000");
    const alert = rasterize(keySvg({ icon: "mic-off", label: "Mic", sub: "Muted", tone: "alert" }));
    expect(pixel(alert, 10, 110)).toBe("#D61F26");
  });

  test("text is drawn: the label's row has its colour", () => {
    const img = rasterize(keySvg({ label: "NEXT", tone: "idle" }));
    let lit = 0;
    for (let x = 0; x < 120; x++) if (pixel(img, x, 60) === "#F4F4F5") lit++;
    expect(lit).toBeGreaterThan(3);
  });

  test("long labels wrap to two lines that fit", () => {
    const max = 104;
    expect(fitLabel("FADE TO BLACK", max).lines).toEqual(["FADE TO BLACK"]);
    const f = fitLabel("THE QUICK BROWN FOX JUMPS", max);
    expect(f.lines).toHaveLength(2);
    for (const l of f.lines) expect(textWidth(l, f.size, 600, 0.04)).toBeLessThanOrEqual(max);
  });

  test("labels are upper case and escaped", () => {
    expect(keySvg({ label: "R&B <live>", tone: "idle" })).toContain("R&#38;B &#60;LIVE&#62;");
  });
});

describe("panels", () => {
  test("SVG of each kind", () => {
    expect(panelSvg({ kind: "level", label: "Volume", value: 16 })).toMatchSnapshot();
    expect(panelSvg({ kind: "level", label: "Mic", value: 100, badge: true, muted: true })).toMatchSnapshot();
    expect(panelSvg({ kind: "balance", left: "Music", right: "Voices", position: -30 })).toMatchSnapshot();
    expect(
      panelSvg(
        { kind: "now-playing", track: { status: "paused", source: "YouTube", title: "A title", artist: "An artist", progress: 0.5 } },
        true,
      ),
    ).toMatchSnapshot();
  });

  test("the level bar fills to the value", () => {
    const img = rasterize(panelSvg({ kind: "level", label: "Volume", value: 50 }));
    expect(img.width).toBe(200);
    expect(img.height).toBe(100);
    const y = 100 - 14 - 3;
    expect(pixel(img, 18 + 40, y)).toBe("#2BD46A");
    expect(pixel(img, 18 + 120, y)).toBe("#26282C");
    expect(pixel(img, 199, 50)).toBe("#1E1F22");
  });

  test("muted turns the bar red", () => {
    const img = rasterize(panelSvg({ kind: "level", label: "Volume", value: 50, muted: true }));
    expect(pixel(img, 18 + 20, 100 - 14 - 3)).toBe("#D61F26");
  });

  test("balance fill runs from the centre to the marker in the louder side's colour", () => {
    // -30: the left side (music) is lowered; the marker is at 65 %, right of centre.
    const img = rasterize(panelSvg({ kind: "balance", left: "Music", right: "Voices", position: -30 }));
    const y = 100 - 14 - 3;
    const at = (f: number) => Math.round(18 + 164 * f);
    expect(pixel(img, at(0.56), y)).toBe("#FFB000");
    expect(pixel(img, at(0.4), y)).toBe("#26282C");
    expect(pixel(img, at(0.65), y)).toBe("#F4F4F5");
  });

  test("ellipsis", () => {
    expect(ellipsize("Short", 19, 700, 168)).toBe("Short");
    const cut = ellipsize("Everything In Its Right Place (Remastered 2021)", 19, 700, 168);
    expect(cut.endsWith("…")).toBe(true);
    expect(textWidth(cut, 19, 700)).toBeLessThanOrEqual(168);
  });
});

describe("the -off icons", () => {
  test("each -off icon is its icon with the same strike from top left to bottom right", async () => {
    const { ICONS } = await import("../src/render/icons.ts");
    for (const name of ["speaker", "headset", "mic"]) {
      const off = ICONS[`${name}-off`];
      expect(off?.d.startsWith(ICONS[name]!.d)).toBe(true);
      expect(off?.d.endsWith("M3 3l18 18")).toBe(true);
    }
  });
  test("they draw on the alert key", () => {
    const img = rasterize(keySvg({ icon: "speaker-off", label: "Speakers", sub: "Muted", tone: "alert" }, 114));
    expect(img.width).toBe(114);
    let white = 0;
    for (let x = 0; x < 114; x++) if (pixel(img, x, 30) === "#FFFFFF") white++;
    expect(white).toBeGreaterThan(2);
  });
});

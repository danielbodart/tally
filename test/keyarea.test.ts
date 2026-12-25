import { describe, expect, test } from "bun:test";
import { calibrationImage, keyAreaJson, turnArea } from "../src/calibrate.ts";
import { ConfigError, parseConfig, parseKeyArea } from "../src/config.ts";
import { FULL_AREA, facePosition, faceSize, keyImage, keySvg } from "../src/render/key.ts";
import { rasterize } from "../src/render/raster.ts";

const dan = { inset: 3, x: -3, y: 0 };

function at(img: { width: number; rgba: Uint8Array }, x: number, y: number): string {
  const i = (y * img.width + x) * 4;
  return `#${[0, 1, 2].map((c) => img.rgba[i + c]!.toString(16).padStart(2, "0")).join("")}`.toUpperCase();
}

describe("key area maths", () => {
  test("the face is the key less the inset on each side, placed at inset + offset", () => {
    expect(faceSize(dan)).toBe(114);
    expect(facePosition(dan)).toEqual({ x: 0, y: 3 });
    expect(faceSize(FULL_AREA)).toBe(120);
    expect(facePosition({ inset: 5, x: 2, y: -5 })).toEqual({ x: 7, y: 0 });
  });

  test("the face is laid out at its own size, not cropped", () => {
    expect(keySvg({ label: "Next", tone: "idle" }, 114)).toStartWith('<svg xmlns="http://www.w3.org/2000/svg" width="114" height="114"');
  });

  test("no area: the image is the face, unchanged", () => {
    const face = { icon: "next", label: "Next", tone: "idle" as const };
    expect(keyImage(face)).toBe(keySvg(face));
  });

  test("Dan's area: the face fills x 0..113, y 3..116; the rest is black", () => {
    const img = rasterize(keyImage({ label: "Speakers", sub: "Active", tone: "active" }, dan));
    expect(img.width).toBe(120);
    expect(img.height).toBe(120);
    const green = "#2BD46A";
    expect(at(img, 0, 60)).toBe(green);
    expect(at(img, 113, 60)).toBe(green);
    expect(at(img, 114, 60)).toBe("#000000");
    expect(at(img, 119, 60)).toBe("#000000");
    expect(at(img, 60, 2)).toBe("#000000");
    expect(at(img, 60, 3)).toBe(green);
    expect(at(img, 60, 116)).toBe(green);
    expect(at(img, 60, 117)).toBe("#000000");
  });

  test("the calibration pattern: red at the face's edge, the white cross at its centre", () => {
    const img = rasterize(calibrationImage(dan));
    expect(at(img, 0, 60)).toBe("#FF0000");
    expect(at(img, 2, 60)).toBe("#FF8000");
    expect(at(img, 113, 60)).toBe("#FF0000");
    expect(at(img, 114, 60)).toBe("#000000");
    expect(at(img, 60, 3)).toBe("#FF0000");
    expect(at(img, 60, 116)).toBe("#FF0000");
    expect(at(img, 30, 30)).toBe("#303236");
    // Centre of the face: x 57, y 60.
    expect(at(img, 57, 30)).toBe("#FFFFFF");
    expect(at(img, 30, 60)).toBe("#FFFFFF");
  });
});

describe("key area config", () => {
  test("defaults to the whole key", () => {
    expect(parseConfig({}).keyArea).toEqual({ inset: 0, x: 0, y: 0 });
    expect(parseKeyArea({ inset: 4 })).toEqual({ inset: 4, x: 0, y: 0 });
  });

  test("reads inset and offset", () => {
    expect(parseConfig({ keyArea: { inset: 3, offset: { x: -3 } } }).keyArea).toEqual(dan);
  });

  const bad: [string, unknown, string][] = [
    ["offset beyond the inset", { inset: 3, offset: { x: -4 } }, "config.keyArea.offset.x: -4 moves the face out of the key"],
    ["offset without an inset", { offset: { y: 1 } }, "config.keyArea.offset.y: 1 moves the face out of the key"],
    ["fractional pixels", { inset: 2.5 }, "config.keyArea.inset: must be a whole number"],
    ["negative inset", { inset: -1 }, "config.keyArea.inset: must be from 0 to 40"],
    ["too large an inset", { inset: 41 }, "config.keyArea.inset: must be from 0 to 40"],
    ["unknown field", { margin: 3 }, "config.keyArea.margin: unknown field"],
  ];
  for (const [name, keyArea, message] of bad) {
    test(`refuses: ${name}`, () => {
      expect(() => parseConfig({ keyArea })).toThrow(ConfigError);
      expect(() => parseConfig({ keyArea })).toThrow(message);
    });
  }
});

describe("calibrate", () => {
  test("dials change x, y and the inset, and never leave the key", () => {
    expect(turnArea(dan, 0, 1)).toEqual({ inset: 3, x: -2, y: 0 });
    expect(turnArea(dan, 0, -1)).toBe(dan);
    expect(turnArea(dan, 1, 2)).toEqual({ inset: 3, x: -3, y: 2 });
    expect(turnArea(dan, 2, -1)).toBe(dan);
    expect(turnArea(dan, 2, 1)).toEqual({ inset: 4, x: -3, y: 0 });
    expect(turnArea(dan, 3, 1)).toBe(dan);
  });

  test("prints the config to copy", () => {
    expect(keyAreaJson(dan)).toBe('{"keyArea":{"inset":3,"offset":{"x":-3,"y":0}}}');
  });
});

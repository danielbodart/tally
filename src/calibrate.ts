// `tally calibrate`: the test pattern on every key, to find the key area
// by eye. The first three dials change the offset x, the offset y and the inset
// while it shows; each change prints the keyArea to put in the config.

import { type Config, parseKeyArea } from "./config.ts";
import { Deck } from "./deck.ts";
import { log } from "./log.ts";
import { capHeight, textWidth } from "./render/fonts.ts";
import { calibrationSvg, faceSize, type KeyArea, keyImageSvg } from "./render/key.ts";
import { svg, text } from "./render/svg.ts";
import { LCD } from "./render/theme.ts";

export function calibrationImage(area: KeyArea): string {
  return keyImageSvg(calibrationSvg(faceSize(area)), area);
}

export function keyAreaJson(area: KeyArea): string {
  return JSON.stringify({ keyArea: { inset: area.inset, offset: { x: area.x, y: area.y } } });
}

const DIALS = [
  ["Offset x", (a: KeyArea) => a.x],
  ["Offset y", (a: KeyArea) => a.y],
  ["Inset", (a: KeyArea) => a.inset],
] as const;

export function calibrationPanel(index: number, area: KeyArea): string {
  const last = index === 3;
  const parts = [`<rect width="${LCD.segment}" height="${LCD.height}" fill="${LCD.bg}"/>`];
  const entry = DIALS[index];
  const { size, weight, letterSpacing } = LCD.caption;
  if (entry) {
    const [label, value] = entry;
    const base = LCD.padY + 4 + capHeight(LCD.big.size);
    parts.push(text({ text: label.toUpperCase(), x: LCD.padX, baseline: base, size, weight, fill: LCD.muted, letterSpacing }));
    const v = String(value(area));
    const w = textWidth(v, LCD.big.size, 700);
    parts.push(text({ text: v, x: LCD.segment - LCD.padX - w, baseline: base, size: LCD.big.size, weight: 700, fill: LCD.text }));
    parts.push(
      text({ text: "TURN TO CHANGE", x: LCD.padX, baseline: LCD.height - LCD.padY, size, weight, fill: LCD.muted, letterSpacing }),
    );
  } else {
    parts.push(text({ text: "CTRL-C TO END", x: LCD.padX, baseline: LCD.height - LCD.padY, size, weight, fill: LCD.muted, letterSpacing }));
  }
  if (!last) parts.push(`<rect x="${LCD.segment - 1}" y="0" width="1" height="${LCD.height}" fill="${LCD.separator}"/>`);
  return svg(LCD.segment, LCD.height, parts.join(""));
}

/** The next area for a turn of a dial, or the same area if it would leave the key. */
export function turnArea(area: KeyArea, dial: number, ticks: number): KeyArea {
  const next = { ...area };
  if (dial === 0) next.x += ticks;
  else if (dial === 1) next.y += ticks;
  else if (dial === 2) next.inset += ticks;
  else return area;
  try {
    return parseKeyArea({ inset: next.inset, offset: { x: next.x, y: next.y } });
  } catch {
    return area;
  }
}

export async function calibrate(config: Config | undefined, start: KeyArea): Promise<void> {
  let area = start;
  let deck: Deck | undefined;
  const draw = () => {
    if (!deck) return;
    const image = calibrationImage(area);
    for (let i = 0; i < 8; i++) deck.drawKey(i, image);
    for (let i = 0; i < 4; i++) deck.drawPanel(i, calibrationPanel(i, area));
  };
  deck = new Deck(config?.brightness ?? 70, {
    keyDown: () => {},
    dialPress: () => {},
    dialTurn: (i, ticks) => {
      const next = turnArea(area, i, ticks);
      if (next === area) return;
      area = next;
      console.log(keyAreaJson(area));
      draw();
    },
  });
  draw();
  console.log(keyAreaJson(area));
  log("calibrate: turn the first dial for offset x, the second for offset y, the third for the inset. Ctrl-C to end.");
  const stop = async () => {
    await deck?.stop();
    console.log(`final: ${keyAreaJson(area)}`);
    process.exit(0);
  };
  process.on("SIGINT", () => void stop());
  process.on("SIGTERM", () => void stop());
  await deck.run();
}

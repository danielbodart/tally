// The "Broadcast desk" design tokens. The approved mockup draws a key at
// 182 px; the real key is 120 px, so its sizes are scaled by 120/182 and
// then raised where the text was too small to read on the 14 mm key.

export const FONT_FAMILY = "Barlow Condensed";

/** One key's colours: background, icon, label and state word. */
export interface Tone {
  bg: string;
  icon: string;
  label: string;
  sub: string;
}

export const TONES = {
  idle: { bg: "#26282C", icon: "#E9EAEC", label: "#F4F4F5", sub: "#A5A8AE" },
  active: { bg: "#2BD46A", icon: "#07130B", label: "#07130B", sub: "#07130B" },
  on: { bg: "#FFB000", icon: "#1A1200", label: "#1A1200", sub: "#1A1200" },
  live: { bg: "#26282C", icon: "#E9EAEC", label: "#F4F4F5", sub: "#4BE08A" },
  alert: { bg: "#D61F26", icon: "#FFFFFF", label: "#FFFFFF", sub: "#FFFFFF" },
  // Not in the mockup. "Closed" and "offline": the idle key, faded.
  dim: { bg: "#1B1C1F", icon: "#5C5F66", label: "#7A7D84", sub: "#5C5F66" },
  // Not in the mockup. A transition in progress: the idle key, red word.
  pending: { bg: "#26282C", icon: "#E9EAEC", label: "#F4F4F5", sub: "#FF5A5F" },
} as const satisfies Record<string, Tone>;

export type ToneName = keyof typeof TONES;
export const TONE_NAMES = Object.keys(TONES) as ToneName[];

/** The colour of the short warning a failed command shows on its key. */
export const WARN = "#FFB000";

export const KEY = {
  size: 120,
  radius: 7,
  // Outside the rounded corners. The deck's bezel covers most of it.
  outside: "#000000",
  icon: 40,
  // Icons are 24-unit stroke icons; this is in icon units.
  strokeWidth: 2.25,
  iconGap: 8,
  label: { size: 17, weight: 600, lineHeight: 1.1 },
  sub: { size: 13, weight: 500, lineHeight: 1.15 },
  lineGap: 3,
  letterSpacing: 0.04,
  padding: 8,
} as const;

export const LCD = {
  width: 800,
  height: 100,
  segment: 200,
  bg: "#050506",
  separator: "#1E1F22",
  text: "#F4F4F5",
  muted: "#A5A8AE",
  track: "#26282C",
  level: "#2BD46A",
  alert: "#D61F26",
  left: "#4DA3FF",
  right: "#FFB000",
  padX: 18,
  padY: 14,
  caption: { size: 13, weight: 600, letterSpacing: 0.08 },
  big: { size: 30, weight: 700 },
  value: { size: 22, weight: 700 },
  bar: 6,
  marker: 16,
} as const;

// Icons on a 24-unit grid. Stroke icons get round caps and joins; the
// media icons are filled. "fade-to-black" is a ring with its left half
// filled.

export interface Icon {
  d: string;
  filled?: boolean;
  // A second path, always filled in the icon's colour.
  solid?: string;
}

export const ICONS: Record<string, Icon> = {
  speaker: { d: "M11 5L6 9H2v6h4l5 4V5z M15.5 8.5a5 5 0 0 1 0 7 M19 5a10 10 0 0 1 0 14" },
  // Struck through as mic-off is. The waves stay: without them the
  // speaker is too small to read as one.
  "speaker-off": { d: "M11 5L6 9H2v6h4l5 4V5z M15.5 8.5a5 5 0 0 1 0 7 M19 5a10 10 0 0 1 0 14 M3 3l18 18" },
  headset: {
    d: "M3 14v-2a9 9 0 0 1 18 0v2 M21 14v4a2 2 0 0 1-2 2h-1v-6h3z M3 14v4a2 2 0 0 0 2 2h1v-6H3z",
  },
  "headset-off": {
    d: "M3 14v-2a9 9 0 0 1 18 0v2 M21 14v4a2 2 0 0 1-2 2h-1v-6h3z M3 14v4a2 2 0 0 0 2 2h1v-6H3z M3 3l18 18",
  },
  camera: {
    d: "M4 6h10a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z M16 10l6-4v12l-6-4z",
  },
  "camera-off": {
    d: "M4 6h10a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z M16 10l6-4v12l-6-4z M2 2l20 20",
  },
  pause: { d: "M8 5v14 M16 5v14" },
  play: { d: "M7 4.5v15l12.5-7.5z", filled: true },
  previous: { d: "M19 19.5L9 12l10-7.5v15z M5 19V5", filled: true },
  next: { d: "M5 4.5L15 12 5 19.5v-15z M19 5v14", filled: true },
  "fade-to-black": { d: "M12 3a9 9 0 1 1 0 18a9 9 0 1 1 0-18z", solid: "M12 3a9 9 0 0 0 0 18z" },
  mic: { d: "M12 2a3 3 0 0 1 3 3v6a3 3 0 0 1-6 0V5a3 3 0 0 1 3-3z M19 10v1a7 7 0 0 1-14 0v-1 M12 18v4" },
  "mic-off": {
    d: "M12 2a3 3 0 0 1 3 3v6a3 3 0 0 1-6 0V5a3 3 0 0 1 3-3z M19 10v1a7 7 0 0 1-14 0v-1 M12 18v4 M3 3l18 18",
  },
};

export const ICON_NAMES = Object.keys(ICONS);

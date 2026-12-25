// Draws docs/deck.png, the README's picture: Dan's layout in the states
// of the approved mockup, with something playing and a stand-in cover.
//
// usage: bun scripts/docs-image.ts

import { keyImage } from "../src/render/key.ts";
import { panelSvg } from "../src/render/panel.ts";
import { png } from "../src/render/raster.ts";
import { deckSvg, SAMPLE_COVER } from "../src/render.ts";

const area = { inset: 0, x: 0, y: 0 };
const keys = [
  keyImage({ icon: "mic", label: "Mic", sub: "Live", tone: "live" }, area),
  keyImage({ icon: "speaker", label: "Speakers", sub: "Active", tone: "active" }, area),
  keyImage({ icon: "headset", label: "Headset", sub: "Ready", tone: "idle" }, area),
  keyImage({ icon: "camera", label: "Camera", sub: "On", tone: "on" }, area),
  keyImage({ icon: "previous", label: "Previous", tone: "idle" }, area),
  keyImage({ icon: "pause", label: "Spotify", sub: "Playing", tone: "idle", background: { image: SAMPLE_COVER, overlay: 0.55 } }, area),
  keyImage({ icon: "next", label: "Next", tone: "idle" }, area),
  keyImage({ icon: "fade-to-black", label: "Fade to black", sub: "Live", tone: "idle" }, area),
];
const panels = [
  panelSvg({ kind: "level", label: "Mic", value: 100, badge: true }),
  panelSvg({ kind: "level", label: "Volume", value: 16 }),
  panelSvg({ kind: "balance", left: "Voices", right: "Music", position: 30, leftColor: "#FFB000", rightColor: "#4DA3FF" }),
  panelSvg(
    {
      kind: "now-playing",
      track: { status: "playing", source: "Spotify", title: "Everything In Its Right Place", artist: "Radiohead", progress: 0.42 },
    },
    true,
  ),
];
await Bun.write("docs/deck.png", png(deckSvg(keys, panels), 1.5));

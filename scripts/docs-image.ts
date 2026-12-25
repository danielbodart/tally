// Draws docs/deck.png, the README's picture: Dan's layout in the states
// of the approved mockup, with something playing.
//
// usage: bun scripts/docs-image.ts

import { keySvg } from "../src/render/key.ts";
import { panelSvg } from "../src/render/panel.ts";
import { png } from "../src/render/raster.ts";
import { deckSvg } from "../src/render.ts";

const keys = [
  keySvg({ icon: "speaker", label: "Speakers", sub: "Active", tone: "active" }),
  keySvg({ icon: "headset", label: "Headset", sub: "Ready", tone: "idle" }),
  keySvg({ icon: "camera", label: "Camera", sub: "On", tone: "on" }),
  keySvg({ icon: "pause", label: "Spotify", sub: "Playing", tone: "idle" }),
  keySvg({ icon: "previous", label: "Previous", tone: "idle" }),
  keySvg({ icon: "next", label: "Next", tone: "idle" }),
  keySvg({ icon: "fade-to-black", label: "Fade to black", sub: "Live", tone: "idle" }),
  keySvg({ icon: "mic", label: "Mic", sub: "Live", tone: "live" }),
];
const panels = [
  panelSvg({ kind: "level", label: "Volume", value: 16 }),
  panelSvg({ kind: "balance", left: "Music", right: "Voices", position: -30 }),
  panelSvg({ kind: "level", label: "Mic", value: 100, badge: true }),
  panelSvg(
    {
      kind: "now-playing",
      track: { status: "playing", source: "Spotify", title: "Everything In Its Right Place", artist: "Radiohead", progress: 0.42 },
    },
    true,
  ),
];
await Bun.write("docs/deck.png", png(deckSvg(keys, panels), 1.5));

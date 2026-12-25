// SVG to pixels, with resvg and only the embedded fonts.

import { Resvg } from "@resvg/resvg-js";
import { fonts } from "./fonts.ts";
import { FONT_FAMILY } from "./theme.ts";

function resvg(svg: string): Resvg {
  return new Resvg(svg, {
    font: { loadSystemFonts: false, fontFiles: fonts().files, defaultFontFamily: FONT_FAMILY },
    shapeRendering: 2,
    textRendering: 1,
  });
}

/** RGBA pixels, row by row. */
export function rasterize(svg: string): { width: number; height: number; rgba: Uint8Array } {
  const image = resvg(svg).render();
  return { width: image.width, height: image.height, rgba: new Uint8Array(image.pixels) };
}

export function png(svg: string, scale = 1): Buffer {
  const r = new Resvg(svg, {
    font: { loadSystemFonts: false, fontFiles: fonts().files, defaultFontFamily: FONT_FAMILY },
    fitTo: { mode: "zoom", value: scale },
  });
  return r.render().asPng();
}

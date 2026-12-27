# Golden files from the TypeScript tally

These files were recorded from the TypeScript tally at commit fd549796bb3256e39220cd20bddd9caf27ce9fd6.
The recorder was `scripts/golden.ts`, with Bun 1.5.0, resvg-js, opentype.js and jpeg-js.
The TypeScript tally and its recorder are gone since the cutover to Go.
So these files are now fixed fixtures. Nothing can record them again.

Go tests read these files. Go never writes them. Do not edit them by hand.
The files use the sizes of the TypeScript tally. In Go, these sizes are `theme.Original()`, and `examples/original-theme.json` gives them as a config theme. The tests that compare with these files draw with these sizes. So a change of `theme.Defaults()` does not make these files wrong.

| Path | What it is |
|---|---|
| `cases.json` | The render cases: name, what made it, pixel size by scale, and if a JPEG exists. |
| `svg/<case>.svg` | The exact SVG text of each case. |
| `png/<case>@<scale>.png` | The straight RGBA pixels that resvg-js gave, as PNG. Scale 1 is the deck path (`rasterize`); other scales are `png()` of `tally render`. |
| `jpeg/<case>.jpg` | The JPEG bytes the deck got for a 120 x 120 key or a 200 x 100 panel: @elgato-stream-deck's transform, then jpeg-js at quality 100. |
| `covers/` | The fixed test covers (640 x 640 PNG and JPEG) that the cover cases use as data URIs. |
| `configs/dan-live.json` | Dan's live config, as nix-config's `hosts/dan-desktop/stream-deck.nix` writes it (keys sorted by Nix). |
| `render-files.json` | The files of `tally render` for both configs, with and without `--faces`, in order. |
| `widths.json.gz` | Every `textWidth` call made while the cases rendered, and a broad sample: text, size, weight, letter spacing, width, and the float64 bits of the width. |
| `glyphs.json` | For the sample strings: the glyph ids, advances (font units) and kerning values that opentype.js used, per weight. |
| `config/cases.json.gz` | Config JSON texts (key order kept) with the exact error message, or the parsed config as JSON.stringify gave it. Hand cases, and mutations of both configs. |
| `config/load-errors.json` | `loadConfig` messages for files that cannot be read or parsed. The reason text comes from Bun; Go keeps only the start. |
| `config/calibrate.json` | `parseKeyArea` with the `calibrate` path. |
| `vectors/status.json` | `outputLines`, `selectFace`, `parseLevel`, `parseBalance`, `parseTrack`, `siteName`, `firstPlayer`, `isAudioEvent`, the media and ATEM faces. |
| `vectors/render.json` | `balance`, `fitLabel` and `ellipsize` results. |
| `vectors/behaviour.json` | `show`, `turnArgv`, `slug`, `keyAreaJson`, `turnArea`, `childEnv`, `mediaStatus`, and scripted runs of `TickCoalescer`, `Serial` and `debounce`. |
| `vectors/jsfmt.json` | `String(number)`, `Math.round`, `n()`, 4 and 6 decimal rounding, `Number(string)`. Numbers carry their float64 bits, because JSON loses -0. |
| `vectors/upper.json` | `toUpperCase` of every code point it changes. |

Notes:

- The `proto key` config case shows a TS bug: a state named `__proto__` is lost. Go must not copy it.
- The warn panels copy the border text of `DialControl.svg()` in `src/engine.ts` at that commit.
- The docs case copies the faces of `scripts/docs-image.ts` at that commit. It was `docs/deck.png`. Now `docs/deck.png` comes from `./run render`, with the defaults.

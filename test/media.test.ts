import { describe, expect, test } from "bun:test";
import { mkdtempSync, readdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { ArtCache, cacheDir, dataUri, imageType, MAX_BYTES } from "../src/art.ts";
import { ConfigError, type MediaKey, parseConfig } from "../src/config.ts";
import type { Surface } from "../src/deck.ts";
import { Engine } from "../src/engine.ts";
import type { Result } from "../src/exec.ts";
import { firstPlayer, MEDIA_ARGV, mediaFace, mediaStatus, PLAYER_NAMES_ARGV } from "../src/media.ts";
import { keyImage } from "../src/render/key.ts";
import { rasterize } from "../src/render/raster.ts";
import { DEFAULT_HOSTS, parseTrack } from "../src/state.ts";

const JPEG = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 1, 2, 3]);
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0]);

function line(fields: string[]): string {
  return `${fields.join("\t")}\n`;
}

describe("the real player behind playerctld", () => {
  test("busctl's first name, as playerctl names it", () => {
    expect(firstPlayer('as 1 "org.mpris.MediaPlayer2.spotify"\n')).toBe("spotify");
    expect(firstPlayer('as 2 "org.mpris.MediaPlayer2.firefox.instance_1_42" "org.mpris.MediaPlayer2.spotify"')).toBe("firefox");
    expect(firstPlayer("as 0")).toBeUndefined();
  });

  test("mediaStatus puts the real name in place of playerctld", async () => {
    const run = async (argv: string[]): Promise<Result> => {
      if (argv === MEDIA_ARGV)
        return { code: 0, stdout: line(["Playing", "playerctld", "", "Song", "Band", "1", "2", "file:///a.jpg"]), stderr: "" };
      if (argv === PLAYER_NAMES_ARGV) return { code: 0, stdout: 'as 1 "org.mpris.MediaPlayer2.vlc"\n', stderr: "" };
      throw new Error(argv.join(" "));
    };
    const r = await mediaStatus(run);
    expect(r.stdout.split("\t")[1]).toBe("vlc");
    expect(parseTrack(r.stdout, DEFAULT_HOSTS)).toMatchObject({ source: "vlc", art: "file:///a.jpg" });
  });

  test("playerctld is never the source", () => {
    expect(parseTrack(line(["Playing", "playerctld", "", "T", "A", "", ""]), DEFAULT_HOSTS)?.source).toBe("Media");
    // A URL still names the site, as the panel does.
    expect(parseTrack(line(["Playing", "playerctld", "https://open.spotify.com/track/x", "T", "A"]), DEFAULT_HOSTS)?.source).toBe(
      "Spotify",
    );
  });
});

describe("cover bytes", () => {
  test("only JPEG and PNG, by their first bytes", () => {
    expect(imageType(JPEG)).toBe("image/jpeg");
    expect(imageType(PNG)).toBe("image/png");
    expect(imageType(new TextEncoder().encode("<html>"))).toBeUndefined();
    expect(imageType(new TextEncoder().encode("<svg xmlns="))).toBeUndefined();
  });
  test("at most MAX_BYTES", () => {
    const big = new Uint8Array(MAX_BYTES + 1);
    big.set(JPEG);
    expect(dataUri(big)).toBeUndefined();
    expect(dataUri(JPEG)).toStartWith("data:image/jpeg;base64,");
  });
  test("the cache lives under XDG_CACHE_HOME", () => {
    expect(cacheDir({ XDG_CACHE_HOME: "/c" })).toBe("/c/tally/art");
  });
});

describe("ArtCache", () => {
  const dir = () => mkdtempSync(join(tmpdir(), "tally-art-"));

  test("fetches once, keeps it in memory and on disk", async () => {
    let fetches = 0;
    const d = dir();
    const cache = new ArtCache(d, async () => {
      fetches++;
      return new Response(JPEG);
    });
    expect(cache.peek("https://x/a")).toBeUndefined();
    const [a, b] = await Promise.all([cache.get("https://x/a"), cache.get("https://x/a")]);
    expect(a).toStartWith("data:image/jpeg");
    expect(b).toBe(a);
    expect(cache.peek("https://x/a")).toBe(a);
    expect(fetches).toBe(1);
    expect(readdirSync(d)).toHaveLength(1);
    // A new cache finds it on disk.
    const again = new ArtCache(d, async () => {
      throw new Error("no network");
    });
    expect(await again.get("https://x/a")).toBe(a);
  });

  test("refuses what is not an image, too much, a bad status, and other schemes", async () => {
    const cache = new ArtCache(dir(), async (url) => {
      if (url.endsWith("html")) return new Response("<html>");
      if (url.endsWith("big")) return new Response(new Uint8Array(MAX_BYTES + 10));
      if (url.endsWith("404")) return new Response("no", { status: 404 });
      return new Response(JPEG);
    });
    expect(await cache.get("https://x/html")).toBeUndefined();
    expect(await cache.get("https://x/big")).toBeUndefined();
    expect(await cache.get("https://x/404")).toBeUndefined();
    expect(await cache.get("http://x/plain")).toBeUndefined();
    expect(await cache.get("data:image/jpeg;base64,AAAA")).toBeUndefined();
  });

  test("reads file:// covers", async () => {
    const d = dir();
    const file = join(d, "cover.png");
    writeFileSync(file, PNG);
    expect(await new ArtCache(d).get(pathToFileURL(file).href)).toStartWith("data:image/png");
  });

  test("keeps at most 16 in memory", async () => {
    const cache = new ArtCache(dir(), async () => new Response(JPEG));
    for (let i = 0; i < 20; i++) await cache.get(`https://x/${i}`);
    expect(cache.peek("https://x/0")).toBeUndefined();
    expect(cache.peek("https://x/19")).toBeDefined();
  });
});

describe("the media key", () => {
  const key = parseConfig({ keys: [{ kind: "media", press: ["playerctl", "play-pause"] }] }).keys[0] as MediaKey;
  const playing = parseTrack(line(["Playing", "spotify", "https://open.spotify.com/t", "T", "A", "", "", "https://i/c"]), DEFAULT_HOSTS);
  const paused = parseTrack(line(["Paused", "firefox", "https://www.youtube.com/watch", "T", "A"]), DEFAULT_HOSTS);
  const cover = `data:image/jpeg;base64,${Buffer.from(JPEG).toString("base64")}`;

  test("defaults", () => {
    expect(key).toMatchObject({ status: "media", art: true, artOverlay: 0.55, refresh: [{ kind: "player" }] });
  });

  test("the source as the label, the state's icon and word", () => {
    expect(mediaFace(key, playing, undefined)).toEqual({ icon: "pause", label: "Spotify", sub: "Playing", tone: "idle" });
    expect(mediaFace(key, paused, undefined)).toEqual({ icon: "play", label: "YouTube", sub: "Paused", tone: "idle" });
    expect(mediaFace(key, undefined, cover)).toEqual({ icon: "play", label: "Media", sub: "No player", tone: "dim" });
  });

  test("the cover goes behind the face, with the overlay", () => {
    expect(mediaFace(key, playing, cover).background).toEqual({ image: cover, overlay: 0.55 });
    const off = { ...key, art: false };
    expect(mediaFace(off, playing, cover).background).toBeUndefined();
  });

  test("states override", () => {
    const k = parseConfig({ keys: [{ kind: "media", states: { paused: { tone: "on" } } }] }).keys[0] as MediaKey;
    expect(mediaFace(k, paused, undefined).tone).toBe("on");
  });

  test("the cover is drawn darkened, and the key area holds", () => {
    const red = `data:image/svg+xml;base64,${Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="#FF0000"/></svg>').toString("base64")}`;
    const img = rasterize(keyImage({ tone: "idle", background: { image: red, overlay: 0.5 } }, { inset: 3, x: -3, y: -3 }));
    const at = (x: number, y: number) => [0, 1, 2].map((c) => img.rgba[(y * 120 + x) * 4 + c]);
    const [r, g, b] = at(10, 60);
    expect(r).toBeGreaterThan(120);
    expect(r).toBeLessThan(135);
    expect(g).toBe(0);
    expect(b).toBe(0);
    expect(at(115, 60)).toEqual([0, 0, 0]);
    expect(at(60, 115)).toEqual([0, 0, 0]);
  });

  test("bad options are refused", () => {
    expect(() => parseConfig({ keys: [{ kind: "media", artOverlay: 2 }] })).toThrow(ConfigError);
    expect(() => parseConfig({ keys: [{ kind: "media", art: "yes" }] })).toThrow("config.keys[0].art: must be true or false");
    expect(() => parseConfig({ keys: [{ status: "spotify" }] })).toThrow('must be a command (a list of strings) or "media"');
  });

  test("the engine draws the face at once and the cover when it comes", async () => {
    const drawn: string[] = [];
    const surface: Surface = { drawKey: (_i, svg) => drawn.push(svg), drawPanel: () => {} };
    let release!: () => void;
    const art = new ArtCache(mkdtempSync(join(tmpdir(), "tally-art-")), async () => {
      await new Promise<void>((r) => (release = r));
      return new Response(JPEG);
    });
    const run = async (argv: string[]): Promise<Result> =>
      argv === MEDIA_ARGV
        ? { code: 0, stdout: line(["Playing", "spotify", "", "T", "A", "", "", "https://i/c"]), stderr: "" }
        : { code: 0, stdout: "", stderr: "" };
    const config = parseConfig({ keys: [{ kind: "media" }] });
    const e = new Engine(config, surface, run, { on: () => {} }, undefined, art);
    e.start();
    await Bun.sleep(5);
    expect(drawn.at(-1)).toContain(">SPOTIFY<");
    expect(drawn.at(-1)).not.toContain("<image");
    release();
    await Bun.sleep(5);
    expect(drawn.at(-1)).toContain("<image");
    await e.stop();
  });
});

test("ArtCache keeps at most DISK_ENTRIES on disk", async () => {
  const { DISK_ENTRIES } = await import("../src/art.ts");
  const d = mkdtempSync(join(tmpdir(), "tally-art-"));
  const cache = new ArtCache(d, async () => new Response(JPEG));
  for (let i = 0; i < DISK_ENTRIES + 5; i++) await cache.get(`https://x/${i}`);
  expect(readdirSync(d).length).toBe(DISK_ENTRIES);
});

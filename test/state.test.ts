import { describe, expect, test } from "bun:test";
import { DEFAULT_HOSTS, parseBalance, parseLevel, parseTrack, selectFace, siteName } from "../src/state.ts";

describe("selectFace", () => {
  const base = { icon: "speaker", label: "Speakers" };
  const states = { Speakers: { sub: "Active", tone: "active" as const }, default: { sub: "Ready" } };

  test("the first line picks the state", () => {
    expect(selectFace(base, states, "Speakers\n")).toEqual({ icon: "speaker", label: "Speakers", sub: "Active", tone: "active" });
  });
  test("anything else is default", () => {
    expect(selectFace(base, states, "Arctis Nova 3X")).toEqual({ icon: "speaker", label: "Speakers", sub: "Ready", tone: "idle" });
  });
  test("before any output: default", () => {
    expect(selectFace(base, states, undefined).sub).toBe("Ready");
  });
  test("the first word picks a state when the line does not", () => {
    const mic = { live: { sub: "Live", tone: "live" as const }, muted: { sub: "Muted", tone: "alert" as const } };
    expect(selectFace({ label: "Mic" }, mic, "muted 100").sub).toBe("Muted");
    expect(selectFace({ label: "Mic" }, mic, "live 40").tone).toBe("live");
  });
  test("placeholders take later lines, and fall back to the key's own field", () => {
    const media = { Playing: { icon: "pause", label: "{1}", sub: "Playing" }, default: { sub: "No player", tone: "dim" as const } };
    expect(selectFace({ icon: "play", label: "Media" }, media, "Playing\nspotify")).toEqual({
      icon: "pause",
      label: "spotify",
      sub: "Playing",
      tone: "idle",
    });
    expect(selectFace({ icon: "play", label: "Media" }, media, "Playing\n")).toMatchObject({ label: "Media" });
    expect(selectFace({ icon: "play", label: "Media" }, media, "")).toEqual({
      icon: "play",
      label: "Media",
      sub: "No player",
      tone: "dim",
    });
  });
});

describe("parsers", () => {
  test("levels", () => {
    expect(parseLevel("live 16\n")).toEqual({ value: 16, muted: false });
    expect(parseLevel("muted 100")).toEqual({ value: 100, muted: true });
    expect(parseLevel("42%")).toEqual({ value: 42, muted: false });
    expect(parseLevel("")).toBeUndefined();
    expect(parseLevel("loud")).toBeUndefined();
  });
  test("balance", () => {
    expect(parseBalance("-30\n")).toBe(-30);
    expect(parseBalance("250")).toBe(100);
    expect(parseBalance("left")).toBeUndefined();
  });
  test("a track", () => {
    const t = parseTrack("Playing\tspotify\thttps://open.spotify.com/track/1\tSong\tBand\t30000000\t120000000\n", DEFAULT_HOSTS);
    expect(t).toEqual({ status: "playing", source: "Spotify", title: "Song", artist: "Band", position: 30, length: 120 });
  });
  test("a track from a browser names the site", () => {
    const t = parseTrack("Paused\tfirefox\thttps://www.youtube.com/watch?v=x\tVideo\t\t\t", DEFAULT_HOSTS);
    expect(t).toMatchObject({ status: "paused", source: "YouTube", title: "Video", artist: "" });
    expect(t?.position).toBeUndefined();
  });
  test("an unknown site gives the player's name", () => {
    expect(parseTrack("Playing\tchromium\thttps://example.org/\tX\tY\t0\t1", DEFAULT_HOSTS)?.source).toBe("chromium");
  });
  test("no player", () => {
    expect(parseTrack("", DEFAULT_HOSTS)).toBeUndefined();
    expect(parseTrack("No player could handle this command", DEFAULT_HOSTS)).toBeUndefined();
  });
  test("site names: exact host, without www., or a parent domain", () => {
    expect(siteName("https://music.youtube.com/watch", DEFAULT_HOSTS)).toBe("YouTube Music");
    expect(siteName("https://m.youtube.com/watch", DEFAULT_HOSTS)).toBe("YouTube");
    expect(siteName("file:///home/x.mp3", DEFAULT_HOSTS)).toBeUndefined();
    expect(siteName("not a url", DEFAULT_HOSTS)).toBeUndefined();
  });
});

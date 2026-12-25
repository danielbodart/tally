// The built-in "media" status: what the last active player plays, as one
// tab-separated line, for the media key and the now-playing panel alike.
//
// It asks playerctld, which follows the player that was active last. Its
// metadata names playerctld itself as the player, so the real name comes
// from playerctld's own D-Bus property PlayerNames, whose first entry is
// the active player.

import type { Face, MediaKey } from "./config.ts";
import type { Result, Runner } from "./exec.ts";
import type { KeyFace } from "./render/key.ts";
import type { Track } from "./state.ts";

export const MEDIA = "media";

/** status, player, URL, title, artist, position (µs), length (µs), cover URL. */
export const MEDIA_FORMAT = [
  "{{status}}",
  "{{playerName}}",
  "{{xesam:url}}",
  "{{title}}",
  "{{artist}}",
  "{{position}}",
  "{{mpris:length}}",
  "{{mpris:artUrl}}",
].join("\t");

export const MEDIA_ARGV = ["playerctl", "--player", "playerctld", "metadata", "--format", MEDIA_FORMAT];

export const PLAYER_NAMES_ARGV = [
  "busctl",
  "--user",
  "get-property",
  "org.mpris.MediaPlayer2.playerctld",
  "/org/mpris/MediaPlayer2",
  "com.github.altdesktop.playerctld",
  "PlayerNames",
];

/**
 * The first name in busctl's answer, as playerctl names players:
 * `as 2 "org.mpris.MediaPlayer2.spotify" "org.mpris.MediaPlayer2.firefox.instance_1_42"`
 * gives "spotify"; "firefox.instance_1_42" gives "firefox".
 */
export function firstPlayer(busctl: string): string | undefined {
  const m = /"org\.mpris\.MediaPlayer2\.([^"]+)"/.exec(busctl);
  if (!m?.[1]) return undefined;
  return m[1].replace(/\.instance[_\d]+$/, "");
}

export async function mediaStatus(runner: Runner): Promise<Result> {
  const r = await runner(MEDIA_ARGV);
  if (r.code !== 0) return r;
  const lines = r.stdout.split("\n");
  const fields = (lines[0] ?? "").split("\t");
  if (fields[1] === "playerctld") {
    const names = await runner(PLAYER_NAMES_ARGV);
    fields[1] = (names.code === 0 && firstPlayer(names.stdout)) || "";
    lines[0] = fields.join("\t");
  }
  return { ...r, stdout: lines.join("\n") };
}

/** Runs a status: a command, or the built-in "media". */
export function runStatus(status: string[] | typeof MEDIA, runner: Runner): Promise<Result> {
  return status === MEDIA ? mediaStatus(runner) : runner(status);
}

export function showStatus(status: string[] | typeof MEDIA): string[] {
  return status === MEDIA ? MEDIA_ARGV : status;
}

export type MediaState = "playing" | "paused" | "stopped" | "none";

export const MEDIA_FACES: Record<MediaState, Face> = {
  playing: { icon: "pause", sub: "Playing" },
  paused: { icon: "play", sub: "Paused" },
  stopped: { icon: "play", sub: "Stopped" },
  none: { icon: "play", label: "Media", sub: "No player", tone: "dim" },
};

export function mediaState(track: Track | undefined): MediaState {
  return track?.status ?? "none";
}

/**
 * The media key's face: the source as the label (the same the now-playing
 * panel shows), the state's icon and word, and the cover behind it all
 * when there is one.
 */
export function mediaFace(key: MediaKey, track: Track | undefined, cover: string | undefined): KeyFace {
  const state = mediaState(track);
  const f: Face = { label: track?.source || "Media", tone: "idle", ...key.face, ...MEDIA_FACES[state], ...key.states[state] };
  const face: KeyFace = { tone: f.tone ?? "idle" };
  if (f.icon !== undefined) face.icon = f.icon;
  if (f.label !== undefined) face.label = f.label;
  if (f.sub !== undefined) face.sub = f.sub;
  if (key.art && cover && state !== "none") face.background = { image: cover, overlay: key.artOverlay };
  return face;
}

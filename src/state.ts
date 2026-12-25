// From a command's output to what its key or panel shows.

import type { Face } from "./config.ts";
import type { KeyFace } from "./render/key.ts";

/** The output's non-empty lines, trimmed. Line 0 picks the state; the rest fill {1}, {2}... */
export function outputLines(stdout: string | undefined): string[] {
  if (stdout === undefined) return [];
  return stdout
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);
}

const PLACEHOLDER = /\{(\d+)\}/g;

function fill(template: string | undefined, lines: string[]): string | undefined {
  if (template === undefined || !/\{\d+\}/.test(template)) return template;
  const out = template.replace(PLACEHOLDER, (_, i: string) => lines[Number(i)] ?? "").trim();
  return out === "" ? undefined : out;
}

/**
 * The face for a status output: the key's own face, then the fields of the
 * state that line 0 names, or its first word ("live 16" picks "live"),
 * or else "default". A field whose placeholders are
 * all empty falls back to the key's own field.
 */
export function selectFace(base: Face, states: Record<string, Face>, stdout: string | undefined): KeyFace {
  const lines = outputLines(stdout);
  const name = lines[0];
  const word = name?.split(/\s+/)[0];
  const state =
    (name !== undefined ? (states[name] ?? (word !== undefined ? states[word] : undefined)) : undefined) ?? states.default ?? {};
  const label = fill(state.label, lines) ?? fill(base.label, lines);
  const sub = state.sub !== undefined ? fill(state.sub, lines) : fill(base.sub, lines);
  const face: KeyFace = { tone: state.tone ?? base.tone ?? "idle" };
  const icon = state.icon ?? base.icon;
  if (icon !== undefined) face.icon = icon;
  if (label !== undefined) face.label = label;
  if (sub !== undefined) face.sub = sub;
  return face;
}

/** "live 16", "muted 16", "16" or "16%". */
export function parseLevel(stdout: string | undefined): { value: number; muted: boolean } | undefined {
  const line = outputLines(stdout)[0];
  if (!line) return undefined;
  const m = /^(?:(live|muted|on|off|unmuted)\s+)?(-?\d+(?:\.\d+)?)%?$/i.exec(line);
  if (!m) return undefined;
  const word = m[1]?.toLowerCase();
  return { value: Number(m[2]), muted: word === "muted" || word === "off" };
}

/** A balance position, -100..100. */
export function parseBalance(stdout: string | undefined): number | undefined {
  const line = outputLines(stdout)[0];
  if (!line || !/^-?\d+(?:\.\d+)?$/.test(line)) return undefined;
  return Math.max(-100, Math.min(100, Number(line)));
}

export interface Track {
  status: "playing" | "paused" | "stopped";
  /** The site for a URL on a known host, else the player's name. */
  source: string;
  title: string;
  artist: string;
  /** Seconds, if the player says. */
  position?: number;
  length?: number;
  /** The cover's URL, if the player gives one. */
  art?: string;
}

export const DEFAULT_HOSTS: Record<string, string> = {
  "youtube.com": "YouTube",
  "music.youtube.com": "YouTube Music",
  "youtu.be": "YouTube",
  "open.spotify.com": "Spotify",
  "soundcloud.com": "SoundCloud",
  "twitch.tv": "Twitch",
  "vimeo.com": "Vimeo",
  "netflix.com": "Netflix",
  "bbc.co.uk": "BBC",
};

/** The site name for a URL: its host, or the host without "www." or a parent domain, in the map. */
export function siteName(url: string, hosts: Record<string, string>): string | undefined {
  let host: string;
  try {
    host = new URL(url).hostname.toLowerCase();
  } catch {
    return undefined;
  }
  if (!host) return undefined;
  const parts = host.replace(/^www\./, "").split(".");
  for (let i = 0; i < parts.length - 1; i++) {
    const name = hosts[parts.slice(i).join(".")];
    if (name) return name;
  }
  return undefined;
}

function seconds(v: string | undefined): number | undefined {
  if (!v || !/^\d+$/.test(v)) return undefined;
  return Number(v) / 1e6;
}

/**
 * One line, tab-separated, as the now-playing status prints it:
 * status, player, URL, title, artist, position (µs), length (µs), and,
 * optionally, the cover's URL. The player "playerctld" is not a player
 * (see media.ts) and is never shown.
 * Empty output, or a status that is none of the three, means no player.
 */
export function parseTrack(stdout: string | undefined, hosts: Record<string, string>): Track | undefined {
  const line = (stdout ?? "").split("\n").find((l) => l.trim());
  if (!line) return undefined;
  const [status = "", rawPlayer = "", url = "", title = "", artist = "", position, length, art] = line.split("\t").map((f) => f.trim());
  const player = rawPlayer === "playerctld" ? "" : rawPlayer;
  const s = status.toLowerCase();
  if (s !== "playing" && s !== "paused" && s !== "stopped") return undefined;
  const track: Track = {
    status: s,
    source: siteName(url, hosts) ?? (player || "Media"),
    title,
    artist,
  };
  const p = seconds(position);
  const l = seconds(length);
  if (p !== undefined) track.position = p;
  if (l !== undefined && l > 0) track.length = l;
  if (art) track.art = art;
  return track;
}

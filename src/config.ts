// The layout, read from one JSON file. parseConfig checks every field and
// says where a mistake is, so a bad file fails at start and not on a press.

import { ICONS, type Icon } from "./render/icons.ts";
import type { KeyArea } from "./render/key.ts";
import { TONE_NAMES, type ToneName } from "./render/theme.ts";
import { DEFAULT_HOSTS } from "./state.ts";

export type Argv = string[];

export type Trigger = { kind: "audio" } | { kind: "player" } | { kind: "interval"; seconds: number } | { kind: "follow"; argv: Argv };

export interface Face {
  icon?: string | Icon;
  label?: string;
  sub?: string;
  tone?: ToneName;
}

/** A command, or "media": the built-in status of the last active player (media.ts). */
export type Status = Argv | "media";

export interface CommandKey {
  kind: "command";
  press?: Argv;
  status?: Status;
  /** The key's own face, which each state overrides field by field. */
  face: Face;
  /** From the first line of the status output to a face. "default" matches anything else. */
  states: Record<string, Face>;
  refresh: Trigger[];
}

export interface AtemKey {
  kind: "atem-fade-to-black";
  host: string;
  face: Face;
  states: Record<string, Face>;
}

/** The last active player: its source, its state, and its cover. */
export interface MediaKey {
  kind: "media";
  press?: Argv;
  status: Status;
  face: Face;
  /** By state: "playing", "paused", "stopped" and "none" (no player). */
  states: Record<string, Face>;
  refresh: Trigger[];
  /** Show the cover behind the face. */
  art: boolean;
  /** The opacity of the black over the cover, 0..1. */
  artOverlay: number;
  hosts: Record<string, string>;
}

export type Key = CommandKey | AtemKey | MediaKey;

export type Panel =
  | { kind: "blank" }
  | { kind: "level"; label: string; badge: boolean; color?: string }
  | { kind: "balance"; left: string; right: string; leftColor?: string; rightColor?: string }
  | { kind: "now-playing"; hosts: Record<string, string> };

export interface Dial {
  turn?: Argv;
  directions: { left: string; right: string };
  step: number;
  press?: Argv;
  status?: Status;
  refresh: Trigger[];
  panel: Panel;
}

export interface Config {
  brightness: number;
  keyArea: KeyArea;
  keys: (Key | null)[];
  dials: (Dial | null)[];
}

export const KEY_COUNT = 8;
export const DIAL_COUNT = 4;

export class ConfigError extends Error {}

type Json = unknown;

function fail(path: string, message: string): never {
  throw new ConfigError(`${path}: ${message}`);
}

function isObject(v: Json): v is Record<string, Json> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function object(v: Json, path: string, allowed: string[]): Record<string, Json> {
  if (!isObject(v)) fail(path, "must be an object");
  for (const k of Object.keys(v)) if (!allowed.includes(k)) fail(`${path}.${k}`, `unknown field; expected one of ${allowed.join(", ")}`);
  return v;
}

function str(v: Json, path: string): string {
  if (typeof v !== "string") fail(path, "must be a string");
  return v;
}

function optStr(v: Json, path: string): string | undefined {
  return v === undefined ? undefined : str(v, path);
}

function num(v: Json, path: string, min: number, max: number): number {
  if (typeof v !== "number" || !Number.isFinite(v)) fail(path, "must be a number");
  if (v < min || v > max) fail(path, `must be from ${min} to ${max}`);
  return v;
}

function argv(v: Json, path: string): Argv {
  if (!Array.isArray(v) || v.length === 0) fail(path, 'must be a non-empty list of strings, e.g. ["playerctl", "next"]');
  return v.map((a, i) => str(a, `${path}[${i}]`));
}

function optArgv(v: Json, path: string): Argv | undefined {
  return v === undefined ? undefined : argv(v, path);
}

function status(v: Json, path: string): Status | undefined {
  if (v === "media") return "media";
  if (typeof v === "string") fail(path, 'must be a command (a list of strings) or "media"');
  return optArgv(v, path);
}

function hostMap(v: Json, path: string): Record<string, string> {
  const hosts = { ...DEFAULT_HOSTS };
  if (v === undefined) return hosts;
  if (!isObject(v)) fail(path, "must be an object from host name to site name");
  for (const [h, name] of Object.entries(v)) hosts[h.toLowerCase()] = str(name, `${path}.${h}`);
  return hosts;
}

function color(v: Json, path: string): string | undefined {
  if (v === undefined) return undefined;
  const c = str(v, path);
  if (!/^#[0-9a-fA-F]{6}$/.test(c)) fail(path, "must be a colour like #2BD46A");
  return c;
}

function icon(v: Json, path: string): string | Icon | undefined {
  if (v === undefined) return undefined;
  if (typeof v === "string") {
    if (!ICONS[v]) fail(path, `unknown icon "${v}"; known: ${Object.keys(ICONS).join(", ")}`);
    return v;
  }
  const o = object(v, path, ["d", "filled", "solid"]);
  const d = str(o.d, `${path}.d`);
  if (o.filled !== undefined && typeof o.filled !== "boolean") fail(`${path}.filled`, "must be true or false");
  return { d, filled: o.filled === true, solid: optStr(o.solid, `${path}.solid`) };
}

const FACE_FIELDS = ["icon", "label", "sub", "tone"];

function face(o: Record<string, Json>, path: string): Face {
  const f: Face = {};
  const i = icon(o.icon, `${path}.icon`);
  if (i !== undefined) f.icon = i;
  const label = optStr(o.label, `${path}.label`);
  if (label !== undefined) f.label = label;
  const sub = optStr(o.sub, `${path}.sub`);
  if (sub !== undefined) f.sub = sub;
  if (o.tone !== undefined) {
    const t = str(o.tone, `${path}.tone`);
    if (!(TONE_NAMES as string[]).includes(t)) fail(`${path}.tone`, `unknown tone "${t}"; known: ${TONE_NAMES.join(", ")}`);
    f.tone = t as ToneName;
  }
  return f;
}

function states(v: Json, path: string): Record<string, Face> {
  if (v === undefined) return {};
  if (!isObject(v)) fail(path, "must be an object from status output to a face");
  const out: Record<string, Face> = {};
  for (const [k, s] of Object.entries(v)) out[k] = face(object(s, `${path}.${k}`, FACE_FIELDS), `${path}.${k}`);
  return out;
}

function trigger(v: Json, path: string): Trigger {
  if (v === "audio") return { kind: "audio" };
  if (v === "player") return { kind: "player" };
  if (isObject(v) && "interval" in v) {
    object(v, path, ["interval"]);
    return { kind: "interval", seconds: num(v.interval, `${path}.interval`, 0.1, 86400) };
  }
  if (isObject(v) && "follow" in v) {
    object(v, path, ["follow"]);
    return { kind: "follow", argv: argv(v.follow, `${path}.follow`) };
  }
  fail(path, 'must be "audio", "player", {"interval": seconds} or {"follow": [command...]}');
}

function triggers(v: Json, path: string): Trigger[] {
  if (v === undefined) return [];
  if (!Array.isArray(v)) fail(path, "must be a list");
  return v.map((t, i) => trigger(t, `${path}[${i}]`));
}

function key(v: Json, path: string): Key | null {
  if (v === null) return null;
  if (!isObject(v)) fail(path, "must be an object or null");
  if (v.kind === "atem-fade-to-black") {
    const o = object(v, path, ["kind", "host", "states", ...FACE_FIELDS]);
    return {
      kind: "atem-fade-to-black",
      host: str(o.host, `${path}.host`),
      face: face(o, path),
      states: states(o.states, `${path}.states`),
    };
  }
  if (v.kind === "media") {
    const o = object(v, path, ["kind", "press", "status", "states", "refresh", "art", "artOverlay", "hosts", ...FACE_FIELDS]);
    if (o.art !== undefined && typeof o.art !== "boolean") fail(`${path}.art`, "must be true or false");
    return {
      kind: "media",
      press: optArgv(o.press, `${path}.press`),
      status: status(o.status, `${path}.status`) ?? "media",
      face: face(o, path),
      states: states(o.states, `${path}.states`),
      refresh: o.refresh === undefined ? [{ kind: "player" }] : triggers(o.refresh, `${path}.refresh`),
      art: o.art !== false,
      artOverlay: o.artOverlay === undefined ? 0.55 : num(o.artOverlay, `${path}.artOverlay`, 0, 1),
      hosts: hostMap(o.hosts, `${path}.hosts`),
    };
  }
  if (v.kind !== undefined && v.kind !== "command") fail(`${path}.kind`, 'must be "command", "media" or "atem-fade-to-black"');
  const o = object(v, path, ["kind", "press", "status", "states", "refresh", ...FACE_FIELDS]);
  const k: CommandKey = {
    kind: "command",
    press: optArgv(o.press, `${path}.press`),
    status: status(o.status, `${path}.status`),
    face: face(o, path),
    states: states(o.states, `${path}.states`),
    refresh: triggers(o.refresh, `${path}.refresh`),
  };
  if (Object.keys(k.states).length && !k.status) fail(`${path}.states`, "needs a status command to choose between them");
  if (k.refresh.length && !k.status) fail(`${path}.refresh`, "needs a status command to run");
  return k;
}

function panel(v: Json, path: string): Panel {
  if (v === undefined || v === null) return { kind: "blank" };
  const o = isObject(v) ? v : fail(path, "must be an object");
  switch (o.kind) {
    case "blank":
      object(o, path, ["kind"]);
      return { kind: "blank" };
    case "level": {
      object(o, path, ["kind", "label", "badge", "color"]);
      if (o.badge !== undefined && typeof o.badge !== "boolean") fail(`${path}.badge`, "must be true or false");
      return { kind: "level", label: str(o.label, `${path}.label`), badge: o.badge === true, color: color(o.color, `${path}.color`) };
    }
    case "balance":
      object(o, path, ["kind", "left", "right", "leftColor", "rightColor"]);
      return {
        kind: "balance",
        left: str(o.left, `${path}.left`),
        right: str(o.right, `${path}.right`),
        leftColor: color(o.leftColor, `${path}.leftColor`),
        rightColor: color(o.rightColor, `${path}.rightColor`),
      };
    case "now-playing": {
      object(o, path, ["kind", "hosts"]);
      return { kind: "now-playing", hosts: hostMap(o.hosts, `${path}.hosts`) };
    }
    default:
      fail(`${path}.kind`, 'must be "level", "balance", "now-playing" or "blank"');
  }
}

function dial(v: Json, path: string): Dial | null {
  if (v === null) return null;
  const o = object(v, path, ["turn", "directions", "step", "press", "status", "refresh", "panel"]);
  let directions = { left: "down", right: "up" };
  if (o.directions !== undefined) {
    const d = object(o.directions, `${path}.directions`, ["left", "right"]);
    directions = { left: str(d.left, `${path}.directions.left`), right: str(d.right, `${path}.directions.right`) };
  }
  const d: Dial = {
    turn: optArgv(o.turn, `${path}.turn`),
    directions,
    step: o.step === undefined ? 1 : num(o.step, `${path}.step`, 0, 1000),
    press: optArgv(o.press, `${path}.press`),
    status: status(o.status, `${path}.status`),
    refresh: triggers(o.refresh, `${path}.refresh`),
    panel: panel(o.panel, `${path}.panel`),
  };
  if (d.refresh.length && !d.status) fail(`${path}.refresh`, "needs a status command to run");
  return d;
}

function list<T>(v: Json, path: string, max: number, each: (v: Json, path: string) => T | null): (T | null)[] {
  if (v === undefined) return Array(max).fill(null);
  if (!Array.isArray(v)) fail(path, "must be a list");
  if (v.length > max) fail(path, `has ${v.length} entries; the deck has ${max}`);
  const out = v.map((e, i) => each(e, `${path}[${i}]`));
  while (out.length < max) out.push(null);
  return out;
}

function integer(v: Json, path: string, min: number, max: number): number {
  const n = num(v, path, min, max);
  if (!Number.isInteger(n)) fail(path, "must be a whole number of pixels");
  return n;
}

/** The largest inset: it leaves a face of 120 − 2 × 40 = 40 px. */
export const MAX_INSET = 40;

/**
 * The visible part of each key. The face is inset on every side, then
 * moved by the offset. It must stay inside the 120 px image, so an offset
 * can be at most the inset, either way.
 */
export function parseKeyArea(v: Json, path = "config.keyArea"): KeyArea {
  if (v === undefined) return { inset: 0, x: 0, y: 0 };
  const o = object(v, path, ["inset", "offset"]);
  const inset = o.inset === undefined ? 0 : integer(o.inset, `${path}.inset`, 0, MAX_INSET);
  let x = 0;
  let y = 0;
  if (o.offset !== undefined) {
    const off = object(o.offset, `${path}.offset`, ["x", "y"]);
    if (off.x !== undefined) x = integer(off.x, `${path}.offset.x`, -MAX_INSET, MAX_INSET);
    if (off.y !== undefined) y = integer(off.y, `${path}.offset.y`, -MAX_INSET, MAX_INSET);
  }
  for (const [name, value] of [
    ["x", x],
    ["y", y],
  ] as const) {
    if (Math.abs(value) > inset) {
      fail(
        `${path}.offset.${name}`,
        `${value} moves the face out of the key: with an inset of ${inset}, the offset must be from ${-inset} to ${inset}`,
      );
    }
  }
  return { inset, x, y };
}

export function parseConfig(v: Json): Config {
  const o = object(v, "config", ["$schema", "brightness", "keyArea", "keys", "dials"]);
  return {
    brightness: o.brightness === undefined ? 70 : num(o.brightness, "config.brightness", 0, 100),
    keyArea: parseKeyArea(o.keyArea),
    keys: list(o.keys, "config.keys", KEY_COUNT, key),
    dials: list(o.dials, "config.dials", DIAL_COUNT, dial),
  };
}

export async function loadConfig(path: string): Promise<Config> {
  let text: string;
  try {
    text = await Bun.file(path).text();
  } catch (e) {
    throw new ConfigError(`${path}: cannot read: ${(e as Error).message}`);
  }
  let json: Json;
  try {
    json = JSON.parse(text);
  } catch (e) {
    throw new ConfigError(`${path}: not JSON: ${(e as Error).message}`);
  }
  return parseConfig(json);
}

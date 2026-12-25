// The events that make a key or a dial run its status command again.
// A long-running command is shared by everything that follows it, and is
// started again if it ends.

import type { Argv, Trigger } from "./config.ts";
import { childEnv, show } from "./exec.ts";
import { log } from "./log.ts";

export const AUDIO_ARGV = ["pactl", "subscribe"];
export const PLAYER_ARGVS = [
  ["playerctl", "--player", "playerctld", "--follow", "status"],
  ["playerctl", "--player", "playerctld", "--follow", "metadata", "--format", "{{playerName}} {{title}} {{status}}"],
];

/** pactl subscribe lines about devices and defaults, not about streams. */
export function isAudioEvent(line: string): boolean {
  return /\bon (sink|source|server|card)\b(?!-)/.test(line);
}

const DEBOUNCE_MS = 50;

/** Calls fn once, DEBOUNCE_MS after the last of a burst of calls. */
export function debounce(fn: () => void, ms = DEBOUNCE_MS): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  return () => {
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = undefined;
      fn();
    }, ms);
  };
}

class Follower {
  private readonly listeners = new Set<() => void>();
  private proc: ReturnType<typeof Bun.spawn> | undefined;
  private stopped = false;
  private backoff = 1000;
  private readonly fire = debounce(() => {
    for (const l of this.listeners) l();
  });

  constructor(
    private readonly argv: Argv,
    private readonly filter: (line: string) => boolean = () => true,
  ) {}

  add(listener: () => void): void {
    this.listeners.add(listener);
    if (!this.proc && !this.stopped) void this.start();
  }

  private async start(): Promise<void> {
    while (!this.stopped) {
      const started = Date.now();
      try {
        const proc = Bun.spawn(this.argv, { stdin: "ignore", stdout: "pipe", stderr: "inherit", env: childEnv() });
        this.proc = proc;
        // Whatever changed while it was not running.
        this.fire();
        const decoder = new TextDecoder();
        let buffered = "";
        for await (const chunk of proc.stdout as ReadableStream<Uint8Array>) {
          buffered += decoder.decode(chunk, { stream: true });
          const lines = buffered.split("\n");
          buffered = lines.pop() ?? "";
          if (lines.some(this.filter)) this.fire();
        }
        const code = await proc.exited;
        if (!this.stopped) log(`${show(this.argv)} ended (exit ${code}); starting it again`);
      } catch (e) {
        log(`${show(this.argv)}: ${(e as Error).message}`);
      }
      this.proc = undefined;
      if (this.stopped) return;
      if (Date.now() - started > 30_000) this.backoff = 1000;
      await Bun.sleep(this.backoff);
      this.backoff = Math.min(this.backoff * 2, 30_000);
    }
  }

  stop(): void {
    this.stopped = true;
    this.proc?.kill();
  }
}

export class Triggers {
  private readonly followers = new Map<string, Follower>();
  private readonly timers: ReturnType<typeof setInterval>[] = [];

  private follower(argv: Argv, filter?: (line: string) => boolean): Follower {
    const id = JSON.stringify(argv);
    let f = this.followers.get(id);
    if (!f) {
      f = new Follower(argv, filter);
      this.followers.set(id, f);
    }
    return f;
  }

  on(trigger: Trigger, listener: () => void): void {
    switch (trigger.kind) {
      case "audio":
        this.follower(AUDIO_ARGV, isAudioEvent).add(listener);
        break;
      case "player":
        for (const argv of PLAYER_ARGVS) this.follower(argv).add(listener);
        break;
      case "follow":
        this.follower(trigger.argv).add(listener);
        break;
      case "interval":
        this.timers.push(setInterval(listener, trigger.seconds * 1000));
        break;
    }
  }

  stop(): void {
    for (const f of this.followers.values()) f.stop();
    for (const t of this.timers) clearInterval(t);
  }
}

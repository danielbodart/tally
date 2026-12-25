// Encoder ticks arrive faster than a command can run. While one runs, the
// ticks add up; when it ends, one command takes them all.

import type { Argv } from "./config.ts";

export class TickCoalescer {
  private pending = 0;
  private running = false;

  constructor(private readonly send: (ticks: number) => Promise<void>) {}

  add(ticks: number): void {
    this.pending += ticks;
    if (!this.running) void this.drain();
  }

  private async drain(): Promise<void> {
    this.running = true;
    try {
      while (this.pending !== 0) {
        const ticks = this.pending;
        this.pending = 0;
        try {
          await this.send(ticks);
        } catch {
          // send reports its own failures.
        }
      }
    } finally {
      this.running = false;
    }
  }
}

/** Runs a task once now, and once more after it if asked again while it ran. */
export class Serial {
  private again = false;
  private running: Promise<void> | undefined;

  constructor(private readonly task: () => Promise<void>) {}

  run(): Promise<void> {
    if (this.running) {
      this.again = true;
      return this.running;
    }
    this.running = this.loop();
    return this.running;
  }

  private async loop(): Promise<void> {
    try {
      do {
        this.again = false;
        try {
          await this.task();
        } catch {
          // task reports its own failures.
        }
      } while (this.again);
    } finally {
      this.running = undefined;
    }
  }
}

/** The turn command for a number of ticks: {direction} by sign, {step} by size. */
export function turnArgv(template: Argv, directions: { left: string; right: string }, step: number, ticks: number): Argv {
  const direction = ticks < 0 ? directions.left : directions.right;
  const amount = String(Math.round(step * Math.abs(ticks) * 1000) / 1000);
  return template.map((a) => a.replaceAll("{direction}", direction).replaceAll("{step}", amount));
}

// The Stream Deck +: found, opened and opened again after an unplug. It
// keeps the last image of every key and LCD segment, so a deck that comes
// back gets them all at once.

import { listStreamDecks, openStreamDeck, type StreamDeck } from "@elgato-stream-deck/node";
import { DIAL_COUNT, KEY_COUNT } from "./config.ts";
import { log } from "./log.ts";
import { rasterize } from "./render/raster.ts";
import { LCD } from "./render/theme.ts";

export interface Input {
  keyDown(index: number): void;
  dialPress(index: number): void;
  dialTurn(index: number, ticks: number): void;
}

export interface Surface {
  drawKey(index: number, svg: string): void;
  drawPanel(index: number, svg: string): void;
}

const POLL_MS = 2000;

export class Deck implements Surface {
  private deck: StreamDeck | undefined;
  private readonly keys: (string | undefined)[] = Array(KEY_COUNT).fill(undefined);
  private readonly panels: (string | undefined)[] = Array(DIAL_COUNT).fill(undefined);
  private stopped = false;
  private wake: (() => void) | undefined;
  private told = false;
  private path = "";

  constructor(
    private readonly brightness: number,
    private readonly input: Input,
  ) {}

  drawKey(index: number, svg: string): void {
    if (this.keys[index] === svg) return;
    this.keys[index] = svg;
    void this.sendKey(index);
  }

  drawPanel(index: number, svg: string): void {
    if (this.panels[index] === svg) return;
    this.panels[index] = svg;
    void this.sendPanel(index);
  }

  private async sendKey(index: number): Promise<void> {
    const deck = this.deck;
    const svg = this.keys[index];
    if (!deck || svg === undefined) return;
    try {
      await deck.fillKeyBuffer(index, rasterize(svg).rgba, { format: "rgba" });
    } catch (e) {
      this.lost(e);
    }
  }

  private async sendPanel(index: number): Promise<void> {
    const deck = this.deck;
    const svg = this.panels[index];
    if (!deck || svg === undefined) return;
    const { rgba, width, height } = rasterize(svg);
    try {
      await deck.fillLcdRegion(0, index * LCD.segment, 0, rgba, { format: "rgba", width, height });
    } catch (e) {
      this.lost(e);
    }
  }

  private lost(e: unknown): void {
    if (!this.deck) return;
    log(`deck lost: ${e instanceof Error ? e.message : String(e)}`);
    const deck = this.deck;
    this.deck = undefined;
    deck.close().catch(() => {});
    this.wake?.();
  }

  /** Looks for the deck until it is found, and again whenever it goes. */
  async run(): Promise<void> {
    while (!this.stopped) {
      if (!this.deck) await this.connect();
      else await this.check();
      await new Promise<void>((resolve) => {
        this.wake = resolve;
        setTimeout(resolve, POLL_MS);
      });
      this.wake = undefined;
    }
  }

  // An unplugged deck does not always say so: look for it.
  private async check(): Promise<void> {
    const path = this.path;
    try {
      const found = await listStreamDecks();
      if (this.deck && !found.some((d) => d.path === path)) this.lost(new Error("unplugged"));
    } catch {
      // Try again next time.
    }
  }

  private async connect(): Promise<void> {
    let found: Awaited<ReturnType<typeof listStreamDecks>>;
    try {
      found = await listStreamDecks();
    } catch (e) {
      log(`cannot list decks: ${(e as Error).message}`);
      return;
    }
    const info = found.find((d) => d.model === "plus");
    if (!info) {
      if (!this.told)
        log(found.length ? `no Stream Deck +; found ${found.map((d) => d.model).join(", ")}` : "no Stream Deck + yet; waiting");
      this.told = true;
      return;
    }
    let deck: StreamDeck;
    try {
      deck = await openStreamDeck(info.path, { jpegOptions: { quality: 100 } });
    } catch (e) {
      // Busy: another program, StreamController or Companion, holds it.
      if (!this.told) log(`cannot open the deck at ${info.path}: ${(e as Error).message}. Is another program using it?`);
      this.told = true;
      return;
    }
    this.told = false;
    log(`deck ${info.serialNumber ?? ""} at ${info.path}`);
    deck.on("error", (e) => this.lost(e));
    deck.on("down", (control) => {
      if (control.type === "button") this.input.keyDown(control.index);
      else if (control.type === "encoder") this.input.dialPress(control.index);
    });
    deck.on("rotate", (control, amount) => this.input.dialTurn(control.index, amount));
    deck.on("lcdShortPress", (_control, position) => {
      const index = Math.floor(position.x / LCD.segment);
      if (index >= 0 && index < DIAL_COUNT) this.input.dialPress(index);
    });
    try {
      await deck.clearPanel();
      await deck.setBrightness(this.brightness);
    } catch (e) {
      log(`deck setup failed: ${(e as Error).message}`);
      await deck.close().catch(() => {});
      return;
    }
    this.deck = deck;
    this.path = info.path;
    await Promise.all([...this.keys.map((_, i) => this.sendKey(i)), ...this.panels.map((_, i) => this.sendPanel(i))]);
  }

  /** Clears the deck and lets it go. */
  async stop(): Promise<void> {
    this.stopped = true;
    this.wake?.();
    const deck = this.deck;
    this.deck = undefined;
    if (!deck) return;
    try {
      await deck.clearPanel();
    } catch {
      // It may be gone already.
    }
    await deck.close().catch(() => {});
  }
}

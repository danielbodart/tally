// The engine: what each key and dial shows, and what it does. It knows
// nothing of the hardware; the deck (or a test) gives it a surface to draw
// on and calls it on input.

import { ArtCache } from "./art.ts";
import { AtemFadeToBlack, type FtbState } from "./atem.ts";
import { Serial, TickCoalescer, turnArgv } from "./coalesce.ts";
import type { AtemKey, CommandKey, Config, Dial, Face, MediaKey, Status, Trigger } from "./config.ts";
import type { Input, Surface } from "./deck.ts";
import { type Result, type Runner, show } from "./exec.ts";
import { log } from "./log.ts";
import { mediaFace, runStatus, showStatus } from "./media.ts";
import { blankKeySvg, type KeyArea, type KeyFace, keyImage } from "./render/key.ts";
import { type PanelView, panelSvg } from "./render/panel.ts";
import { WARN } from "./render/theme.ts";
import { parseBalance, parseLevel, parseTrack, selectFace, type Track } from "./state.ts";

export const WARN_MS = 1500;

export interface TriggerSource {
  on(trigger: Trigger, listener: () => void): void;
}

export interface FadeToBlack {
  readonly state: FtbState;
  start(): void;
  toggle(): Promise<void>;
  stop(): Promise<void>;
}

export type AtemFactory = (host: string, onChange: () => void) => FadeToBlack;

export const ATEM_FACES: Record<FtbState, Face> = {
  live: { sub: "Live", tone: "idle" },
  black: { sub: "Black", tone: "alert" },
  transition: { sub: "Fading", tone: "pending" },
  offline: { sub: "Offline", tone: "dim" },
};

/** What a failed command logs: once, and again only when it says something new. */
class Reporter {
  private last = "";
  report(what: string, argv: string[], r: Result): void {
    const msg = `${what}: ${show(argv)} exited ${r.code}${r.stderr.trim() ? `: ${r.stderr.trim().split("\n").at(-1)}` : ""}`;
    if (msg !== this.last) log(msg);
    this.last = msg;
  }
  ok(): void {
    this.last = "";
  }
}

abstract class Control {
  protected warnTimer: ReturnType<typeof setTimeout> | undefined;
  protected warning = false;

  protected warn(): void {
    this.warning = true;
    if (this.warnTimer) clearTimeout(this.warnTimer);
    this.warnTimer = setTimeout(() => {
      this.warning = false;
      this.draw();
    }, WARN_MS);
    this.draw();
  }

  abstract draw(): void;

  stop(): void {
    if (this.warnTimer) clearTimeout(this.warnTimer);
  }
}

class CommandKeyControl extends Control {
  private stdout: string | undefined;
  private readonly status = new Reporter();
  readonly refresh: Serial;

  constructor(
    private readonly index: number,
    private readonly key: CommandKey,
    private readonly surface: Surface,
    private readonly runner: Runner,
    private readonly area: KeyArea,
  ) {
    super();
    this.refresh = new Serial(async () => {
      const status = this.key.status;
      if (!status) return;
      const r = await runStatus(status, this.runner);
      if (r.code !== 0) this.status.report(`key ${this.index} status`, showStatus(status), r);
      else this.status.ok();
      this.stdout = r.stdout;
      this.draw();
    });
  }

  face(): KeyFace {
    return selectFace(this.key.face, this.key.states, this.stdout);
  }

  draw(): void {
    this.surface.drawKey(this.index, keyImage({ ...this.face(), warn: this.warning }, this.area));
  }

  async press(): Promise<void> {
    const argv = this.key.press;
    if (argv) {
      const r = await this.runner(argv);
      if (r.code !== 0) {
        new Reporter().report(`key ${this.index} press`, argv, r);
        this.warn();
      }
    }
    await this.refresh.run();
  }
}

class AtemKeyControl extends Control {
  readonly atem: FadeToBlack;

  constructor(
    private readonly index: number,
    private readonly key: AtemKey,
    private readonly surface: Surface,
    factory: AtemFactory,
    private readonly area: KeyArea,
  ) {
    super();
    this.atem = factory(key.host, () => this.draw());
  }

  face(state: FtbState = this.atem.state): KeyFace {
    const base: Face = { icon: "fade-to-black", label: "Fade to black", ...this.key.face };
    const s = { ...ATEM_FACES[state], ...this.key.states[state] };
    return selectFace(base, { [state]: s }, state);
  }

  draw(): void {
    this.surface.drawKey(this.index, keyImage({ ...this.face(), warn: this.warning }, this.area));
  }

  async press(): Promise<void> {
    try {
      await this.atem.toggle();
    } catch (e) {
      log(`key ${this.index}: ${(e as Error).message}`);
      this.warn();
    }
  }
}

class MediaKeyControl extends Control {
  private track: Track | undefined;
  private readonly status = new Reporter();
  readonly refresh: Serial;

  constructor(
    private readonly index: number,
    private readonly key: MediaKey,
    private readonly surface: Surface,
    private readonly runner: Runner,
    private readonly area: KeyArea,
    private readonly art: ArtCache,
  ) {
    super();
    this.refresh = new Serial(async () => {
      const r = await runStatus(this.key.status, this.runner);
      if (r.code !== 0) this.status.report(`key ${this.index} status`, showStatus(this.key.status), r);
      else this.status.ok();
      this.track = parseTrack(r.stdout, this.key.hosts);
      this.draw();
      // The cover comes later; the face without it shows until then.
      const url = this.track?.art;
      if (this.key.art && url && this.art.peek(url) === undefined) {
        void this.art.get(url).then((cover) => {
          if (cover && this.track?.art === url) this.draw();
        });
      }
    });
  }

  face(): KeyFace {
    const url = this.track?.art;
    return mediaFace(this.key, this.track, url ? this.art.peek(url) : undefined);
  }

  draw(): void {
    this.surface.drawKey(this.index, keyImage({ ...this.face(), warn: this.warning }, this.area));
  }

  async press(): Promise<void> {
    const argv = this.key.press;
    if (argv) {
      const r = await this.runner(argv);
      if (r.code !== 0) {
        new Reporter().report(`key ${this.index} press`, argv, r);
        this.warn();
      }
    }
    await this.refresh.run();
  }
}

class DialControl extends Control {
  private stdout: string | undefined;
  private track: Track | undefined;
  private trackAt = 0;
  private ticker: ReturnType<typeof setInterval> | undefined;
  private readonly status = new Reporter();
  readonly refresh: Serial;
  readonly turns: TickCoalescer;

  constructor(
    private readonly index: number,
    private readonly dial: Dial,
    private readonly surface: Surface,
    private readonly runner: Runner,
    private readonly now: () => number = Date.now,
  ) {
    super();
    this.refresh = new Serial(async () => {
      const status = this.dial.status;
      if (!status) return;
      const r = await runStatus(status, this.runner);
      if (r.code !== 0) this.status.report(`dial ${this.index} status`, showStatus(status), r);
      else this.status.ok();
      this.accept(r.stdout, true);
    });
    this.turns = new TickCoalescer(async (ticks) => {
      if (!this.dial.turn) return;
      await this.act(turnArgv(this.dial.turn, this.dial.directions, this.dial.step, ticks), "turn");
    });
  }

  /** Takes a command's output as the new state if the panel can read it. */
  private accept(stdout: string, always: boolean): boolean {
    const p = this.dial.panel;
    const readable =
      p.kind === "level"
        ? parseLevel(stdout) !== undefined
        : p.kind === "balance"
          ? parseBalance(stdout) !== undefined
          : p.kind === "now-playing"
            ? parseTrack(stdout, p.hosts) !== undefined
            : false;
    if (!readable && !always) return false;
    this.stdout = stdout;
    if (p.kind === "now-playing") {
      this.track = parseTrack(stdout, p.hosts);
      this.trackAt = this.now();
      this.tick();
    }
    this.draw();
    return true;
  }

  // The progress bar moves once a second while something plays.
  private tick(): void {
    const playing = this.track?.status === "playing" && this.track.length !== undefined;
    if (playing && !this.ticker) this.ticker = setInterval(() => this.draw(), 1000);
    if (!playing && this.ticker) {
      clearInterval(this.ticker);
      this.ticker = undefined;
    }
  }

  private async act(argv: string[], what: string): Promise<void> {
    const r = await this.runner(argv);
    if (r.code !== 0) {
      new Reporter().report(`dial ${this.index} ${what}`, argv, r);
      this.warn();
    }
    // The helpers print the new state; if this one did not, ask.
    if (!this.accept(r.stdout, false)) await this.refresh.run();
  }

  async press(): Promise<void> {
    if (this.dial.press) await this.act(this.dial.press, "press");
  }

  view(): PanelView {
    const p = this.dial.panel;
    switch (p.kind) {
      case "blank":
        return { kind: "blank" };
      case "level": {
        const l = parseLevel(this.stdout);
        return { kind: "level", label: p.label, value: l?.value, muted: l?.muted, badge: p.badge, color: p.color };
      }
      case "balance":
        return {
          kind: "balance",
          left: p.left,
          right: p.right,
          position: parseBalance(this.stdout),
          leftColor: p.leftColor,
          rightColor: p.rightColor,
        };
      case "now-playing": {
        const t = this.track;
        if (!t) return { kind: "now-playing" };
        let progress: number | undefined;
        if (t.length !== undefined && t.position !== undefined) {
          const elapsed = t.status === "playing" ? (this.now() - this.trackAt) / 1000 : 0;
          progress = Math.min(1, (t.position + elapsed) / t.length);
        }
        return { kind: "now-playing", track: { status: t.status, source: t.source, title: t.title, artist: t.artist, progress } };
      }
    }
  }

  svg(): string {
    const svg = panelSvg(this.view(), this.index === 3);
    if (!this.warning) return svg;
    return svg.replace(
      /<\/svg>$/,
      `<rect x="1" y="1" width="198" height="98" rx="4" fill="none" stroke="${WARN}" stroke-width="2"/></svg>`,
    );
  }

  draw(): void {
    this.surface.drawPanel(this.index, this.svg());
  }

  override stop(): void {
    super.stop();
    if (this.ticker) clearInterval(this.ticker);
  }
}

export class Engine implements Input {
  private readonly keys: (CommandKeyControl | AtemKeyControl | MediaKeyControl | undefined)[];
  private readonly configKeys: Config["keys"];
  private readonly configDials: Config["dials"];
  private readonly dials: (DialControl | undefined)[];

  constructor(
    config: Config,
    private readonly surface: Surface,
    runner: Runner,
    private readonly triggers: TriggerSource,
    atem: AtemFactory = (host, onChange) => new AtemFadeToBlack(host, onChange),
    art: ArtCache = new ArtCache(),
  ) {
    this.keys = config.keys.map((k, i) => {
      if (!k) return undefined;
      if (k.kind === "command") return new CommandKeyControl(i, k, surface, runner, config.keyArea);
      if (k.kind === "media") return new MediaKeyControl(i, k, surface, runner, config.keyArea, art);
      return new AtemKeyControl(i, k, surface, atem, config.keyArea);
    });
    this.dials = config.dials.map((d, i) => (d ? new DialControl(i, d, surface, runner) : undefined));
    this.configKeys = config.keys;
    this.configDials = config.dials;
  }

  start(): void {
    for (const [i, k] of this.keys.entries()) {
      if (!k) {
        this.surface.drawKey(i, blankKeySvg());
        continue;
      }
      k.draw();
      if (k instanceof AtemKeyControl) {
        k.atem.start();
        continue;
      }
      this.follow(k.refresh, this.configKeys[i] as CommandKey | MediaKey);
    }
    for (const [i, d] of this.dials.entries()) {
      if (!d) {
        this.surface.drawPanel(i, panelSvg({ kind: "blank" }, i === 3));
        continue;
      }
      d.draw();
      this.follow(d.refresh, this.configDials[i] as Dial);
    }
  }

  private follow(refresh: Serial, cfg: { status?: Status; refresh: Trigger[] }): void {
    if (!cfg.status) return;
    void refresh.run();
    for (const t of cfg.refresh) this.triggers.on(t, () => void refresh.run());
  }

  keyDown(index: number): void {
    void this.keys[index]?.press();
  }

  dialPress(index: number): void {
    void this.dials[index]?.press();
  }

  dialTurn(index: number, ticks: number): void {
    this.dials[index]?.turns.add(ticks);
  }

  async stop(): Promise<void> {
    for (const d of this.dials) d?.stop();
    for (const k of this.keys) {
      k?.stop();
      if (k instanceof AtemKeyControl) await k.atem.stop();
    }
  }
}

// The fade-to-black state of a Blackmagic ATEM, and a toggle for it.
// atem-connection reconnects by itself; this only reports what it sees.

import { Atem } from "atem-connection";
import { log } from "./log.ts";

export type FtbState = "offline" | "live" | "black" | "transition";

export class AtemFadeToBlack {
  private readonly atem = new Atem({ disableMultithreaded: true, disableExitHandlers: true });
  state: FtbState = "offline";

  constructor(
    readonly host: string,
    private readonly onChange: (state: FtbState) => void,
  ) {
    this.atem.on("connected", () => {
      log(`atem ${host}: connected`);
      this.update();
    });
    this.atem.on("disconnected", () => {
      log(`atem ${host}: disconnected`);
      this.set("offline");
    });
    this.atem.on("stateChanged", () => this.update());
    this.atem.on("error", (e) => log(`atem ${host}: ${e}`));
  }

  start(): void {
    this.atem.connect(this.host).catch((e) => log(`atem ${this.host}: ${(e as Error).message}`));
  }

  private update(): void {
    const ftb = this.atem.state?.video.mixEffects[0]?.fadeToBlack;
    if (!ftb) this.set("offline");
    else this.set(ftb.inTransition ? "transition" : ftb.isFullyBlack ? "black" : "live");
  }

  private set(state: FtbState): void {
    if (state === this.state) return;
    this.state = state;
    this.onChange(state);
  }

  async toggle(): Promise<void> {
    if (this.state === "offline") throw new Error(`atem ${this.host} is offline`);
    await this.atem.fadeToBlack(0);
  }

  async stop(): Promise<void> {
    await this.atem.disconnect().catch(() => {});
    await this.atem.destroy().catch(() => {});
  }
}

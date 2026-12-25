// tally: a Stream Deck + daemon, configured from one JSON file.

import { calibrate, calibrationImage, keyAreaJson } from "./calibrate.ts";
import { type Config, ConfigError, loadConfig, parseKeyArea } from "./config.ts";
import { Deck } from "./deck.ts";
import { Engine } from "./engine.ts";
import { run } from "./exec.ts";
import { log } from "./log.ts";
import { png } from "./render/raster.ts";
import { renderAll } from "./render.ts";
import { Triggers } from "./triggers.ts";

declare const TALLY_VERSION: string | undefined;
export const version = typeof TALLY_VERSION === "string" ? TALLY_VERSION : "development";

const USAGE = `usage:
  tally --config FILE                       run the daemon
  tally check --config FILE                 check the config and exit
  tally render --config FILE --out DIR [--live] [--faces]
                                            draw every face as PNG files
  tally calibrate [--config FILE] [--inset N] [--offset-x N] [--offset-y N] [--out DIR]
                                            show the test pattern on every key
  tally --version`;

function flag(args: string[], name: string): string | undefined {
  const i = args.indexOf(name);
  if (i < 0) return undefined;
  const v = args[i + 1];
  if (v === undefined || v.startsWith("--")) usage(`${name} needs a value`);
  return v;
}

function usage(message?: string): never {
  if (message) log(`tally: ${message}`);
  log(USAGE);
  process.exit(2);
}

async function daemon(path: string): Promise<void> {
  const config = await loadConfig(path);
  log(`tally ${version}`);
  const triggers = new Triggers();
  let engine: Engine | undefined;
  const deck = new Deck(config.brightness, {
    keyDown: (i) => engine?.keyDown(i),
    dialPress: (i) => engine?.dialPress(i),
    dialTurn: (i, t) => engine?.dialTurn(i, t),
  });
  engine = new Engine(config, deck, run, triggers);
  let stopping = false;
  const stop = async (signal: string) => {
    if (stopping) return;
    stopping = true;
    log(`${signal}: clearing the deck`);
    triggers.stop();
    await engine?.stop();
    await deck.stop();
    log("stopped");
    process.exit(0);
  };
  process.on("SIGINT", () => void stop("SIGINT"));
  process.on("SIGTERM", () => void stop("SIGTERM"));
  engine.start();
  await deck.run();
}

async function main(args: string[]): Promise<void> {
  if (args.includes("--version")) {
    console.log(version);
    return;
  }
  if (args.includes("--help") || args.includes("-h")) {
    console.log(USAGE);
    return;
  }
  const command = args[0] && !args[0].startsWith("--") ? args[0] : "run";
  if (command === "calibrate") return calibrateCommand(args);
  const config = flag(args, "--config") ?? usage("--config is required");
  switch (command) {
    case "run":
      return daemon(config);
    case "check":
      await loadConfig(config);
      console.log(`${config}: ok`);
      return;
    case "render": {
      const out = flag(args, "--out") ?? usage("render needs --out DIR");
      const { files } = await renderAll(await loadConfig(config), out, args.includes("--live") ? run : undefined, {
        faces: args.includes("--faces"),
      });
      console.log(`wrote ${files.length} files to ${out}`);
      return;
    }
    default:
      usage(`'${command}' is not a command`);
  }
}

async function calibrateCommand(args: string[]): Promise<void> {
  const path = flag(args, "--config");
  const config: Config | undefined = path ? await loadConfig(path) : undefined;
  const base = config?.keyArea ?? { inset: 0, x: 0, y: 0 };
  const number = (name: string, fallback: number) => {
    const v = flag(args, name);
    return v === undefined ? fallback : Number(v);
  };
  const area = parseKeyArea(
    { inset: number("--inset", base.inset), offset: { x: number("--offset-x", base.x), y: number("--offset-y", base.y) } },
    "calibrate",
  );
  const out = flag(args, "--out");
  if (out) {
    await Bun.write(`${out}/calibrate.png`, png(calibrationImage(area), 4));
    console.log(`${keyAreaJson(area)}\nwrote ${out}/calibrate.png`);
    return;
  }
  return calibrate(config, area);
}

main(process.argv.slice(2)).catch((e) => {
  log(e instanceof ConfigError ? `tally: ${e.message}` : `tally: ${(e as Error).stack ?? e}`);
  process.exit(1);
});

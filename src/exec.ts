// Runs the commands of the config. They get the daemon's environment,
// less the library path the Nix wrapper adds for the deck's native code.

export interface Result {
  code: number;
  stdout: string;
  stderr: string;
}

export type Runner = (argv: string[]) => Promise<Result>;

export function childEnv(env: Record<string, string | undefined> = process.env): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(env)) if (v !== undefined) out[k] = v;
  const added = env.TALLY_LIBRARY_PATH;
  if (added !== undefined) {
    const drop = new Set(added.split(":"));
    const kept = (env.LD_LIBRARY_PATH ?? "").split(":").filter((p) => p && !drop.has(p));
    if (kept.length) out.LD_LIBRARY_PATH = kept.join(":");
    else delete out.LD_LIBRARY_PATH;
    delete out.TALLY_LIBRARY_PATH;
  }
  return out;
}

export const run: Runner = async (argv) => {
  try {
    const p = Bun.spawn(argv, { stdin: "ignore", stdout: "pipe", stderr: "pipe", env: childEnv() });
    const [stdout, stderr, code] = await Promise.all([new Response(p.stdout).text(), new Response(p.stderr).text(), p.exited]);
    return { code, stdout, stderr };
  } catch (e) {
    return { code: 127, stdout: "", stderr: (e as Error).message };
  }
};

/** A command as a shell would show it, for the log. */
export function show(argv: string[]): string {
  return argv.map((a) => (/^[\w@%+=:,./-]+$/.test(a) ? a : `'${a.replaceAll("'", "'\\''")}'`)).join(" ");
}

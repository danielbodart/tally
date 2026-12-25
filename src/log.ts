// Log lines go to stderr, which the journal keeps.

export function log(message: string): void {
  process.stderr.write(`${message}\n`);
}

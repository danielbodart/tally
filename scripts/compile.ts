// Compiles tally to one executable for a Linux architecture, with its
// native code inside: node-hid's hidraw build and resvg's.
//
// usage: bun scripts/compile.ts VERSION x64|arm64 OUTFILE
//
// Both packages choose their native file at run time, by a path that is
// worked out then, so the bundler cannot see it, and the binary would look
// for it in node_modules of the machine that built it. The plugin below
// gives each a plain require of the file for the target instead, which the
// bundler puts into the binary. atem-connection loads its socket class the
// same way, through threadedclass, by a path relative to its own file.
//
// Two optional native packages are left out. jpeg-turbo needs a shared
// library beside its native file, which the binary cannot carry; the deck
// library then uses jpeg-js, which is plain JavaScript. freetype2 draws
// text for an ATEM's multiview labels, which tally does not use.

import type { BunPlugin } from "bun";

const [version, arch, outfile] = process.argv.slice(2);
if (!version || (arch !== "x64" && arch !== "arm64") || !outfile) {
  console.error("usage: bun scripts/compile.ts VERSION x64|arm64 OUTFILE");
  process.exit(2);
}

const hid = `./prebuilds/HID_hidraw-linux-${arch}/node-napi-v4.node`;
const resvg = `@resvg/resvg-js-linux-${arch}-gnu/resvgjs.linux-${arch}-gnu.node`;
const loader = 'binding = require("pkg-prebuilds/bindings")(__dirname, options);';
const threaded = "require(msg.modulePath)";
const resolve = "pathToModule = require.resolve(absPathToModule);";
const socket = 'require("atem-connection/dist/lib/atemSocketChild")';

const natives: BunPlugin = {
  name: "tally-natives",
  setup(build) {
    build.onLoad({ filter: /node-hid[/\\]nodehid\.js$/ }, async (args) => {
      const source = await Bun.file(args.path).text();
      if (!source.includes(loader)) throw new Error(`node-hid changed: ${args.path} has no "${loader}"`);
      return { contents: source.replace(loader, `binding = require(${JSON.stringify(hid)});`), loader: "js" };
    });
    build.onLoad({ filter: /threadedclass[/\\]dist[/\\]child-process[/\\]worker\.js$/ }, async (args) => {
      const source = await Bun.file(args.path).text();
      if (!source.includes(threaded)) throw new Error(`threadedclass changed: ${args.path} has no "${threaded}"`);
      const fixed = `(/atemSocketChild(\\.js)?$/.test(msg.modulePath) ? ${socket} : ${threaded})`;
      return { contents: source.replace(threaded, fixed), loader: "js" };
    });
    build.onLoad({ filter: /threadedclass[/\\]dist[/\\]parent-process[/\\]threadedClass\.js$/ }, async (args) => {
      const source = await Bun.file(args.path).text();
      if (!source.includes(resolve)) throw new Error(`threadedclass changed: ${args.path} has no "${resolve}"`);
      const fixed = `pathToModule = /atemSocketChild$/.test(absPathToModule) ? absPathToModule : require.resolve(absPathToModule);`;
      return { contents: source.replace(resolve, fixed), loader: "js" };
    });
    build.onLoad({ filter: /@julusian[/\\](jpeg-turbo|freetype2)[/\\]index\.js$/ }, () => ({
      contents: "module.exports = {};",
      loader: "js",
    }));
    build.onLoad({ filter: /@resvg[/\\]resvg-js[/\\]js-binding\.js$/ }, () => ({
      contents: `module.exports = require(${JSON.stringify(resvg)});`,
      loader: "js",
    }));
  },
};

const result = await Bun.build({
  entrypoints: ["src/main.ts"],
  compile: { target: `bun-linux-${arch}`, outfile },
  define: { TALLY_VERSION: JSON.stringify(version) },
  minify: true,
  sourcemap: "none",
  plugins: [natives],
});
if (!result.success) {
  for (const l of result.logs) console.error(l);
  process.exit(1);
}

// A path into this checkout means a file found at run time, by a path
// worked out at build time: it is there on this machine and nowhere else.
// threadedclass's is only a name now (see above).
const here = `${process.cwd()}/node_modules/`;
const allowed = new Set([`${here}atem-connection/dist/lib`]);
const binary = await Bun.file(outfile).text();
const found = new Set<string>();
for (let i = binary.indexOf(here); i >= 0; i = binary.indexOf(here, i + 1)) {
  const m = /^[^"'`\s\0]*/.exec(binary.slice(i, i + 300));
  if (m && !allowed.has(m[0])) found.add(m[0]);
}
if (found.size) {
  console.error(`${outfile} would load these at run time, from this machine:\n  ${[...found].join("\n  ")}`);
  process.exit(1);
}

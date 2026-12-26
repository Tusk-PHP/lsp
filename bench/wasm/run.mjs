// Runs the WebAssembly build under Node, in the two ways VS Code's web
// extension does that matter to the server: its memory can't grow past 512 MB,
// and a read of stdin with nothing to read returns at once, so the module's
// one thread goes on with its background work.
//
//   node bench/wasm/run.mjs <module.wasm> <workspace> [arguments]
//
// Use Node 24 or later: 22 crashes while the server indexes.
import { readFileSync } from "node:fs";
import { WASI } from "node:wasi";

const MAX_PAGES = 8192; // 512 MB at 64 KB a page

// withMemoryLimit declares a maximum for the module's memory: Go declares
// none, so it could grow to 4 GB.
function withMemoryLimit(bits, maxPages) {
  let at = 8; // after the magic number and the version
  const number = () => {
    let value = 0;
    for (let shift = 0; ; shift += 7) {
      const byte = bits[at++];
      value += (byte & 0x7f) * 2 ** shift;
      if (!(byte & 0x80)) return value;
    }
  };
  const encoded = (value) => {
    const bytes = [];
    do {
      const rest = Math.floor(value / 128);
      bytes.push((value % 128) | (rest ? 0x80 : 0));
      value = rest;
    } while (value);
    return bytes;
  };
  while (at < bits.length) {
    const start = at;
    const id = bits[at++];
    const size = number();
    const end = at + size;
    if (id === 5) {
      const count = number();
      const flags = number();
      const min = number();
      if (count !== 1 || flags !== 0 || min > maxPages) break;
      const body = [1, 1, ...encoded(min), ...encoded(maxPages)];
      return Buffer.concat([bits.subarray(0, start), Buffer.from([5, ...encoded(body.length), ...body]), bits.subarray(end)]);
    }
    at = end;
  }
  throw new Error("this module's memory can't be limited");
}

const [module, workspace, ...args] = process.argv.slice(2);
const wasi = new WASI({ version: "preview1", args: ["tusk-php", ...args], env: {}, preopens: { [workspace]: workspace } });
const compiled = await WebAssembly.compile(withMemoryLimit(readFileSync(module), MAX_PAGES));
process.exitCode = wasi.start(await WebAssembly.instantiate(compiled, wasi.getImportObject()));

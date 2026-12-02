// Parses .rec files off the page's main thread with the WebAssembly build of r6-dissect.
// Message in: {id, buffer: ArrayBuffer, movement: boolean}. Out: {id, json: string} or {id, error: string}.
"use strict";

let ready = null;
const V = self.location.search; // ?v=<commit> on the Pages build (see viewer.js)

function load() {
  if (!ready) {
    ready = (async () => {
      try {
        importScripts(`wasm_exec.js${V}`);
      } catch (_) {
        throw new Error("wasm_exec.js is missing: run scripts/build-wasm.sh, or open a JSON export");
      }
      const res = await fetch(`r6-dissect.wasm${V}`);
      if (!res.ok) throw new Error("r6-dissect.wasm is missing: run scripts/build-wasm.sh, or open a JSON export");
      const go = new self.Go();
      const { instance } = await WebAssembly.instantiate(await res.arrayBuffer(), go.importObject);
      go.run(instance);
      return self.r6dissect;
    })();
  }
  return ready;
}

self.onmessage = async (e) => {
  const { id, buffer, movement } = e.data;
  try {
    const api = await load();
    const out = api.parse(new Uint8Array(buffer), movement !== false);
    if (out instanceof Error) throw out;
    self.postMessage({ id, json: out });
  } catch (err) {
    self.postMessage({ id, error: String((err && err.message) || err) });
  }
};

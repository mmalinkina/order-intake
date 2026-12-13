importScripts("wasm_exec.js");

const go = new Go();
const runtime = fetch("order-intake.wasm").then(async (response) => {
  if (!response.ok) throw new Error("Could not load the Go demo");
  const { instance } = await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
  go.run(instance).catch((error) => { throw error; });
});

self.addEventListener("message", async ({ data }) => {
  try {
    await runtime;
    const result = data.file
      ? extractOrder(new Uint8Array(data.file))
      : exportOrder(JSON.stringify(data.decisions));
    self.postMessage(JSON.parse(result));
  } catch (error) {
    self.postMessage({ error: error.message });
  }
});

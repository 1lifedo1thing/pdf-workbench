importScripts("./__PDFIUM_HOST__");

async function loadWasm(name) {
  const response = await fetch("./" + name);
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  return response;
}

async function startBrowserPDFium(module) {
  if (module === null || typeof OffscreenCanvas === "undefined") return null;
  try {
    if (!module) module = await WebAssembly.compile(await (await loadWasm("__PDFIUM_WASM__")).arrayBuffer());
    return await browserPDFium(module);
  } catch (error) {
    console.debug("Using the preview fallback", error);
    return null;
  }
}

async function startFallback(input) {
  importScripts("./__WASM_EXEC__");
  const go = new Go();
  go.exit = (code) => {
    if (code !== 0) self.postMessage({ error: "engineCrashed", fatal: true });
  };
  const [response, pdfium] = await Promise.all([loadWasm("__PREVIEW_WASM__"), loadWasm("__PDFIUM_WASM__")]);
  const [{ instance }, module] = await Promise.all([
    typeof WebAssembly.instantiateStreaming === "function" && response.headers.get("Content-Type")?.split(";")[0] === "application/wasm"
      ? WebAssembly.instantiateStreaming(response, go.importObject)
      : response.arrayBuffer().then((bytes) => WebAssembly.instantiate(bytes, go.importObject)),
    pdfium.arrayBuffer(),
  ]);
  self.pdfPreviewInput = input;
  self.pdfPreviewModule = module;
  await go.run(instance);
}

let startEngine;
const engine = new Promise((resolve) => { startEngine = resolve; });

self.onmessage = async ({ data }) => {
  if ("module" in data) {
    startEngine(startBrowserPDFium(data.module));
    return;
  }
  try {
    const direct = await engine;
    self.onmessage = null;
    if (!direct) {
      await startFallback(data.input);
      return;
    }

    const pages = direct.open(data.input);
    if (pages < 1) {
      self.postMessage({ error: "invalidPDF", fatal: true });
      return;
    }
    self.onmessage = async ({ data: { page, side } }) => {
      try {
        const rendered = await direct.render(page, { side });
        self.postMessage(rendered, [rendered.image]);
      } catch (error) {
        console.error(error);
        self.postMessage({ error: "previewFailed" });
      }
    };
    self.postMessage({ pages });
  } catch (error) {
    console.error(error);
    self.postMessage({ error: "engineLoadFailed", fatal: true });
  }
};

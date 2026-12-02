self.onmessage = async ({ data: { input, module } }) => {
  self.onmessage = null;
  try {
    importScripts("./__WASM_EXEC__");
    const go = new Go();
    go.exit = (code) => {
      if (code !== 0) self.postMessage({ error: "engineCrashed", fatal: true });
    };
    let instance;
    if (module) {
      instance = await WebAssembly.instantiate(module, go.importObject);
    } else {
      const response = await fetch("./__PREVIEW_WASM__");
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      ({ instance } = response.headers.get("Content-Type")?.split(";")[0] === "application/wasm"
        ? await WebAssembly.instantiateStreaming(response, go.importObject)
        : await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject));
    }
    self.pdfPreviewInput = input;
    await go.run(instance);
  } catch (error) {
    console.error(error);
    self.postMessage({ error: "engineLoadFailed", fatal: true });
  }
};

self.onmessage = async ({ data: task }) => {
  self.onmessage = null;
  try {
    const options = JSON.parse(task.options);
    const exportImages = options.tool === "pdf-to-images";
    let pdfium;
    if (exportImages) {
      const response = await fetch("./__PDFIUM_WASM__");
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      if (typeof OffscreenCanvas !== "undefined") {
        try {
          importScripts("./__PDFIUM_HOST__", "./__IMAGE_EXPORT__");
          const module = response.headers.get("Content-Type")?.split(";")[0] === "application/wasm"
            ? await WebAssembly.compileStreaming(response)
            : await WebAssembly.compile(await response.arrayBuffer());
          const pdf = await browserPDFium(module);
          try {
            const reply = await exportPDFImages(pdf, task.inputs, options.export);
            self.postMessage(reply, [reply.result]);
          } catch (error) {
            if (!error.code) console.error(error);
            self.postMessage({ error: error.code ?? "processingFailed" });
          }
          return;
        } catch (error) {
          console.debug("Using the Go PDF export fallback", error);
          const fallback = await fetch("./__PDFIUM_WASM__");
          if (!fallback.ok) throw new Error(`HTTP ${fallback.status}`);
          pdfium = await fallback.arrayBuffer();
        }
      } else {
        pdfium = await response.arrayBuffer();
      }
    }
    importScripts("./__WASM_EXEC__");
    const go = new Go();
    go.exit = (code) => {
      if (code !== 0) self.postMessage({ error: "engineCrashed" });
    };
    const url = "./__ENGINE_WASM__";
    async function binary(name) {
      const response = await fetch("./" + name);
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      return response.arrayBuffer();
    }

    const [response, font] = await Promise.all([
      fetch(url),
      options.tool === "add-watermark" && !options.watermark?.Image ? binary("__WATERMARK_FONT__") : undefined,
    ]);
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const { instance } = response.headers.get("Content-Type")?.split(";")[0] === "application/wasm"
      ? await WebAssembly.instantiateStreaming(response, go.importObject)
      : await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
    self.pdfTask = { ...task, pdfium, font };
    await go.run(instance);
  } catch (error) {
    console.error(error);
    self.postMessage({ error: "engineLoadFailed" });
  }
};

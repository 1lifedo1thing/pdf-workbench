self.onmessage = async ({ data: task }) => {
  self.onmessage = null;
  try {
    const options = JSON.parse(task.options);
    const rasterPDF = options.tool === "redact-pdf" || options.tool === "ocr-pdf";
    const exportImages = options.tool === "pdf-to-images";
    const exportText = options.tool === "pdf-to-txt" || options.tool === "search-pdf";
    let pdfium;
    if (exportImages || exportText || rasterPDF) {
      const response = await fetch("./__PDFIUM_WASM__");
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      if (!exportImages || typeof OffscreenCanvas !== "undefined") {
        try {
          importScripts("./__PDFIUM_HOST__", "./__IMAGE_EXPORT__");
          const module = response.headers.get("Content-Type")?.split(";")[0] === "application/wasm"
            ? await WebAssembly.compileStreaming(response)
            : await WebAssembly.compile(await response.arrayBuffer());
          const pdf = await browserPDFium(module, { useCanvas: exportImages });
          if (rasterPDF) {
            const count = task.inputs.length === 1 ? pdf.open(task.inputs[0]) : 0;
            if (!count) {
              self.postMessage({ error: "invalidPDF" });
              return;
            }
            self.pdfContent = { pdf, count };
          } else {
            try {
              const reply = exportImages
                ? await exportPDFImages(pdf, task.inputs, options.export)
                : extractPDFText(pdf, task.inputs, options.tool === "search-pdf");
              self.postMessage(reply, [reply.result]);
            } catch (error) {
              if (!error.code) console.error(error);
              self.postMessage({ error: error.code ?? "processingFailed" });
            }
            return;
          }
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

    if (options.tool === "ocr-pdf") {
      const language = options.ocrLanguage;
      if (!["eng", "chi_sim", "chi_sim+eng"].includes(language)) {
        self.postMessage({ error: "invalidOptions" });
        return;
      }
      try {
        importScripts("./__OCR_HOST__");
        const [wasm, eng, chi] = await Promise.all([
          fetch("./__OCR_WASM__"),
          language !== "chi_sim" ? binary("__OCR_ENG__") : undefined,
          language !== "eng" ? binary("__OCR_CHI__") : undefined,
        ]);
        if (!wasm.ok) throw new Error(`HTTP ${wasm.status}`);
        self.pdfOCR = await initializePDFOCR(wasm, language, eng, chi);
      } catch (error) {
        console.error(error);
        self.postMessage({ error: "ocrUnavailable" });
        return;
      }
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

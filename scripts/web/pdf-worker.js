// docx2pdf-go takes a font path. Expose the packaged font within this Worker.
function mountFont(buffer) {
  const name = "/pdf-workbench-font.ttf";
  const bytes = new Uint8Array(buffer);
  const fs = self.fs;
  const descriptors = new Map();
  let next = 3;
  const stat = {
    isDirectory: () => false,
    dev: 0, ino: 1, mode: 0o100444, nlink: 1, uid: 0, gid: 0, rdev: 0, size: bytes.length,
    blksize: 4096, blocks: Math.ceil(bytes.length / 512), atimeMs: 0, mtimeMs: 0, ctimeMs: 0,
  };
  function replace(method, resolves, run) {
    const original = fs[method].bind(fs);
    fs[method] = (first, ...args) => {
      if (resolves(first)) run(first, ...args);
      else original(first, ...args);
    };
  }
  replace("stat", (path) => path === name, (_, callback) => callback(null, stat));
  replace("open", (path) => path === name, (_, flags, _mode, callback) => {
    if (flags !== 0) {
      callback(Object.assign(new Error("Read-only font"), { code: "EROFS" }));
      return;
    }
    const fd = next++;
    descriptors.set(fd, 0);
    callback(null, fd);
  });
  const fontDescriptor = (fd) => descriptors.has(fd);
  replace("fstat", fontDescriptor, (_, callback) => callback(null, stat));
  replace("read", fontDescriptor, (fd, target, offset, length, position, callback) => {
    const start = position ?? descriptors.get(fd);
    const chunk = bytes.subarray(start, start + length);
    target.set(chunk, offset);
    if (position === null) descriptors.set(fd, start + chunk.length);
    callback(null, chunk.length);
  });
  replace("close", fontDescriptor, (fd, callback) => {
    descriptors.delete(fd);
    callback(null);
  });
}

self.onmessage = async ({ data: task }) => {
  self.onmessage = null;
  try {
    const options = JSON.parse(task.options);
    const directImage = new Map([["pdf-to-jpg", "jpeg"], ["pdf-to-png", "png"], ["pdf-to-tiff", "tiff"]]).get(options.tool);
    const imageExport = options.tool === "pdf-to-images" || directImage !== undefined;
    const tiff = imageExport && (directImage ?? options.export?.Kind) === "tiff";
    const invoices = options.tool === "invoice-to-excel";
    const lazyOCR = invoices || options.tool === "detect-pdf-tables" || options.tool === "search-pdf";
    const goPDFContent = lazyOCR || ["redact-pdf", "ocr-pdf", "pdf-to-html", "pdf-to-markdown", "pdf-to-rtf", "pdf-to-epub"].includes(options.tool) || tiff;
    const exportImages = imageExport && !tiff;
    const exportText = options.tool === "pdf-to-txt";
    let pdfium;
    if (exportImages || exportText || goPDFContent) {
      const response = await fetch("./__PDFIUM_WASM__");
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      if (!exportImages || typeof OffscreenCanvas !== "undefined") {
        try {
          importScripts("./__PDFIUM_HOST__", "./__IMAGE_EXPORT__");
          const module = response.headers.get("Content-Type")?.split(";")[0] === "application/wasm"
            ? await WebAssembly.compileStreaming(response)
            : await WebAssembly.compile(await response.arrayBuffer());
          const pdf = await browserPDFium(module, { useCanvas: exportImages });
          if (invoices) {
            self.pdfContent = { pdf };
          } else if (goPDFContent) {
            const count = task.inputs.length === 1 ? pdf.open(task.inputs[0]) : 0;
            if (!count) {
              self.postMessage({ error: "invalidPDF" });
              return;
            }
            self.pdfContent = { pdf, count };
          } else {
            try {
              const reply = exportImages
                ? await exportPDFImages(pdf, task.inputs, directImage ? { ...options.export, Kind: directImage } : options.export)
                : extractPDFText(pdf, task.inputs);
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
    const url = task.conversion || options.tool === "pdf-to-excel" ? "./__CONVERSION_WASM__" : "./__ENGINE_WASM__";
    async function binary(name) {
      const response = await fetch("./" + name);
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      return response.arrayBuffer();
    }

    if (lazyOCR || options.tool === "ocr-pdf") {
      const language = options.ocrLanguage || (lazyOCR ? "chi_sim+eng" : "");
      if (!["eng", "chi_sim", "chi_sim+eng"].includes(language)) {
        self.postMessage({ error: "invalidOptions" });
        return;
      }
      const initialize = async () => {
        importScripts("./__OCR_HOST__");
        const [wasm, eng, chi] = await Promise.all([
          fetch("./__OCR_WASM__"),
          language !== "chi_sim" ? binary("__OCR_ENG__") : undefined,
          language !== "eng" ? binary("__OCR_CHI__") : undefined,
        ]);
        if (!wasm.ok) throw new Error(`HTTP ${wasm.status}`);
        return initializePDFOCR(wasm, language, eng, chi);
      };
      if (lazyOCR) {
        self.openPDFOCR = async () => {
          try {
            return await initialize();
          } catch (error) {
            console.error(error);
            return null;
          }
        };
      } else {
        try {
          self.pdfOCR = await initialize();
        } catch (error) {
          console.error(error);
          self.postMessage({ error: "ocrUnavailable" });
          return;
        }
      }
    }

    const [response, font] = await Promise.all([
      fetch(url),
      task.conversion || (options.tool === "add-watermark" && !options.watermark?.Image)
        ? binary("__DOCUMENT_FONT__") : undefined,
    ]);
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    if (task.conversion) mountFont(font);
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

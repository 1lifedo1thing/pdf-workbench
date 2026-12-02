self.onmessage = async ({ data: inputs }) => {
  self.onmessage = null;
  try {
    importScripts("./__WASM_EXEC__");
    const go = new Go();
    go.exit = (code) => {
      if (code !== 0) self.postMessage({ error: "PDF 引擎意外退出，请重试。" });
    };
    const url = "./__ENGINE_WASM__";
    const response = await fetch(url);
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const { instance } = response.headers.get("Content-Type")?.split(";")[0] === "application/wasm"
      ? await WebAssembly.instantiateStreaming(response, go.importObject)
      : await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
    self.pdfInputs = inputs;
    await go.run(instance);
  } catch (error) {
    console.error(error);
    self.postMessage({ error: "PDF 引擎加载失败，请检查网络后重试。" });
  }
};

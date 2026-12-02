(() => {
  const base = new URL("./", document.currentScript.src);
  const resource = (name) => new URL(name, base);
  const pdfium = resource("__PDFIUM_WASM__");
  const engines = [
    resource("__ENGINE_WASM__"), resource("__PREVIEW_WASM__"), pdfium, resource("__DOCUMENT_FONT__"),
    resource("__CONVERSION_WASM__"),
    resource("__OCR_WASM__"), resource("__OCR_ENG__"), resource("__OCR_CHI__"),
  ];
  const workerURL = resource("__PDF_WORKER__");
  const previewURL = resource("__PREVIEW_WORKER__");
  let compiledPDFium;

  function previewModule() {
    if (!compiledPDFium) {
      compiledPDFium = fetch(pdfium).then(async (response) => {
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        if (typeof WebAssembly.compileStreaming === "function" && response.headers.get("Content-Type")?.split(";")[0] === "application/wasm") {
          return WebAssembly.compileStreaming(response);
        }
        return WebAssembly.compile(await response.arrayBuffer());
      }).catch((error) => {
        if (error instanceof WebAssembly.CompileError) return null;
        compiledPDFium = undefined;
        throw error;
      });
    }
    return compiledPDFium;
  }

  window.pdfWorkbench = {
    prepare(report) {
      let stopped = false;
      let running = false;
      let ready = false;

      async function cacheEngines() {
        if (stopped || running || ready) return;
        running = true;
        if (!navigator.serviceWorker) {
          for (const engine of engines) {
            fetch(engine, { priority: "low" }).then((response) => response.arrayBuffer()).catch(() => {});
          }
          return;
        }

        report("preparing");
        try {
          const serviceWorkers = navigator.serviceWorker;
          if (serviceWorkers.controller) {
            // An existing controller can serve the engine while an update check runs.
            serviceWorkers.register(resource("offline.js"), { updateViaCache: "none" }).catch(() => {});
          } else {
            const registration = await serviceWorkers.register(resource("offline.js"), { updateViaCache: "none" });
            await new Promise((resolve, reject) => {
              const installing = registration.installing;
              const check = () => {
                if (!serviceWorkers.controller && installing?.state !== "redundant") return;
                serviceWorkers.removeEventListener("controllerchange", check);
                installing?.removeEventListener("statechange", check);
                if (serviceWorkers.controller) resolve();
                else reject(new Error("Offline installation failed"));
              };
              serviceWorkers.addEventListener("controllerchange", check);
              installing?.addEventListener("statechange", check);
              check();
            });
          }
          await Promise.all(engines.map(async (engine) => {
            const response = await fetch(engine, {
              priority: "low",
              headers: { "X-PDF-Workbench-Prepare": "1" },
            });
            if (!response.ok || response.headers.get("X-PDF-Workbench-Cache") !== "ready") {
              throw new Error("Offline resource unavailable");
            }
          }));
          ready = true;
          if (!stopped) report("ready");
        } catch {
          if (!stopped) report("failed");
        } finally {
          running = false;
        }
      }

      window.addEventListener("online", cacheEngines);
      // Let the first app frame paint before downloading the engine.
      requestAnimationFrame(() => requestAnimationFrame(cacheEngines));
      return () => {
        stopped = true;
        window.removeEventListener("online", cacheEngines);
      };
    },

    generate(inputs, options, conversion, report) {
      let worker;
      let stopped = false;
      function stop() {
        if (stopped) return;
        stopped = true;
        worker?.terminate();
      }
      function finish(data) {
        if (stopped) return;
        stop();
        report(data);
      }
      function fail() {
        finish({ error: "engineStartFailed" });
      }

      try {
        worker = new Worker(workerURL);
        worker.onmessage = ({ data }) => {
          if (typeof data?.error === "string" || data?.result instanceof ArrayBuffer) finish(data);
          else if (Number.isInteger(data?.done) && Number.isInteger(data?.total)) report(data);
          else fail();
        };
        worker.onerror = fail;
        worker.onmessageerror = fail;
        worker.postMessage({ inputs, options, conversion }, inputs);
      } catch {
        // Return the cleanup function before invoking the Go callback.
        queueMicrotask(fail);
      }
      return stop;
    },
    checkRelease(endpoint, report) {
      const controller = new AbortController();
      let stopped = false;
      const timeout = setTimeout(() => controller.abort(), 10000);
      fetch(endpoint, {
        headers: { Accept: "application/vnd.github+json" },
        signal: controller.signal,
      }).then(async (response) => {
        const body = response.ok ? await response.text() : "";
        if (!stopped) report(response.status, body);
      }).catch(() => {
        if (!stopped) report(0, "");
      }).finally(() => clearTimeout(timeout));
      return () => {
        stopped = true;
        clearTimeout(timeout);
        controller.abort();
      };
    },
    preview(report) {
      let worker;
      let closed = false;
      function close() {
        if (closed) return;
        closed = true;
        worker?.terminate();
      }
      function fail(code = "engineStartFailed") {
        if (closed) return;
        close();
        report({ error: typeof code === "string" ? code : "engineStartFailed", fatal: true });
      }

      try {
        worker = new Worker(previewURL);
        worker.onmessage = ({ data }) => {
          if (closed) return;
          if (typeof data?.error === "string" || Number.isInteger(data?.pages) || data?.image instanceof ArrayBuffer) {
            if (data.fatal) close();
            report(data);
          } else fail();
        };
        worker.onerror = fail;
        worker.onmessageerror = fail;
        previewModule().then((module) => {
          if (closed) return;
          try {
            worker.postMessage({ module });
          } catch (error) {
            // Older webviews cannot clone compiled modules across workers.
            if (error.name !== "DataCloneError") throw error;
            worker.postMessage({ module: undefined });
          }
        }).catch(() => fail("engineLoadFailed"));
      } catch {
        queueMicrotask(fail);
      }
      return {
        close,
        open(input) {
          if (closed) return;
          try {
            worker.postMessage({ input }, [input]);
          } catch {
            queueMicrotask(fail);
          }
        },
        render(page, side, geometry) {
          if (!closed) worker.postMessage({ page, side, geometry });
        },
      };
    },
  };
})();

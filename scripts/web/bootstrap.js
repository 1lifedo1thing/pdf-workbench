(() => {
  const base = new URL("./", document.currentScript.src);
  const resource = (name) => new URL(name, base);
  const engines = ["__ENGINE_WASM__", "__PREVIEW_WASM__"].map(resource);
  const workerURL = resource("__PDF_WORKER__");
  const previewURL = resource("__PREVIEW_WORKER__");

  window.pdfWorkbench = {
    prepare(report) {
      let stopped = false;
      let running = false;
      let ready = false;

      async function cacheEngines() {
        if (stopped || running || ready) return;
        running = true;
        if (!navigator.serviceWorker) {
          report("unsupported");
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
            const response = await fetch(engine, { priority: "low" });
            const cached = response.ok && response.headers.get("X-PDF-Workbench-Cache") === "ready";
            await response.body?.cancel();
            if (!cached) throw new Error("Offline resource unavailable");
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

    generate(inputs, options, report) {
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
          else fail();
        };
        worker.onerror = fail;
        worker.onmessageerror = fail;
        worker.postMessage({ inputs, options }, inputs);
      } catch {
        // Return the cleanup function before invoking the Go callback.
        queueMicrotask(fail);
      }
      return stop;
    },
    preview(input, report) {
      let worker;
      let closed = false;
      function close() {
        if (closed) return;
        closed = true;
        worker?.terminate();
      }
      function fail() {
        if (closed) return;
        close();
        report({ error: "engineStartFailed", fatal: true });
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
        worker.postMessage(input, [input]);
      } catch {
        queueMicrotask(fail);
      }
      return {
        close,
        render(page) {
          if (!closed) worker.postMessage(page);
        },
      };
    },
  };
})();

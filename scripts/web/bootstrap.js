(() => {
  const base = new URL("./", document.currentScript.src);
  const resource = (name) => new URL(name, base);
  const engine = resource("__ENGINE_WASM__");
  const workerURL = resource("__PDF_WORKER__");

  window.pdfWorkbench = {
    prepare(report) {
      let stopped = false;
      let running = false;
      let ready = false;

      async function cacheEngine() {
        if (stopped || running || ready) return;
        running = true;
        if (!navigator.serviceWorker) {
          report("可在当前页面合并。如需离线重开，请使用 HTTPS。");
          fetch(engine, { priority: "low" }).then((response) => response.arrayBuffer()).catch(() => {});
          return;
        }

        report("正在后台下载离线资源…");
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
          const response = await fetch(engine, { priority: "low" });
          if (!response.ok || response.headers.get("X-PDF-Workbench-Cache") !== "ready") {
            throw new Error("Offline resource unavailable");
          }
          await response.body?.cancel();
          ready = true;
          if (!stopped) report("离线资源已就绪。");
        } catch {
          if (!stopped) report("离线资源尚未就绪，联网后可重试或刷新页面。");
        } finally {
          running = false;
        }
      }

      window.addEventListener("online", cacheEngine);
      // Let the first app frame paint before downloading the engine.
      requestAnimationFrame(() => requestAnimationFrame(cacheEngine));
      return () => {
        stopped = true;
        window.removeEventListener("online", cacheEngine);
      };
    },

    merge(inputs, report) {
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
        finish({ error: "PDF 引擎启动失败，请重试。" });
      }

      try {
        worker = new Worker(workerURL);
        worker.onmessage = ({ data }) => {
          if (typeof data?.error === "string" || data?.result instanceof ArrayBuffer) finish(data);
          else fail();
        };
        worker.onerror = fail;
        worker.onmessageerror = fail;
        worker.postMessage(inputs, inputs);
      } catch {
        // Return the cleanup function before invoking the Go callback.
        queueMicrotask(fail);
      }
      return stop;
    },
  };
})();

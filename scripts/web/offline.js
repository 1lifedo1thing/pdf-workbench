const scope = self.registration.scope;
const cachePrefix = "pdf-workbench:" + scope + ":";
const cacheName = cachePrefix + "__REVISION__";
const index = new URL("index.html", scope).href;
const indexURLs = new Set([scope, index]);
const engines = new Set(__WORKER_WASM__.map((name) => new URL(name, scope).href));
const shell = new Set(__APP_SHELL__.map((path) => new URL(path, scope).href));
const engineDownloads = new Map();

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(cacheName).then((cache) =>
    cache.addAll([...shell].map((url) => {
      const hashed = /\.[a-f0-9]{10,12}\.[a-z]+$/.test(new URL(url).pathname);
      return new Request(url, { cache: hashed ? "force-cache" : "reload" });
    })),
  ));
});

self.addEventListener("activate", (event) => {
  event.waitUntil((async () => {
    for (const key of await caches.keys()) {
      if (key.startsWith(cachePrefix) && key !== cacheName) await caches.delete(key);
    }
    await self.clients.claim();
  })());
});

async function prepareEngine(cache, url) {
  // Concurrent prefetch and Worker requests share one download per engine.
  if (!engineDownloads.has(url)) {
    engineDownloads.set(url, (async () => {
      if (await cache.match(url)) return;

      const response = await fetch(url);
      if (!response.ok) throw new Error(`HTTP ${response.status}`);

      // Fetch decoded the body, so omit the original encoding and length.
      const stored = new Response(response.body, { headers: {
        "Content-Type": response.headers.get("Content-Type") ?? "application/octet-stream",
        "X-PDF-Workbench-Cache": "ready",
      } });
      await cache.put(url, stored);
    })().finally(() => { engineDownloads.delete(url); }));
  }
  await engineDownloads.get(url);
}

async function serve(request, url) {
  const cache = await caches.open(cacheName);
  if (engines.has(url)) {
    try {
      await prepareEngine(cache, url);
      if (request.headers.get("X-PDF-Workbench-Prepare") === "1") {
        return new Response(null, { status: 204, headers: { "X-PDF-Workbench-Cache": "ready" } });
      }
      const cached = await cache.match(url);
      if (cached) return cached;
    } catch {
      // A storage failure should still allow online processing.
    }
    return fetch(request);
  }
  return (await cache.match(url)) ?? fetch(request);
}

self.addEventListener("fetch", (event) => {
  const { request } = event;
  if (request.method !== "GET") return;
  const url = new URL(request.url);
  if (request.mode === "navigate" && indexURLs.has(url.origin + url.pathname)) {
    event.respondWith(serve(request, index));
  } else if (engines.has(url.href) || shell.has(url.href)) {
    event.respondWith(serve(request, url.href));
  }
});

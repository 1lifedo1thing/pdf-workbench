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

async function loadEngine(cache, url) {
  // Concurrent prefetch and Worker requests share one download per engine.
  if (!engineDownloads.has(url)) {
    engineDownloads.set(url, (async () => {
      const cached = await cache.match(url);
      if (cached) return cached;

      const response = await fetch(url);
      if (!response.ok) return response;

      // Fetch decoded the body, so omit the original encoding and length.
      const stored = new Response(response.body, { headers: {
        "Content-Type": "application/wasm",
        "X-PDF-Workbench-Cache": "ready",
      } });
      await cache.put(url, stored);
      return cache.match(url);
    })().finally(() => { engineDownloads.delete(url); }));
  }
  return (await engineDownloads.get(url)).clone();
}

async function serve(request, url) {
  const cache = await caches.open(cacheName);
  if (engines.has(url)) {
    try {
      return await loadEngine(cache, url);
    } catch {
      // A storage failure should still allow online processing.
      return fetch(request);
    }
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

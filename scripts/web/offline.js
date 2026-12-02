const scope = self.registration.scope;
const cachePrefix = "pdf-workbench:" + scope + ":";
const cacheName = cachePrefix + "__REVISION__";
const index = new URL("index.html", scope).href;
const indexURLs = new Set([scope, index]);
const engine = new URL("__ENGINE_WASM__", scope).href;
const shell = new Set(__APP_SHELL__.map((path) => new URL(path, scope).href));
let engineDownload;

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

async function loadEngine(cache) {
  // Concurrent prefetch and Worker requests share a single download.
  engineDownload ??= (async () => {
    const cached = await cache.match(engine);
    if (cached) return cached;

    const response = await fetch(engine);
    if (!response.ok) return response;

    // Fetch has decoded the body. Keep the WASM MIME type and omit the
    // original encoding and length from the stored response.
    const stored = new Response(response.body, { headers: {
      "Content-Type": "application/wasm",
      "X-PDF-Workbench-Cache": "ready",
    } });
    await cache.put(engine, stored);
    return cache.match(engine);
  })().finally(() => { engineDownload = undefined; });
  return (await engineDownload).clone();
}

async function serve(request, url) {
  const cache = await caches.open(cacheName);
  if (url === engine) {
    try {
      return await loadEngine(cache);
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
  } else if (url.href === engine || shell.has(url.href)) {
    event.respondWith(serve(request, url.href));
  }
});

// Keeps the page on the phone, so it opens even when the site is down; a newer version is fetched for the next time.
const NAME = "pro2sir";
const FILES = ["./", "app.js", "relay.js", "style.css", "manifest.json", "icon.png"];
self.addEventListener("install", e => e.waitUntil(caches.open(NAME).then(c => c.addAll(FILES)).then(() => self.skipWaiting())));
self.addEventListener("activate", e => e.waitUntil(self.clients.claim()));
self.addEventListener("fetch", e => {
  if (e.request.method !== "GET" || new URL(e.request.url).origin !== location.origin) return;
  const fresh = fetch(e.request, { cache: "no-cache" }).then(async r => {
    if (r.ok) await (await caches.open(NAME)).put(e.request, r.clone());
    return r;
  });
  e.waitUntil(fresh.catch(() => {}));
  e.respondWith(caches.match(e.request, { ignoreSearch: true }).then(hit => hit || fresh));
});

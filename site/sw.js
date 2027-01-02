// Always the newest page, so phones never run an old one; the copy kept here opens it when the site is down or too slow.
const NAME = "pro2sir";
const FILES = ["./", "app.js", "adapt.js", "vpad-math.js", "relay.js", "padview.js", "style.css", "manifest.json", "icon.png", "icon-192.png", "icon-512.png"];
self.addEventListener("install", e => e.waitUntil(caches.open(NAME).then(c => c.addAll(FILES.map(f => new Request(f, { cache: "reload" })))).then(() => self.skipWaiting())));
self.addEventListener("activate", e => e.waitUntil(self.clients.claim()));
self.addEventListener("fetch", e => {
  if (e.request.method !== "GET" || new URL(e.request.url).origin !== location.origin) return;
  const fresh = fetch(e.request, { cache: "no-cache" }).then(async r => {
    if (!r.ok) throw new Error(r.status);
    await (await caches.open(NAME)).put(e.request, r.clone());
    return r;
  });
  e.waitUntil(fresh.catch(() => {}));
  const kept = () => caches.match(e.request, { ignoreSearch: true });
  const late = new Promise(ok => setTimeout(ok, 2000)).then(kept).then(hit => hit || fresh);
  e.respondWith(Promise.race([fresh, late]).catch(async err => await kept() || Promise.reject(err)));
});

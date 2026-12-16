// Service worker: keeps the pages' scripts and styles, so that a returning
// reader does not download them again.
//
// GitHub Pages lets a file be cached for ten minutes and then reports it as
// changed after every deployment, changed or not, so these files were
// downloaded again and again.
//
// Only content that is known to be the right one is ever answered from here:
//
//   - The build makes every page refer to its scripts and styles as
//     assets/<name>?h=<hash of the content>. A kept file is used only for a
//     request with the same hash, so a changed file is always fetched anew.
//   - Before a file is kept, its content is hashed and compared with the
//     hash in its URL. A file that does not match is passed on but not kept.
//   - The service icons (assets/icons/<hash>.svg) are named by the hash of
//     their content, and are kept the same way.
//   - The pages themselves and the data are not handled here; they come from
//     the network as before. (Data is kept by the pages, by content hash.)
//
// A kept file is dropped a week after it was kept (by the pages, in
// common.js), so that this site does not hold on to the browser's storage.
//
// Without the hashes (when the sources are served as they are, in
// development) nothing is kept at all.
"use strict";

const CACHE = "assets-v1";
const SCOPE = new URL(self.registration.scope).pathname;

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));

async function hashOf(response) {
  const digest = await crypto.subtle.digest("SHA-256", await response.arrayBuffer());
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function keep(cache, url, response, hash) {
  if (!(await hashOf(response.clone())).startsWith(hash)) return;
  // Drop earlier versions of the same file, then keep this one.
  const kept = await cache.keys();
  await Promise.all(kept
    .filter((request) => new URL(request.url).pathname === url.pathname)
    .map((request) => cache.delete(request)));
  // With the time, so that the pages can drop it after a week.
  const headers = new Headers(response.headers);
  headers.set("X-Kept-At", String(Date.now()));
  await cache.put(url.href, new Response(await response.blob(), { status: 200, headers }));
}

async function asset(event, url, hash) {
  let cache = null;
  try {
    cache = await caches.open(CACHE);
    const hit = await cache.match(url.href);
    if (hit) return hit;
  } catch (error) {
    cache = null; // no storage: answer from the network
  }
  const response = await fetch(event.request);
  if (cache && response.ok && response.type === "basic") {
    event.waitUntil(keep(cache, url, response.clone(), hash).catch(() => {}));
  }
  return response;
}

self.addEventListener("fetch", (event) => {
  if (event.request.method !== "GET") return;
  const url = new URL(event.request.url);
  if (url.origin !== self.location.origin || !url.pathname.startsWith(SCOPE)) return;
  const path = url.pathname.slice(SCOPE.length);
  const hash = url.searchParams.get("h") || "";
  if (/^assets\/[\w.-]+\.(js|css)$/.test(path) && /^[0-9a-f]{16}$/.test(hash)) {
    event.respondWith(asset(event, url, hash));
    return;
  }
  const icon = /^assets\/icons\/([0-9a-f]{10})\.svg$/.exec(path);
  if (icon && !url.search) event.respondWith(asset(event, url, icon[1]));
});

// Runs before first paint. It applies the stored theme and language without a
// flash, and starts the data requests right away instead of after the other
// scripts have loaded.
(function () {
  var root = document.documentElement;
  var params = new URLSearchParams(location.search);
  var theme = null;
  var lang = null;
  function stored(key) {
    try {
      return localStorage.getItem(key);
    } catch (e) {
      return null; // storage may be unavailable; fall back to defaults
    }
  }
  theme = stored("theme");
  lang = stored("lang");
  var fromUrl = params.get("lang");
  if (fromUrl === "en" || fromUrl === "ja") lang = fromUrl;
  if (theme === "light" || theme === "dark") root.setAttribute("data-theme", theme);
  root.lang = lang === "ja" ? "ja" : "en";

  if (!window.fetch) return;
  // A failure here is handled by whoever picks the request up later.
  function quiet(promise) {
    promise.catch(function () {});
    return promise;
  }
  var early = (window.__early = {
    versions: quiet(fetch("data/versions.json")),
    index: quiet(fetch("data/index.json")),
  });
  // The full history is only needed for comparisons and older versions.
  if (/\/diff\.html$/.test(location.pathname) || params.get("v")) {
    early.summary = quiet(fetch("data/summary.json"));
  }

  // The service page also needs that service's file. Its address contains a
  // content hash from summary.json; rather than wait for that, use the copy
  // this browser already has, or fetch the file now and check it afterwards.
  var slug = params.get("s") || "";
  if (/\/service\.html$/.test(location.pathname) && /^[a-z0-9-]+$/.test(slug)) {
    var path = "data/services/" + slug + ".json";
    var known = stored("h:" + slug);
    if (known && window.caches) {
      early.service = { slug: slug, hash: known, cached: quiet(caches.match(path + "?h=" + known)) };
    } else {
      early.service = { slug: slug, response: quiet(fetch(path)) };
    }
  }
})();

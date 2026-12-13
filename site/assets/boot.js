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
  // Until the data is there, the sections are left out (see style.css), so
  // that they appear once, in place, instead of pushing each other around.
  root.classList.add("booting");
  // On a narrow screen the header's links and settings fold behind a menu
  // button, which needs the scripts; without them, they stay in view.
  root.classList.add("has-menu");
  // A service page compares with the version before unless told not to; its
  // skeleton is the comparison's, and this one the plain view's.
  if (params.get("base") === "none") root.classList.add("no-base");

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

  // The service page also needs that service's two files (see
  // App.loadService). Their addresses contain content hashes from index.json;
  // rather than wait for that, use the copies this browser already has, or
  // fetch the files now and check them afterwards.
  function part(kind, slug) {
    var path = "data/" + kind + "/" + slug + ".json";
    var known = stored(kind + ":" + slug);
    return known && window.caches
      ? { hash: known, cached: quiet(caches.match(path + "?h=" + known)) }
      : { response: quiet(fetch(path)) };
  }
  var slug = params.get("s") || "";
  if (/\/service\.html$/.test(location.pathname) && /^[a-z0-9-]+$/.test(slug)) {
    early.service = { slug: slug, base: part("base", slug), tail: part("tail", slug) };
  }
})();

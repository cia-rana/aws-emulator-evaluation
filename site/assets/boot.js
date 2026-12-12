// Runs before first paint so that the stored theme and language apply without a flash.
(function () {
  var root = document.documentElement;
  var theme = null;
  var lang = null;
  try {
    theme = localStorage.getItem("theme");
    lang = localStorage.getItem("lang");
  } catch (e) {
    /* storage may be unavailable; fall back to defaults */
  }
  var fromUrl = new URLSearchParams(location.search).get("lang");
  if (fromUrl === "en" || fromUrl === "ja") lang = fromUrl;
  if (theme === "light" || theme === "dark") root.setAttribute("data-theme", theme);
  root.lang = lang === "ja" ? "ja" : "en";
})();

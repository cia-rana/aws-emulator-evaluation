// Search engine and the live results under the header search box.
//
// The index is built so that a query downloads little: a word list says which
// words exist and how many checks contain each, and the checks are stored per
// word. A query fetches the word list once and then only the files for the
// rarest word it contains. Everything is kept in Cache Storage by content hash.
(function () {
  "use strict";
  const { el } = App;

  // While typing, input that would need more than this is not fetched; the
  // reader is asked to narrow it down or to list everything. This bounds what
  // a single keystroke can cost.
  const LIVE_MAX_BYTES = 120 * 1024;
  // Beyond this, the per-word files would outweigh the complete list.
  const FULL_MAX_BYTES = 400 * 1024;
  // Rough compressed sizes, to estimate a download before making it: a check
  // name in a word's own file, and a file shared by many rare words.
  const BYTES_PER_CHECK = 14;
  const BYTES_PER_BUCKET = 5500;
  const BUCKETS = 512; // must match searchBuckets in cmd/ingest
  const DEBOUNCE_MS = 250;
  const PANEL_CHECKS = 8;
  const PANEL_SERVICES = 5;

  let dict = null; // {words: [[word, count]], buckets: [hash], heavy: {word: hash}}
  let dictPromise = null;
  let loaded = null; // {part: string|null, units: [[name, slug, ...]]}; part null = everything

  const wordParts = (query) => query.toLowerCase().split(/[^a-z0-9]+/).filter((p) => p.length >= 2);
  const terms = (query) => query.toLowerCase().split(/\s+/).filter(Boolean);

  function bucketOf(word) {
    let h = 2166136261; // FNV-1a, 32 bit
    for (let i = 0; i < word.length; i++) {
      h ^= word.charCodeAt(i);
      h = Math.imul(h, 16777619) >>> 0;
    }
    return h % BUCKETS;
  }

  function loadDict() {
    if (!dictPromise) {
      dictPromise = App.getHashed("data/search/dict.json", App.searchDictHash).then((doc) => {
        dict = {
          buckets: doc.buckets,
          heavy: doc.heavy,
          words: doc.words.split("\n").map((line) => {
            const cut = line.lastIndexOf(" ");
            return [line.slice(0, cut), Number(line.slice(cut + 1))];
          }),
        };
      });
      dictPromise.catch(() => { dictPromise = null; });
    }
    return dictPromise;
  }

  // The loaded checks still cover a query if it contains the word they were
  // fetched for: typing more letters only narrows the result.
  const covered = (parts) =>
    loaded !== null && (loaded.part === null || parts.some((p) => p.includes(loaded.part)));

  async function fetchFor(parts, live) {
    await loadDict();
    let best = null;
    for (const part of parts) {
      const words = dict.words.filter(([word]) => word.includes(part));
      const buckets = new Set();
      let checks = 0;
      let bytes = 0;
      for (const [word, count] of words) {
        checks += count;
        if (dict.heavy[word]) bytes += count * BYTES_PER_CHECK;
        else buckets.add(bucketOf(word));
      }
      bytes += buckets.size * BYTES_PER_BUCKET;
      if (!best || bytes < best.bytes) best = { part, words, checks, bytes };
    }
    if (best.bytes > (live ? LIVE_MAX_BYTES : FULL_MAX_BYTES)) {
      if (live) return best.checks;
      loaded = { part: null, units: await App.loadSearch() };
      return null;
    }
    const files = new Map(); // file name -> {hash, words wanted from it (buckets only)}
    for (const [word] of best.words) {
      if (dict.heavy[word]) {
        files.set("t-" + word, { hash: dict.heavy[word], words: null });
      } else {
        const n = bucketOf(word);
        if (!files.has("b" + n)) files.set("b" + n, { hash: dict.buckets[n], words: [] });
        files.get("b" + n).words.push(word);
      }
    }
    const byName = new Map();
    await Promise.all(Array.from(files, async ([name, file]) => {
      const doc = await App.getHashed("data/search/" + name + ".json", file.hash);
      const lists = file.words ? file.words.map((word) => doc.words[word] || []) : [doc.units];
      for (const list of lists) for (const unit of list) byName.set(unit[0], unit);
    }));
    loaded = {
      part: best.part,
      units: Array.from(byName.values()).sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0)),
    };
    return null;
  }

  /**
   * Runs a query. `live` keeps the cost of a keystroke bounded.
   * Resolves to {state, services, hits, estimate}:
   *   "short" — nothing to search for yet
   *   "broad" — (live only) too many checks may match; `estimate` says how many
   *   "ok"    — `hits` is the full list of matching checks
   */
  App.search = async function (query, live) {
    const words = terms(query);
    const parts = wordParts(query);
    const services = query.trim().length < 2 ? [] : App.services.filter((svc) => {
      const text = (svc.slug + " " + svc.name).toLowerCase();
      return words.every((word) => text.includes(word));
    });
    if (parts.length === 0) return { state: "short", services, hits: null };
    if (!covered(parts)) {
      const estimate = await fetchFor(parts, live);
      if (estimate !== null) return { state: "broad", services, hits: null, estimate };
    }
    const hits = loaded.units.filter((unit) => {
      const text = unit.join(" ").toLowerCase();
      return words.every((word) => text.includes(word));
    });
    return { state: "ok", services, hits };
  };

  App.searchDebounceMs = DEBOUNCE_MS;

  // ---------------------------------------------------------------- live panel

  function initPanel() {
    const input = document.getElementById("site-search");
    // The search page shows its results in the page itself.
    if (!input || document.getElementById("search-results")) return;
    const form = input.form;
    const panel = el("div", { id: "search-panel", class: "search-panel", hidden: true });
    form.append(panel);
    input.setAttribute("aria-controls", "search-panel");
    input.setAttribute("aria-expanded", "false");

    let timer = null;
    let run = 0;

    function close() {
      panel.hidden = true;
      input.setAttribute("aria-expanded", "false");
    }

    function show(nodes) {
      panel.textContent = "";
      panel.append(...nodes);
      panel.hidden = false;
      input.setAttribute("aria-expanded", "true");
    }

    function draw(query, result) {
      const all = App.href("search.html", { q: query.trim() });
      const nodes = [];
      let status = "";
      if (result.state === "broad") {
        status = App.t("search.broad", { n: App.num(result.estimate) });
      } else if (result.state === "ok") {
        status = App.t("search.count", { n: App.num(result.hits.length) });
      }
      if (result.services.length) {
        nodes.push(el("h2", { text: App.t("search.services") }),
          el("ul", {}, result.services.slice(0, PANEL_SERVICES).map((svc) =>
            el("li", {}, el("a", { href: App.href("service.html", { s: svc.slug }), text: svc.slug })))));
      }
      if (result.state === "ok" && result.hits.length) {
        nodes.push(el("h2", { text: App.t("search.checks") }),
          el("ul", {}, result.hits.slice(0, PANEL_CHECKS).map(([name, slug]) =>
            el("li", {}, el("a", { href: App.href("service.html", { s: slug, q: name }) },
              el("code", { class: "check-id", text: name }))))));
      }
      nodes.push(el("p", { class: "muted", role: "status", text: status }));
      if (result.state === "broad" || (result.state === "ok" && result.hits.length > PANEL_CHECKS)) {
        nodes.push(el("p", {}, el("a", { href: all, text: App.t("search.seeAll") })));
      }
      show(nodes);
    }

    async function update() {
      const query = input.value;
      const mine = ++run;
      if (query.trim().length < 2) {
        close();
        return;
      }
      try {
        const result = await App.search(query, true);
        if (mine === run) draw(query, result);
      } catch (error) {
        console.error(error);
        if (mine === run) show([el("p", { class: "muted", role: "status", text: App.t("error.load") })]);
      }
    }

    input.addEventListener("input", () => {
      clearTimeout(timer);
      timer = setTimeout(update, DEBOUNCE_MS);
    });
    input.addEventListener("focus", () => {
      if (panel.childNodes.length && input.value.trim().length >= 2) {
        panel.hidden = false;
        input.setAttribute("aria-expanded", "true");
      }
    });
    form.addEventListener("focusout", (event) => {
      if (!form.contains(event.relatedTarget)) close();
    });
    // Arrow keys walk the results; Escape returns to the box and closes them.
    form.addEventListener("keydown", (event) => {
      if (event.key === "Escape" && !panel.hidden) {
        close();
        input.focus();
        return;
      }
      if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
      const links = Array.from(panel.querySelectorAll("a"));
      if (panel.hidden || links.length === 0) return;
      const at = links.indexOf(document.activeElement);
      const next = event.key === "ArrowDown" ? at + 1 : at - 1;
      event.preventDefault();
      if (next < 0) input.focus();
      else if (next < links.length) links[next].focus();
    });
    App.onRender(() => {
      if (!panel.hidden) update();
    });
  }

  App.initSearchBox = initPanel;
})();

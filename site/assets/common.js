// Shared helpers: i18n, preferences, data access, and small UI builders.
(function () {
  "use strict";

  const App = (window.App = {});
  const root = document.documentElement;
  const SOURCE_URL = "https://github.com/aws/aws-emulator";

  // ---------------------------------------------------------------- i18n

  App.lang = root.lang === "ja" ? "ja" : "en";

  App.t = function (key, vars) {
    let text = window.I18N[App.lang][key];
    if (text === undefined) text = window.I18N.en[key];
    if (text === undefined) return key;
    if (!vars) return text;
    return text.replace(/\{(\w+)\}/g, (m, name) => (name in vars ? vars[name] : m));
  };

  const renderers = [];
  /** Register a function that redraws everything language-dependent on the page. */
  App.onRender = (fn) => renderers.push(fn);

  function applyStaticText() {
    document.querySelectorAll("[data-i18n]").forEach((node) => {
      node.textContent = App.t(node.dataset.i18n);
    });
    document.querySelectorAll("[data-i18n-placeholder]").forEach((node) => {
      node.placeholder = App.t(node.dataset.i18nPlaceholder);
    });
    document.querySelectorAll("[data-i18n-title]").forEach((node) => {
      node.title = App.t(node.dataset.i18nTitle);
    });
    document.querySelectorAll("[data-i18n-aria-label]").forEach((node) => {
      node.setAttribute("aria-label", App.t(node.dataset.i18nAriaLabel));
    });
    document.querySelectorAll("[data-hint]").forEach((node) => {
      App.hint(node, App.t(node.dataset.hint), App.t(node.dataset.hintLabel));
    });
  }

  // ---------------------------------------------------------------- hints

  // An explanation that is not needed to read the page: a "?" button that
  // opens it in a small panel. Escape or a click elsewhere closes it.
  let hintCount = 0;
  let openHint = null;

  function closeHint(refocus) {
    if (!openHint) return;
    const { button, panel } = openHint;
    openHint = null;
    panel.hidden = true;
    button.setAttribute("aria-expanded", "false");
    if (refocus) button.focus();
  }

  document.addEventListener("click", (event) => {
    if (openHint && !openHint.host.contains(event.target)) closeHint(false);
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && openHint) {
      event.stopPropagation();
      closeHint(true);
    }
  });

  /** Turns host into a "?" button with the text in a panel; label names the button. */
  App.hint = function (host, text, label) {
    if (openHint && openHint.host === host) closeHint(false);
    if (!host.dataset.hintId) host.dataset.hintId = "hint-" + ++hintCount;
    const panel = el("span", { class: "hint-panel", id: host.dataset.hintId, role: "note", text });
    panel.hidden = true;
    const button = el("button", {
      type: "button", class: "hint-button", "aria-expanded": "false",
      "aria-controls": host.dataset.hintId, "aria-label": label, title: label, text: "?",
    });
    button.addEventListener("click", () => {
      if (openHint && openHint.host === host) {
        closeHint(false);
        return;
      }
      closeHint(false);
      openHint = { host, button, panel };
      panel.style.left = "";
      panel.hidden = false;
      button.setAttribute("aria-expanded", "true");
      // Keep the panel inside the window.
      const over = panel.getBoundingClientRect().right - (document.documentElement.clientWidth - 8);
      if (over > 0) panel.style.left = -over + "px";
    });
    host.classList.add("hint");
    host.textContent = "";
    host.append(button, panel);
  };

  App.render = function () {
    applyStaticText();
    renderers.forEach((fn) => fn());
  };

  function store(key, value) {
    try {
      if (value === null) localStorage.removeItem(key);
      else localStorage.setItem(key, value);
    } catch (e) {
      /* preferences simply do not persist */
    }
  }

  function initPreferences() {
    const lang = document.getElementById("lang");
    if (lang) {
      lang.value = App.lang;
      lang.addEventListener("change", () => {
        App.lang = lang.value === "ja" ? "ja" : "en";
        root.lang = App.lang;
        store("lang", App.lang);
        if (App.params.has("lang")) App.setParams({ lang: null });
        App.render();
      });
    }
    const theme = document.getElementById("theme");
    if (theme) {
      theme.value = root.getAttribute("data-theme") || "auto";
      theme.addEventListener("change", () => {
        if (theme.value === "auto") {
          root.removeAttribute("data-theme");
          store("theme", null);
        } else {
          root.setAttribute("data-theme", theme.value);
          store("theme", theme.value);
        }
      });
    }
  }

  // The header stays at the top of the window (see style.css); what is
  // scrolled to stops below it, however many lines it takes.
  function trackHeader() {
    const header = document.querySelector(".site-header");
    if (!header || typeof ResizeObserver !== "function") return;
    new ResizeObserver(() => {
      document.documentElement.style.setProperty("--header-h", header.offsetHeight + "px");
    }).observe(header);
  }

  // On a narrow screen, the links, the search box and the settings sit
  // behind the menu button (see style.css). Escape closes them again.
  function initMenu() {
    const button = document.getElementById("menu-toggle");
    const header = document.querySelector(".site-header");
    if (!button || !header) return;
    const setOpen = (open) => {
      header.classList.toggle("menu-open", open);
      button.setAttribute("aria-expanded", String(open));
    };
    button.addEventListener("click", () => setOpen(button.getAttribute("aria-expanded") !== "true"));
    header.addEventListener("keydown", (event) => {
      // Escape first closes what is open inside, such as search suggestions.
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (!header.classList.contains("menu-open") || button.offsetParent === null) return;
      setOpen(false);
      button.focus();
    });
  }

  // ---------------------------------------------------------------- DOM

  App.el = function (tag, attrs, ...children) {
    const node = document.createElement(tag);
    for (const [name, value] of Object.entries(attrs || {})) {
      if (value === null || value === undefined || value === false) continue;
      if (name === "class") node.className = value;
      // Set through the CSSOM so that a strict style-src policy does not block it.
      else if (name === "style") node.style.cssText = value;
      else if (name === "text") node.textContent = value;
      else if (name.startsWith("on")) node.addEventListener(name.slice(2), value);
      else node.setAttribute(name, value === true ? "" : value);
    }
    for (const child of children.flat(Infinity)) {
      if (child !== null && child !== undefined && child !== false) node.append(child);
    }
    return node;
  };
  const el = App.el;

  App.announce = function (message) {
    const live = document.getElementById("live");
    if (live) live.textContent = message;
  };

  App.showError = function (key) {
    const main = document.getElementById("main");
    main.querySelectorAll("[data-app]").forEach((n) => n.remove());
    main.append(el("p", { class: "notice", role: "alert", "data-i18n": key, text: App.t(key) }));
  };

  // ---------------------------------------------------------------- URL

  App.params = new URLSearchParams(location.search);

  App.setParams = function (changes) {
    for (const [name, value] of Object.entries(changes)) {
      if (value === null || value === undefined || value === "") App.params.delete(name);
      else App.params.set(name, value);
    }
    const query = App.params.toString();
    history.replaceState(null, "", location.pathname + (query ? "?" + query : ""));
  };

  // What search engines show for this page. `canonical` is the query string
  // that identifies the page, without view settings such as language.
  App.setMeta = function (title, description, canonical) {
    document.title = title;
    const set = (selector, make, attr, value) => {
      let node = document.head.querySelector(selector);
      if (!node) {
        node = make();
        document.head.append(node);
      }
      node.setAttribute(attr, value);
    };
    set('meta[property="og:title"]', () => el("meta", { property: "og:title" }), "content", title);
    if (description) {
      set('meta[name="description"]', () => el("meta", { name: "description" }), "content", description);
      set('meta[property="og:description"]', () => el("meta", { property: "og:description" }), "content", description);
    }
    if (canonical !== undefined) {
      const url = location.origin + location.pathname + canonical;
      set('link[rel="canonical"]', () => el("link", { rel: "canonical" }), "href", url);
      set('meta[property="og:url"]', () => el("meta", { property: "og:url" }), "content", url);
    }
  };

  App.href = function (page, params) {
    const query = new URLSearchParams();
    for (const [name, value] of Object.entries(params || {})) {
      if (value !== null && value !== undefined && value !== "") query.set(name, value);
    }
    const text = query.toString();
    return page + (text ? "?" + text : "");
  };

  // ---------------------------------------------------------------- data

  async function getJSON(url) {
    const response = await fetch(url);
    if (!response.ok) throw new Error(url + ": HTTP " + response.status);
    return response.json();
  }

  // boot.js has usually started these requests already.
  function take(name, url) {
    const promise = (window.__early || {})[name];
    return promise
      ? promise.then((r) => (r.ok ? r.json() : getJSON(url)), () => getJSON(url))
      : getJSON(url);
  }

  // Versions are stored column by column: the first value of a numeric
  // column as it is, each later one as the difference from the one before.
  function decodeVersions(cols) {
    const out = [];
    let at = 0;
    let p = 0;
    let f = 0;
    let s = 0;
    cols.tags.forEach((tag, i) => {
      at += cols.at[i];
      p += cols.p[i];
      f += cols.f[i];
      s += cols.s[i];
      out.push({
        tag, p, f, s,
        publishedAt: at ? new Date(at * 1000).toISOString() : "",
        commit: cols.c[i],
        ch: cols.ch.map((col) => col[i]),
      });
    });
    return out;
  }

  // Services used to be kept as one file each; drop those copies, once.
  function dropOldCopies() {
    if (!window.caches || localStorage.getItem("cleaned") === "1") return;
    caches.open(DATA_CACHE)
      .then((cache) => cache.keys().then((keys) => Promise.all(keys
        .filter((request) => new URL(request.url).pathname.includes("/data/services/"))
        .map((request) => cache.delete(request)))))
      .then(() => {
        for (const key of Object.keys(localStorage)) {
          if (key.startsWith("h:")) localStorage.removeItem(key);
        }
        localStorage.setItem("cleaned", "1");
      })
      .catch(() => {});
  }

  // Nothing this site keeps in the browser stays longer than a week: once a
  // day, drop every kept file (data, and the scripts and styles the service
  // worker keeps) that was kept more than a week ago, or at an unknown time.
  // A file that is still needed is simply downloaded again.
  function dropStaleCopies() {
    if (!window.caches) return;
    const today = String(Math.floor(Date.now() / 86400000));
    try {
      if (localStorage.getItem("swept") === today) return;
      localStorage.setItem("swept", today);
    } catch (e) {
      return; // no way to remember the last sweep: leave it to the browser
    }
    const sweep = async (name) => {
      if (!(await caches.has(name))) return;
      const cache = await caches.open(name);
      for (const request of await cache.keys()) {
        const hit = await cache.match(request);
        const at = Number(hit && hit.headers.get(KEPT_AT));
        if (!(Date.now() - at < KEEP_FOR)) await cache.delete(request);
      }
    };
    Promise.all([sweep(DATA_CACHE), sweep("assets-v1")]).catch(() => {});
  }

  // The service worker (sw.js) keeps scripts and styles by content hash.
  function registerWorker() {
    if (!("serviceWorker" in navigator)) return;
    // Not while developing: edits to the sources should show at once.
    // (localStorage sw=1 turns it on to test it.)
    const local = /^(localhost|127\.0\.0\.1|\[::1\])$/.test(location.hostname);
    let forced = false;
    try {
      forced = localStorage.getItem("sw") === "1";
    } catch (e) {
      forced = false;
    }
    if (local && !forced) return;
    // On the first visit this page loaded its files before the worker
    // existed. Once the worker has taken over, ask for them again: they come
    // from the browser's own cache, and the worker keeps them for next time.
    if (!navigator.serviceWorker.controller) {
      navigator.serviceWorker.addEventListener("controllerchange", () => {
        for (const node of document.querySelectorAll("script[src*='?h='], link[rel='stylesheet'][href*='?h=']")) {
          fetch(node.src || node.href).catch(() => {});
        }
      }, { once: true });
    }
    navigator.serviceWorker.register("sw.js").catch(() => {});
  }

  App.loadCore = async function () {
    const [versions, index] = await Promise.all([
      take("versions", "data/versions.json"),
      take("index", "data/index.json"),
    ]);
    // Earlier versions come in blocks that never change; they are fetched
    // once and kept, so a returning reader loads only versions.json itself.
    const blocks = await Promise.all((versions.files || []).map((hash, n) =>
      getHashed("data/versions/" + n + ".json", hash)));
    App.meta = versions;
    App.versions = blocks.concat([versions.tail]).flatMap(decodeVersions);
    // Each service has its latest totals (p, f, s); `t` is added by loadHistory.
    App.services = index.services;
    App.suite = /^[0-9a-f]{40}$/.test(index.suite || "") ? index.suite : "";
    App.searchHashes = index.search || [];
    App.searchDictHash = index.searchDict || "";
    App.historyHashes = index.history || [];
    App.historyChunk = index.historyChunk || 50;
    App.historyBigHashes = index.historyBig || [];
    App.historyBlock = index.historyBlock || 500;
    App.tagIndex = new Map(App.versions.map((v, i) => [v.tag, i]));
    App.latest = App.versions.length - 1;
    const footer = document.getElementById("generated");
    if (footer) footer.dataset.date = versions.generatedAt;
  };

  // Per-version totals of the services come in files of App.historyChunk
  // versions each. A page asks only for the files covering the versions it
  // shows; full files never change, so they are fetched once and kept. Long
  // periods are also stored in files of App.historyBlock versions, which
  // take fewer requests when many of the small files would be needed.
  const historyJobs = new Map(); // "s<n>" or "b<n>" -> promise
  const historyReady = new Set(); // numbers of the small files that are covered
  let byNumber = null;

  function addHistory(doc, size) {
    if (!byNumber) {
      byNumber = [];
      for (const svc of App.services) byNumber[svc.n] = svc;
    }
    const end = doc.from + size;
    doc.base.forEach((base, i) => {
      const svc = byNumber[i];
      if (!svc) return;
      let at = doc.from;
      const counts = base.slice();
      // The totals just before the file's first version. The fifth element
      // marks it as not being a change (see App.changedBetween).
      const points = doc.from > 0 ? [[doc.from - 0.5, ...counts, true]] : [];
      for (const [step, dp, df, ds] of doc.d[i]) {
        at += step;
        counts[0] += dp;
        counts[1] += df;
        counts[2] += ds;
        points.push([at, ...counts]);
      }
      // A block replaces whatever small files had already filled in.
      const kept = (svc.t || []).filter((point) => point[0] < doc.from - 0.5 || point[0] >= end);
      svc.t = kept.concat(points).sort((x, y) => x[0] - y[0]);
    });
    for (let n = doc.from / App.historyChunk; n < end / App.historyChunk; n++) historyReady.add(n);
  }

  function historyJob(key, path, hash, size, covers) {
    if (!historyJobs.has(key)) {
      const job = getHashed(path, hash).then((doc) => {
        // Skip a small file that a block has covered in the meantime.
        if (covers === null || !historyReady.has(covers)) addHistory(doc, size);
      });
      job.catch(() => historyJobs.delete(key));
      historyJobs.set(key, job);
    }
    return historyJobs.get(key);
  }

  /** Loads the history covering the versions lo..hi (indexes, in either order). */
  App.loadHistory = function (lo, hi) {
    const size = App.historyChunk;
    const perBlock = App.historyBlock / size;
    const missing = [];
    for (let n = Math.floor(Math.min(lo, hi) / size); n <= Math.floor(Math.max(lo, hi) / size); n++) {
      if (!historyReady.has(n)) missing.push(n);
    }
    const jobs = [];
    const blocks = new Map();
    for (const n of missing) {
      const block = Math.floor(n / perBlock);
      blocks.set(block, (blocks.get(block) || 0) + 1);
    }
    for (const n of missing) {
      const block = Math.floor(n / perBlock);
      // Several small files of one complete block: fetch the block instead.
      if (blocks.get(block) >= 4 && App.historyBigHashes[block]) {
        jobs.push(historyJob("b" + block, "data/history/b" + block + ".json",
          App.historyBigHashes[block], App.historyBlock, null));
      } else {
        jobs.push(historyJob("s" + n, "data/history/" + n + ".json", App.historyHashes[n], size, n));
      }
    }
    return Promise.all(jobs);
  };

  // How many checks changed between two versions, counted in advance: a file
  // per version holds the counts against each version before it. The kinds
  // are in the order of pairsDoc in cmd/ingest/pairs.go.
  const PAIR_KINDS = ["fixed", "regressed", "added", "removed", "other"];
  const pairJobs = new Map(); // tag -> promise of one column per kind

  /**
   * {fixed, regressed, added, removed, other} from one version to another
   * (indexes), or null when these two were not counted in advance.
   */
  App.loadPair = async function (from, to) {
    if (from === to) return null;
    const tag = App.versions[Math.max(from, to)].tag;
    if (!pairJobs.has(tag)) {
      const job = getJSON("data/pairs/" + encodeURIComponent(tag) + ".json").then((doc) =>
        doc.d.map((column) => {
          let count = 0;
          return column.map((step) => (count += step));
        }));
      job.catch(() => pairJobs.delete(tag));
      pairJobs.set(tag, job);
    }
    let columns;
    try {
      columns = await pairJobs.get(tag);
    } catch (error) {
      console.warn(error); // the page then counts the checks themselves
      return null;
    }
    const back = Math.abs(to - from) - 1;
    if (columns.length !== PAIR_KINDS.length || !(back < columns[0].length)) return null;
    const counts = {};
    PAIR_KINDS.forEach((kind, i) => { counts[kind] = columns[i][back]; });
    if (from < to) return counts;
    // Backwards, what was fixed is broken again and what was added is gone.
    return { fixed: counts.regressed, regressed: counts.fixed,
      added: counts.removed, removed: counts.added, other: counts.other };
  };

  const svcPairJobs = new Map(); // tag -> promise of the file's "s"

  /**
   * Per service, how many checks were fixed and how many regressed from one
   * version to another, counted in advance (data/svcpairs/<tag>.json, see
   * cmd/ingest/pairs.go): a Map of slug -> {fixed, regressed}, where a
   * service missing has neither. null when there are no such counts, as for
   * older versions; the page then counts from the checks themselves.
   */
  App.loadServicePairs = async function (from, to) {
    if (from === to) return null;
    const tag = App.versions[Math.max(from, to)].tag;
    if (!svcPairJobs.has(tag)) {
      const job = getJSON("data/svcpairs/" + encodeURIComponent(tag) + ".json").then((doc) => doc.s);
      job.catch(() => svcPairJobs.delete(tag));
      svcPairJobs.set(tag, job);
    }
    let services;
    try {
      services = await svcPairJobs.get(tag);
    } catch (error) {
      return null; // not kept for this version
    }
    const back = Math.abs(to - from) - 1;
    const result = new Map();
    for (const [slug, triples] of Object.entries(services || {})) {
      let at = 0;
      let fixed = 0;
      let regressed = 0;
      for (let i = 0; i + 2 < triples.length; i += 3) {
        at += triples[i];
        if (at > back) break;
        fixed += triples[i + 1];
        regressed += triples[i + 2];
      }
      if (fixed === 0 && regressed === 0) continue;
      result.set(slug, from < to ? { fixed, regressed } : { fixed: regressed, regressed: fixed });
    }
    return result;
  };

  App.hasHistory = (idx) => historyReady.has(Math.floor(idx / App.historyChunk));

  /** [passed, failed, skipped] of a service at a version. */
  App.serviceCounts = function (svc, idx) {
    return idx === App.latest ? [svc.p, svc.f, svc.s] : App.countsAt(svc.t || [], idx);
  };

  /** The same per-version history, computed from the checks of one service. */
  App.timelineOf = function (units) {
    const col = { p: 0, f: 1, s: 2 };
    const deltas = new Map();
    for (const unit of units) {
      let prev = "-";
      for (const [idx, code] of unit.t) {
        let d = deltas.get(idx);
        if (!d) deltas.set(idx, (d = [0, 0, 0]));
        if (prev !== "-") d[col[prev]]--;
        if (code !== "-") d[col[code]]++;
        prev = code;
      }
    }
    const running = [0, 0, 0];
    return Array.from(deltas.keys()).sort((a, b) => a - b).map((idx) => {
      deltas.get(idx).forEach((n, i) => { running[i] += n; });
      return [idx, ...running];
    });
  };

  // Service files are addressed by content hash (from index.json) and kept in
  // Cache Storage, so a file is downloaded again only when its content changed.
  const DATA_CACHE = "data-v1";

  // What is kept carries the time it was kept at, so that it can be dropped
  // after a week (see dropStaleCopies).
  const KEPT_AT = "X-Kept-At";
  const KEEP_FOR = 7 * 24 * 60 * 60 * 1000;

  function stamped(body, type) {
    return new Response(body, { headers: { "Content-Type": type, [KEPT_AT]: String(Date.now()) } });
  }
  const pending = new Map();

  async function getHashed(path, hash) {
    const url = path + "?h=" + encodeURIComponent(hash);
    let cache = null;
    try {
      cache = await caches.open(DATA_CACHE);
      const hit = await cache.match(url);
      if (hit) return hit.json();
    } catch (e) {
      cache = null; // not available (e.g. private mode); fall back to the network
    }
    const response = await fetch(url);
    if (!response.ok) throw new Error(url + ": HTTP " + response.status);
    if (cache) {
      const copy = response.clone();
      // Replace older versions of the same file; failures here only cost bandwidth later.
      cache.keys()
        .then((keys) => Promise.all(keys
          .filter((req) => new URL(req.url).pathname.endsWith("/" + path))
          .map((req) => cache.delete(req))))
        .then(() => copy.blob())
        .then((body) => cache.put(url, stamped(body, "application/json")))
        .catch(() => {});
    }
    return response.json();
  }

  async function matchesHash(buffer, hash) {
    if (!window.crypto || !crypto.subtle) return false;
    const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", buffer));
    const hex = Array.from(digest.slice(0, hash.length / 2), (b) => b.toString(16).padStart(2, "0"));
    return hex.join("") === hash;
  }

  /** One of a service's two files, using the request boot.js started early when it is the right one. */
  async function getPart(kind, slug, hash, early) {
    const path = "data/" + kind + "/" + encodeURIComponent(slug) + ".json";
    try {
      if (early && early.cached && early.hash === hash) {
        const hit = await early.cached;
        if (hit) return hit.json();
      } else if (early && early.response) {
        const response = await early.response;
        const buffer = response.ok ? await response.arrayBuffer() : null;
        // Only trust the unhashed copy if it is exactly the file index.json names.
        if (buffer && (await matchesHash(buffer, hash))) {
          if (window.caches) {
            caches.open(DATA_CACHE)
              .then((cache) => cache.put(path + "?h=" + hash, stamped(buffer, "application/json")))
              .catch(() => {});
          }
          store(kind + ":" + slug, hash);
          return JSON.parse(new TextDecoder().decode(buffer));
        }
      }
    } catch (e) {
      /* fall through to the ordinary request */
    }
    const doc = await getHashed(path, hash);
    store(kind + ":" + slug, hash);
    return doc;
  }

  // A service's checks come in two files: the base, which changes only once
  // in many releases and so is nearly always already in this browser, and the
  // tail, the small rest that a release changes. Together they are the checks
  // with all their change points.
  async function getService(svc) {
    let early = window.__early && window.__early.service;
    if (early && early.slug === svc.slug) window.__early.service = null;
    else early = null;
    const [base, tail] = await Promise.all([
      getPart("base", svc.slug, svc.bh, early && early.base),
      getPart("tail", svc.slug, svc.th, early && early.tail),
    ]);
    const units = base.units;
    for (const [n, points] of tail.c) units[n].t = units[n].t.concat(points);
    for (const unit of tail.n) units.push(unit);
    units.sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
    return { slug: base.slug, id: base.id, name: base.name, units };
  }

  App.getHashed = getHashed;

  function loadHashed(kind, hashKey, slug) {
    const id = kind + "/" + slug;
    if (!pending.has(id)) {
      const svc = App.services.find((s) => s.slug === slug);
      const promise = !svc
        ? Promise.reject(new Error("unknown service " + slug))
        : kind === "services"
          ? getService(svc)
          : getHashed("data/" + kind + "/" + encodeURIComponent(slug) + ".json", svc[hashKey]);
      promise.catch(() => pending.delete(id));
      pending.set(id, promise);
    }
    return pending.get(id);
  }

  /** Names of all current checks as [[name, slug, ...]]; fetched on the first search. */
  App.loadSearch = function () {
    if (!pending.has("search")) {
      const promise = Promise.all(App.searchHashes.map((hash, i) =>
        getHashed("data/search/" + i + ".json", hash))).then((docs) => docs.flatMap((doc) => doc.units)
          .sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0)));
      promise.catch(() => pending.delete("search"));
      pending.set("search", promise);
    }
    return pending.get("search");
  };

  /** Checks of a service with their outcome change points. */
  App.loadService = (slug) => loadHashed("services", "h", slug);
  /** Failure details and per-operation counts; only fetched when someone opens them. */
  App.loadDetails = (slug) => loadHashed("details", "dh", slug);
  /** Which steps of which checks call each operation; fetched when an operation is opened. */
  /** What the evaluation suite says each check does; none in older data. */
  App.loadAbout = (slug) => {
    const svc = App.services.find((s) => s.slug === slug);
    return svc && svc.ah ? loadHashed("about", "ah", slug) : Promise.resolve({});
  };

  /**
   * The file of a check in the evaluation suite: the Python test of a
   * behavioral check, or the recorded steps of a wire check.
   */
  App.suiteUrl = function (unit) {
    const path = suitePath(unit.id, unit.k, unit.p || "");
    if (!App.suite || !/^(behavioral|wire)(\/[A-Za-z0-9_][A-Za-z0-9_.-]*)+\.(py|json)$/.test(path || "") ||
      path.includes("..")) return null;
    return "https://github.com/aws/aws-emulator-evaluation-suite/blob/" + App.suite + "/" + path;
  };

  // A wire check's file in the evaluation suite, read from GitHub on demand:
  // it holds each step's request and the response AWS gave, which the scores
  // do not. The commit is fixed, so a file never changes.
  const suiteFiles = new Map();
  const MAX_SUITE_FILE = 4 * 1024 * 1024;
  App.loadSuiteFile = function (unit) {
    const page = App.suiteUrl(unit);
    const prefix = "https://github.com/aws/aws-emulator-evaluation-suite/blob/";
    if (!page || !page.startsWith(prefix) || !page.endsWith(".json")) {
      return Promise.reject(new Error("no suite file for " + unit.id));
    }
    const url = "https://raw.githubusercontent.com/aws/aws-emulator-evaluation-suite/" + page.slice(prefix.length);
    if (!suiteFiles.has(url)) {
      const promise = fetch(url, { credentials: "omit", referrerPolicy: "no-referrer" })
        .then((response) => {
          if (!response.ok) throw new Error(url + ": HTTP " + response.status);
          return response.text();
        })
        .then((text) => {
          if (text.length > MAX_SUITE_FILE) throw new Error(url + " is too large");
          return JSON.parse(text);
        });
      promise.catch(() => suiteFiles.delete(url));
      suiteFiles.set(url, promise);
    }
    return suiteFiles.get(url);
  };

  // The data has most paths in short; see shortPath in cmd/ingest/suite.go.
  function suitePath(id, kind, short) {
    if (short.includes("/")) return short;
    if (short === "-") return "";
    if (short === "") {
      const dot = id.indexOf(".");
      if (kind !== "b" || dot < 0) return "";
      return "behavioral/" + id.slice(0, dot) + "/check_" + id.slice(dot + 1).replaceAll("-", "_") + ".py";
    }
    const colon = short.lastIndexOf(":");
    const cut = Number(short.slice(colon + 1));
    if (colon < 0 || !Number.isInteger(cut) || cut > id.length) return "";
    return "wire/" + short.slice(0, colon) + "/" + id.slice(cut) + ".json";
  }

  /** Index of the version named by a URL parameter, or the fallback. */
  // The first version in which a timeline has any checks, or null if none.
  App.firstVersion = function (timeline) {
    const point = timeline.find(([, p, f, s]) => p + f + s > 0);
    return point ? point[0] : null;
  };
  // The last version in which a timeline has any checks, or null if none.
  // A point holds until the next one, so checks that are still there last
  // to the newest version.
  App.lastVersion = function (timeline) {
    for (let i = timeline.length - 1; i >= 0; i--) {
      const [, p, f, s] = timeline[i];
      if (p + f + s === 0) continue;
      return i + 1 < timeline.length ? timeline[i + 1][0] - 1 : App.versions.length - 1;
    }
    return null;
  };
  App.versionParam = function (name, fallback) {
    const tag = App.params.get(name);
    return tag !== null && App.tagIndex.has(tag) ? App.tagIndex.get(tag) : fallback;
  };

  /** [passed, failed, skipped] of a service timeline at a version. */
  App.countsAt = function (timeline, idx) {
    let found = null;
    for (const point of timeline) {
      if (point[0] > idx) break;
      found = point;
    }
    return found ? [found[1], found[2], found[3]] : [0, 0, 0];
  };

  /** The change point of a unit timeline that is in effect at a version. */
  App.pointAt = function (timeline, idx) {
    let found = null;
    for (const point of timeline) {
      if (point[0] > idx) break;
      found = point;
    }
    return found;
  };

  App.stateAt = function (timeline, idx) {
    const point = App.pointAt(timeline, idx);
    return point ? point[1] : "-";
  };

  /** True when a timeline has a change point in (lo, hi]. */
  App.changedBetween = function (timeline, lo, hi) {
    return timeline.some((point) => !point[4] && point[0] > lo && point[0] <= hi);
  };

  App.classify = function (before, after) {
    if (before === after) return "unchanged";
    if (before === "-") return "added";
    if (after === "-") return "removed";
    if (before === "f" && after === "p") return "fixed";
    if (before === "p" && after === "f") return "regressed";
    return "other";
  };
  App.CHANGE_ORDER = ["fixed", "regressed", "added", "removed", "other"];

  // ---------------------------------------------------------------- formatting

  App.num = (n) => new Intl.NumberFormat(App.lang).format(n);

  App.signed = function (n) {
    if (n === 0) return "±0";
    return (n > 0 ? "+" : "−") + App.num(Math.abs(n));
  };

  App.rate = (p, f, s) => (p + f + s > 0 ? p / (p + f + s) : null);

  // A rate as it is shown with so many decimals, counted in its last digit:
  // rounded, except that only a rate of exactly 100% is shown as 100%. One
  // failure in a hundred thousand must not read as "everything passes".
  function shownRate(rate, digits) {
    const top = 100 * 10 ** digits;
    const n = Math.round(rate * top);
    return n >= top && rate < 1 ? top - 1 : n;
  }
  const pctText = (rate, digits) => (rate === null ? "–" : (shownRate(rate, digits) / 10 ** digits).toFixed(digits) + "%");

  App.pct = (rate) => pctText(rate, 3);
  // The short form, for tables: one decimal.
  App.pctShort = (rate) => pctText(rate, 1);

  /** A rate for a large figure: the decimals are drawn smaller than the whole part. */
  App.pctParts = function (rate) {
    const text = App.pct(rate);
    const dot = text.indexOf(".");
    if (dot < 0) return [text];
    return [text.slice(0, dot), el("span", { class: "decimals", text: text.slice(dot) })];
  };

  // The difference between two rates, in points. It is taken between the
  // rates as they are shown (with the same number of decimals), so that
  // "75.2% → 77.9%" always comes with "+2.7", never with "+2.6".
  App.pointsDelta = function (from, to, digits = 3) {
    if (from === null || to === null) return "–";
    const scale = 10 ** digits;
    const delta = (shownRate(to, digits) - shownRate(from, digits)) / scale;
    const sign = delta === 0 ? "±" : delta > 0 ? "+" : "−";
    return sign + Math.abs(delta).toFixed(digits) + " " + App.t("points");
  };

  // Times are shown in UTC, or in Japan time when the page is in Japanese,
  // and always say which, so a reader never has to guess the zone.
  // Times are shown in the reader's own time zone when the browser tells it,
  // and in UTC otherwise. The zone is always named next to the time.
  App.timeZone = (() => {
    try {
      const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
      new Intl.DateTimeFormat("en", { timeZone: zone }); // throws if unusable
      return zone || "UTC";
    } catch (error) {
      return "UTC";
    }
  })();

  App.date = function (iso) {
    if (!iso) return "";
    return new Intl.DateTimeFormat(App.lang, {
      year: "numeric", month: "short", day: "numeric",
      hour: "2-digit", minute: "2-digit", hourCycle: "h23",
      timeZone: App.timeZone, timeZoneName: "short",
    }).format(new Date(iso));
  };

  /** The calendar day of a time, as YYYY-MM-DD in the same time zone as App.date. */
  App.day = function (iso) {
    if (!iso) return "";
    const parts = new Intl.DateTimeFormat("en", {
      year: "numeric", month: "2-digit", day: "2-digit", timeZone: App.timeZone,
    }).formatToParts(new Date(iso));
    const get = (type) => parts.find((part) => part.type === type).value;
    return get("year") + "-" + get("month") + "-" + get("day");
  };

  App.versionLabel = function (idx) {
    const v = App.versions[idx];
    const day = App.day(v.publishedAt);
    const latest = idx === App.latest ? " (" + App.t("version.latest") + ")" : "";
    return v.tag + (day ? " · " + day : "") + latest;
  };

  // The versions from index to (the newest by default) down to index from
  // (the oldest by default).
  App.fillVersions = function (select, selected, noneKey, from, to) {
    select.textContent = "";
    if (noneKey) select.append(el("option", { value: "", text: App.t(noneKey) }));
    const top = to === undefined || to === null ? App.versions.length - 1 : to;
    for (let i = top; i >= (from || 0); i--) {
      select.append(el("option", { value: App.versions[i].tag, text: App.versionLabel(i) }));
    }
    select.value = selected === null || selected === undefined ? "" : App.versions[selected].tag;
  };

  App.releaseUrl = (tag) => SOURCE_URL + "/releases/tag/" + encodeURIComponent(tag);
  App.commitUrl = (sha) => SOURCE_URL + "/commit/" + encodeURIComponent(sha);

  // ---------------------------------------------------------------- UI pieces

  // The marks are drawn with straight strokes and sharp corners rather than
  // typed as characters, so they look the same, and as crisp, in every font.
  // Each is centred by its ink, not only by its box: the check sits a little
  // high in its box, as its weight gathers at the bottom corner.
  const ICON_PATHS = {
    p: "M4 7.8 6.75 10.55 12 5.3",
    f: "M4.5 4.5 11.5 11.5M11.5 4.5 4.5 11.5",
    s: "M4 8h8",
  };

  /** A decorative mark for a status code (p, f, s or -), in the text colour. */
  App.icon = function (code) {
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    const attrs = {
      class: "icon", viewBox: "0 0 16 16", "aria-hidden": "true", focusable: "false",
      fill: "none", stroke: "currentColor", "stroke-width": "2.5",
      "stroke-linecap": "square", "stroke-linejoin": "miter",
    };
    for (const k in attrs) svg.setAttribute(k, attrs[k]);
    const shape = ICON_PATHS[code]
      ? document.createElementNS(ns, "path")
      : document.createElementNS(ns, "circle");
    if (ICON_PATHS[code]) shape.setAttribute("d", ICON_PATHS[code]);
    else {
      shape.setAttribute("cx", "8");
      shape.setAttribute("cy", "8");
      shape.setAttribute("r", "4");
      shape.setAttribute("stroke-width", "1.75");
    }
    svg.append(shape);
    return svg;
  };

  // Each service in one category, named on its icon. A service not listed
  // yet is in "other".
  const CATEGORIES = {
    compute: {
      services:
        "ec2 ec2instanceconnect autoscaling autoscalingplans applicationautoscaling batch " +
        "elasticbeanstalk lightsail imagebuilder outposts pcs evs gamelift",
    },
    containers: {
      services:
        "ecs eks eksauth ecr ecrpublic",
    },
    serverless: {
      services:
        "lambda lambdacore lambdamicrovms lambdaweb serverlessapplicationrepository",
    },
    storage: {
      services:
        "s3 s3control s3files s3outposts s3tables s3vectors ebs efs fsx storagegateway backup " +
        "backupgateway backupsearch dlm drs rbin",
    },
    database: {
      services:
        "dynamodb dynamodbstreams dax rds rdsdata docdb docdbelastic dsql elasticache memorydb " +
        "keyspaces keyspacesstreams neptune neptunedata neptunegraph timestreaminfluxdb " +
        "simpledbv2 odb pi",
    },
    analytics: {
      services:
        "athena emr emrserverless emrcontainers glue databrew kinesis kinesisanalyticsv2 firehose " +
        "kafka kafkaconnect opensearch opensearchserverless elasticsearchservice osis quicksight " +
        "redshift redshiftdata redshiftserverless lakeformation datazone dataexchange cleanrooms " +
        "cleanroomsml entityresolution",
    },
    networking: {
      services:
        "vpclattice cloudfront cloudfrontkeyvaluestore route53 route53domains " +
        "route53globalresolver route53profiles route53resolver route53recoverycluster " +
        "route53recoverycontrolconfig arcregionswitch arczonalshift directconnect " +
        "globalaccelerator elasticloadbalancing elasticloadbalancingv2 networkmanager " +
        "interconnect servicediscovery rtbfabric",
    },
    integration: {
      services:
        "apigateway apigatewayv2 apigatewaymanagementapi appsync sqs sns mq eventbridge " +
        "eventbridgev2 cloudwatchevents pipes scheduler schemas sfn swf appflow appintegrations " +
        "appfabric mwaa mwaaserverless b2bi",
    },
    security: {
      services:
        "iam sts kms acm acmpca secretsmanager cognitoidentity cognitoidentityprovider guardduty " +
        "inspector2 inspectorscan macie2 securityhub securitylake securityir securityagent " +
        "detective shield wafv2 fms networkfirewall networksecuritymanager accessanalyzer " +
        "cloudhsmv2 paymentcryptography paymentcryptographydata pcaconnectorad pcaconnectorscep " +
        "rolesanywhere verifiedpermissions signer signerdata sso ssoadmin ssooidc identitystore " +
        "directoryservice directoryservicedata signin artifact mpa",
    },
    management: {
      services:
        "cloudformation cloudcontrol ssm ssmguiconnect ssmquicksetup ssmsap configservice " +
        "controltower controlcatalog account servicecatalog servicequotas resourcegroups " +
        "resourcegroupstaggingapi resourceexplorer2 ram licensemanager " +
        "licensemanagerlinuxsubscriptions licensemanagerusersubscriptions appconfig appconfigdata " +
        "trustedadvisor wellarchitected health support supportapp supportauthz launchwizard " +
        "computeoptimizer computeoptimizerautomation chatbot notifications notificationscontacts " +
        "resiliencehub resiliencehubv2 fis uxc sustainability",
    },
    monitoring: {
      services:
        "cloudwatch cloudwatchlogs cloudwatchomni cloudtrail cloudtraildata xray synthetics rum " +
        "applicationinsights applicationsignals internetmonitor networkflowmonitor networkmonitor " +
        "amp grafana oam observabilityadmin aiops codeguruprofiler",
    },
    devtools: {
      services:
        "codeartifact codebuild codecommit codeconnections codedeploy codepipeline " +
        "codestarconnections codestarnotifications devicefarm amplify amplifybackend " +
        "amplifyuibuilder devopsagent",
    },
    ai: {
      services:
        "bedrock bedrockagent bedrockagentcore bedrockagentcorecontrol bedrockagentruntime " +
        "bedrockdataautomation bedrockdataautomationruntime bedrockruntime sagemaker " +
        "sagemakerfeaturestoreruntime sagemakerjobruntime sagemakermetrics sagemakerruntime " +
        "sagemakertrainingsessionruntime comprehend comprehendmedical rekognition textract " +
        "translate transcribe transcribestreaming polly lexmodelsv2 lexruntimev2 personalize " +
        "personalizeevents personalizeruntime qconnect wisdom novaact agentregistry " +
        "agentregistrycontrol",
    },
    communication: {
      services:
        "ses sesv2 pinpoint pinpointsmsvoice pinpointsmsvoicev2 endusermessaging socialmessaging " +
        "mailmanager connect connectcampaigns connectcampaignsv2 connectcases connectcontactlens " +
        "connecthealth connectparticipant customerprofiles chimesdkidentity " +
        "chimesdkmediapipelines chimesdkmeetings chimesdkmessaging chimesdkvoice wickr",
    },
    media: {
      services:
        "mediaconnect mediaconvert medialive mediapackage mediapackagev2 mediapackagevod " +
        "mediatailor ivs ivschat ivsrealtime kinesisvideo kinesisvideoarchivedmedia " +
        "kinesisvideomedia kinesisvideosignaling kinesisvideowebrtcstorage elementalinference " +
        "deadline gameliftstreams",
    },
    iot: {
      services:
        "iot iotdataplane iotdeviceadvisor iotjobsdataplane iotmanagedintegrations " +
        "iotsecuretunneling iotsitewise iottwinmaker iotwireless greengrassv2",
    },
    location: {
      services:
        "location geomaps geoplaces georoutes",
    },
    enduser: {
      services:
        "workspaces workspacesinstances appstream",
    },
    migration: {
      services:
        "mgn databasemigrationservice datasync transfer",
    },
    billing: {
      services:
        "billing billingconductor budgets bcmdashboards bcmdataexports bcmpricingcalculator " +
        "bcmrecommendedactions costandusagereportservice costexplorer costoptimizationhub " +
        "freetier invoicing pricing pricingplanmanager savingsplans taxsettings " +
        "marketplaceagreement marketplacecatalog marketplacedeployment marketplacediscovery " +
        "marketplaceentitlementservice marketplacemetering marketplacereporting " +
        "partnercentralaccount partnercentralbenefits partnercentralchannel " +
        "partnercentralrevenuemeasurement partnercentralselling",
    },
    other: {
      services:
        "braket groundstation supplychain omics healthlake medicalimaging continuum",
    },
  };
  const CATEGORY_OF = new Map();
  for (const [name, cat] of Object.entries(CATEGORIES)) {
    for (const slug of cat.services.split(" ")) CATEGORY_OF.set(slug, name);
  }
  App.category = (slug) => CATEGORY_OF.get(slug) || "other";

  // icons.js lists each icon file once, with the services and categories
  // drawn with it; read into one map, slug (or "category:" + name) -> file.
  let iconMap = null;
  function iconFiles() {
    if (iconMap) return iconMap;
    iconMap = new Map();
    for (const [file, services, categories] of self.SERVICE_ICONS || []) {
      for (const slug of services.split(" ")) if (slug) iconMap.set(slug, file);
      for (const cat of (categories || "").split(" ")) if (cat) iconMap.set("category:" + cat, file);
    }
    return iconMap;
  }
  const iconFile = (slug) => iconFiles().get(slug) || iconFiles().get("category:" + App.category(slug));

  // The page fetches the icons itself, not the style sheet, so that it can
  // choose their order and draw them the moment they are in. Each file is
  // fetched once and kept in memory as a data: URL (the policy allows data:
  // images); an icon drawn again, for another version or order, is drawn at
  // once. Files are fetched a few at a time, in the order of where their
  // icons are: on the screen, top first, then below it, then above it. A
  // page that knows its first icons before its data asks for them first
  // (App.preloadIcons), so that they are in when the list is drawn.
  const ICON_FETCHES = 6;
  const iconURLs = new Map(); // file -> data: URL
  const iconWaiting = new Map(); // file -> icons to draw with it
  const iconPreload = new Map(); // file -> its place among those asked for first
  const iconQueued = new Set(); // files to fetch
  const iconStarted = new Set(); // files fetched or being fetched
  const iconDone = new Map(); // file -> promise settled once it is fetched (or failed)
  let iconOrder = [];
  let iconFetching = 0;
  let iconFrame = 0;

  function drawIcon(node, dataURL) {
    const url = 'url("' + dataURL + '")';
    node.style.setProperty("-webkit-mask-image", url);
    node.style.setProperty("mask-image", url);
    node.classList.add("is-drawn");
  }

  async function fetchIcon(file) {
    try {
      const response = await fetch("assets/icons/" + file + ".svg");
      if (!response.ok) throw new Error("HTTP " + response.status);
      const url = "data:image/svg+xml," + encodeURIComponent(await response.text());
      iconURLs.set(file, url);
      for (const node of iconWaiting.get(file) || []) drawIcon(node, url);
    } catch (e) {
      // Not drawn: the box stays empty, and the name beside it in place.
    }
    iconWaiting.delete(file);
    iconDone.get(file)?.resolve();
  }

  function iconSettled(file) {
    if (!iconDone.has(file)) {
      let resolve;
      const promise = new Promise((r) => (resolve = r));
      iconDone.set(file, { promise, resolve });
    }
    return iconDone.get(file).promise;
  }

  function pumpIcons() {
    while (iconFetching < ICON_FETCHES && iconOrder.length) {
      const file = iconOrder.shift();
      if (!iconQueued.delete(file)) continue;
      iconStarted.add(file);
      iconFetching++;
      fetchIcon(file).finally(() => {
        iconFetching--;
        pumpIcons();
      });
    }
  }

  // Where a file's first icon is: the lower, the sooner it is fetched. A
  // file asked for before its icons are drawn keeps its place in that ask,
  // after every icon on the page.
  function iconPlace(file) {
    let best = Infinity;
    for (const node of iconWaiting.get(file) || []) {
      if (!node.isConnected) continue;
      const r = node.getBoundingClientRect();
      if (!r.width) continue; // not shown (in a closed section)
      best = Math.min(best, r.bottom > 0 ? r.top : 1e7 - r.bottom);
    }
    return best < Infinity ? best : iconPreload.has(file) ? iconPreload.get(file) : Infinity;
  }

  function orderIcons() {
    iconFrame = 0;
    iconOrder = [...iconQueued]
      .map((file) => [iconPlace(file), file])
      .sort((a, b) => a[0] - b[0])
      .map(([, file]) => file);
    pumpIcons();
  }

  function queueIcon(file) {
    if (iconStarted.has(file)) return;
    iconQueued.add(file);
    // Once the icons are on the page, where they are is known.
    if (!iconFrame) iconFrame = requestAnimationFrame(orderIcons);
  }

  /**
   * Fetches, before they are drawn, the icons of the services a page shows
   * first, in that order. The promise settles once they are in, or after
   * wait ms: a page waits for it before drawing, so that its icons come
   * with it, but not for long.
   */
  App.preloadIcons = function (slugs, wait = 400) {
    const files = [];
    slugs.forEach((slug, i) => {
      const file = iconFile(slug);
      if (!file || iconURLs.has(file)) return;
      files.push(iconSettled(file));
      if (iconStarted.has(file) || iconPreload.has(file)) return;
      iconPreload.set(file, 2e7 + i);
      iconQueued.add(file);
    });
    orderIcons();
    return Promise.race([Promise.all(files), new Promise((r) => setTimeout(r, wait))]);
  };

  /**
   * The AWS Architecture Icon of a service, made plain (cmd/icons): a mask
   * over the colour of the text, so it follows the theme. A service with no
   * icon of its own has its category's. Decorative; its title names the
   * category. Until its file is in (or without it) the box stays empty, so
   * the name beside it does not move.
   */
  App.serviceIcon = function (slug) {
    const name = App.category(slug);
    const icon = el("span", { class: "svc-icon", "aria-hidden": "true", title: App.t("cat." + name) });
    const file = iconFile(slug);
    if (!file) return icon;
    const ready = iconURLs.get(file);
    if (ready) {
      drawIcon(icon, ready);
    } else {
      if (!iconWaiting.has(file)) iconWaiting.set(file, []);
      iconWaiting.get(file).push(icon);
      queueIcon(file);
    }
    return icon;
  };

  /** Status is always an icon plus words, never colour alone. */
  App.badge = function (code) {
    return el(
      "span",
      { class: "badge badge-" + (code === "-" ? "x" : code) },
      el("span", { class: "badge-icon", "aria-hidden": "true" }, App.icon(code)),
      App.t("status." + code)
    );
  };

  /** Decorative stacked bar; callers put the same numbers next to it as text. */
  // With most, the bar is drawn on a scale of that many checks, so that
  // its parts keep their length when other parts grow: a pass rate that
  // fell while as many checks pass shows as a green part as long as before.
  App.bar = function (p, f, s, most) {
    const total = p + f + s;
    const bar = el("span", {
      class: "bar",
      "aria-hidden": "true",
      title: App.t("bar.label", { p: App.num(p), f: App.num(f), s: App.num(s) }),
    });
    if (total === 0) return bar;
    for (const [value, cls] of [[p, "seg-p"], [f, "seg-f"], [s, "seg-s"]]) {
      if (value > 0) {
        bar.append(el("span", { class: "seg " + cls, style: "flex-grow:" + value }));
      }
    }
    if (most > total) {
      bar.classList.add("bar-scaled");
      bar.append(el("span", { class: "seg seg-rest", style: "flex-grow:" + (most - total) }));
    }
    return bar;
  };

  // The bar of a summary, on the scale of the most checks of any version,
  // and its legend.
  App.summaryBar = function (p, f, s, most) {
    const bar = App.bar(p, f, s, most);
    bar.classList.add("bar-large");
    return [bar, el("ul", { class: "legend" },
      ...["p", "f", "s"].map((code) => el("li", {}, App.badge(code))))];
  };

  /**
   * The tiles of a summary: pass rate, passed, failed, skipped and all
   * checks, from [passed, failed, skipped]. With the counts of an earlier
   * version, as on the comparison page and on a service page compared with
   * another version, each tile also says how it changed.
   */
  // keepShape: a page that compares at times gives the tiles, with nothing
  // compared with, the shape they have when compared, so that switching
  // between the two moves nothing under them.
  App.summaryTiles = function (after, before, keepShape) {
    const [p, f, s] = after;
    const rate = App.rate(p, f, s);
    if (!before) {
      // An empty note sets the line as a change would.
      const blank = keepShape ? "\u00a0" : null;
      return [
        App.tile(App.t("stat.rate"), App.pctParts(rate), blank, keepShape ? "tile-hero tile-wide" : "tile-hero"),
        App.tile(App.t("stat.passed"), App.num(p), blank),
        App.tile(App.t("stat.failed"), App.num(f), blank),
        App.tile(App.t("stat.skipped"), App.num(s), blank),
        App.tile(App.t("stat.units"), App.num(p + f + s), blank),
      ];
    }
    const [bp, bf, bs] = before;
    const rateBefore = App.rate(bp, bf, bs);
    return [
      App.tile(App.t("stat.rate"), [...App.pctParts(rateBefore), " → ", ...App.pctParts(rate)],
        App.pointsDelta(rateBefore, rate), "tile-hero tile-wide"),
      App.tile(App.t("stat.passed"), App.num(p), App.signed(p - bp)),
      App.tile(App.t("stat.failed"), App.num(f), App.signed(f - bf)),
      App.tile(App.t("stat.skipped"), App.num(s), App.signed(s - bs)),
      App.tile(App.t("stat.units"), App.num(p + f + s), App.signed(p + f + s - bp - bf - bs)),
    ];
  };

  /** The tiles of the checks changed, from {fixed, regressed, ...}. */
  App.changeTiles = (counts) => App.CHANGE_ORDER.map((name) =>
    App.tile(App.t("change." + name), typeof counts[name] === "number" ? App.num(counts[name]) : counts[name],
      ["fixed", "regressed", "other"].includes(name) ? App.t("change." + name + ".desc") : null));

  App.tile = function (label, value, note, extraClass) {
    return el(
      "div",
      { class: "tile" + (extraClass ? " " + extraClass : "") },
      el("dt", { text: label }),
      el("dd", {}, typeof value === "string"
        ? el("span", { class: "tile-value", text: value })
        : el("span", { class: "tile-value" }, value),
        note ? el("span", { class: "tile-note", text: note }) : null)
    );
  };

  /**
   * A sortable data table.
   * columns: [{key, label, num, value(row), cell(row), sortable}]
   * state:   {key, dir} — kept by the caller so the order survives a redraw.
   */
  App.table = function (options) {
    const { columns, rows, state, caption, rowHeader } = options;
    const table = el("table", { class: "data" }, el("caption", { class: "sr-only", text: caption }));
    const headRow = el("tr");
    const tbody = el("tbody");
    const headers = new Map();

    function drawBody() {
      const column = columns.find((c) => c.key === state.key) || columns[0];
      const sign = state.dir === "desc" ? -1 : 1;
      const sorted = rows.slice().sort((a, b) => {
        const x = column.value(a);
        const y = column.value(b);
        if (x === y) return 0;
        if (x === null) return 1;
        if (y === null) return -1;
        return (typeof x === "string" ? x.localeCompare(y) : x - y) * sign;
      });
      tbody.textContent = "";
      for (const row of sorted) {
        const tr = el("tr");
        for (const c of columns) {
          const content = c.cell ? c.cell(row) : String(c.value(row));
          const isHeader = c.key === rowHeader;
          tr.append(
            el(isHeader ? "th" : "td", { class: c.num ? "num" : null, scope: isHeader ? "row" : null },
              content)
          );
        }
        tbody.append(tr);
      }
      for (const [key, th] of headers) {
        if (key === state.key) {
          th.setAttribute("aria-sort", state.dir === "desc" ? "descending" : "ascending");
        } else {
          th.removeAttribute("aria-sort");
        }
      }
    }

    for (const c of columns) {
      const th = el("th", { scope: "col", class: c.num ? "num" : null });
      if (c.sortable === false) {
        th.textContent = c.label;
      } else {
        headers.set(c.key, th);
        th.append(
          el("button", {
            type: "button",
            class: "sort",
            title: App.t("sort.hint", { col: c.label }),
            onclick: () => {
              if (state.key === c.key) state.dir = state.dir === "desc" ? "asc" : "desc";
              else {
                state.key = c.key;
                state.dir = c.num ? "desc" : "asc";
              }
              drawBody();
            },
          }, c.label, el("span", { class: "sort-icon", "aria-hidden": "true" }))
        );
      }
      headRow.append(th);
    }
    table.append(el("thead", {}, headRow), tbody);
    drawBody();
    return App.scrollable(table, caption);
  };

  /** Wide tables scroll sideways inside a keyboard-focusable region. */
  App.scrollable = function (table, label) {
    return el("div", { class: "table-wrap", role: "region", "aria-label": label, tabindex: "0" }, table);
  };

  /**
   * Replaces what target holds with nodes. With keep, a table drawn again
   * for another version stays scrolled where the reader left it.
   */
  App.replaceKeepingScroll = function (target, nodes, keep) {
    const old = target.querySelector(".table-wrap");
    const at = keep && old ? [old.scrollTop, old.scrollLeft] : null;
    target.replaceChildren(...nodes);
    const wrap = target.querySelector(".table-wrap");
    if (at && wrap) {
      wrap.scrollTop = at[0];
      wrap.scrollLeft = at[1];
    }
  };

  // ---------------------------------------------------------------- trend chart

  /**
   * Line charts over versions, each panel in a frame of its own on the same
   * time axis: the pass rate, and under it the number of checks passed and
   * failed on one scale from zero. A drop in the rate reads with them: the
   * passes fell, or new failing checks came in while the passes held.
   * points: [{tag, rate (0..1 or null), p, f, s}], one per version.
   */
  App.trend = function (container, points, options) {
    // Redrawing must not take the keyboard away from the chart.
    let refocus = container.contains(document.activeElement) &&
      document.activeElement.tagName.toLowerCase() === "svg";
    container.textContent = "";
    const valid = points.filter((pt) => pt.rate !== null);
    if (valid.length < 2) {
      container.append(el("p", { class: "muted", text: App.t("trend.single") }));
      return;
    }
    const wrap = el("div", { class: "chart" });
    const tip = el("div", { class: "chart-tip", hidden: true });
    container.append(wrap);

    const values = points.map((pt) => (pt.rate === null ? null : pt.rate * 100));
    const n = points.length;

    // Each panel: its names and values in a row above its frame, so that no
    // label is drawn over a line.
    const panels = [];
    {
      let lo = Math.min(...valid.map((pt) => pt.rate * 100));
      let hi = Math.max(...valid.map((pt) => pt.rate * 100));
      const pad = Math.max((hi - lo) * 0.15, 0.5);
      lo = Math.max(0, lo - pad);
      hi = Math.min(100, hi + pad);
      panels.push({
        lo, hi, ticks: [lo, (lo + hi) / 2, hi], tick: (v) => v.toFixed(1) + "%",
        series: [{ kind: "rate", name: App.t("col.rate"), values,
          text: (i) => App.pctShort(points[i].rate) }],
      });
    }
    {
      // Passed and failed share one scale from zero, so that a change in one
      // can be set against a change in the other.
      const series = [["col.passed", "p", "pass"], ["col.failed", "f", "fail"]].map(([key, field, kind]) => {
        const vals = points.map((pt, i) => (values[i] === null ? null : pt[field]));
        return { kind, name: App.t(key), values: vals, text: (i) => App.num(vals[i]) };
      });
      const max = Math.max(1, ...series.flatMap((sr) => sr.values.filter((v) => v !== null)));
      const mag = Math.pow(10, Math.floor(Math.log10(max / 3)));
      const step = Math.max(1, [1, 2, 5, 10].map((k) => k * mag).find((st) => st * 3 >= max));
      const hi = Math.ceil(max / step) * step;
      const ticks = [];
      for (let v = 0; v <= hi; v += step) ticks.push(v);
      panels.push({ lo: 0, hi, ticks, tick: (v) => App.num(v), series });
    }
    const PLOT = 120; // the height of a panel's plot
    const TITLE = 18; // the row above a frame for the panel's names
    const PAD = 6; // inside a frame, around its plot
    const GAP = 16; // below a frame
    const m = { l: 52, r: 20 };
    let top = 0;
    for (const p of panels) {
      p.title = top + 12;
      p.y0 = top + TITLE + PAD;
      p.y1 = p.y0 + PLOT;
      top = p.y1 + PAD + GAP;
    }
    const H = panels[panels.length - 1].y1 + PAD + 24;
    m.t = panels[0].y0;
    // Every line, with the panel it is drawn in. A panel's first series is
    // drawn last, so that it lies on top where lines cross (passed over
    // failed); its legend keeps the series' own order.
    const lines = panels.flatMap((p) => p.series.map((sr) => ({ p, sr })).reverse());
    let width = 0;
    let selected = options ? options.selected : null;
    let commit = null; // timer that reports the version chosen with the keyboard

    function draw() {
      const W = Math.max(wrap.clientWidth, 280);
      if (W === width) return;
      width = W;
      const x = (i) => m.l + (i / (n - 1)) * (W - m.l - m.r);
      const y = (p, v) => p.y1 - ((v - p.lo) / (p.hi - p.lo)) * PLOT;
      const last = panels[panels.length - 1];
      const svgNS = "http://www.w3.org/2000/svg";
      const svg = document.createElementNS(svgNS, "svg");
      const add = (parent, name, attrs, text) => {
        const node = document.createElementNS(svgNS, name);
        for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
        if (text !== undefined) node.textContent = text;
        parent.append(node);
        return node;
      };
      svg.setAttribute("width", W);
      svg.setAttribute("height", H);
      svg.setAttribute("role", "img");
      svg.setAttribute(
        "aria-label",
        App.t("trend.aria", {
          n: n,
          first: valid[0].tag,
          firstRate: App.pctShort(valid[0].rate),
          firstP: App.num(valid[0].p),
          firstF: App.num(valid[0].f),
          last: valid[valid.length - 1].tag,
          lastRate: App.pctShort(valid[valid.length - 1].rate),
          lastP: App.num(valid[valid.length - 1].p),
          lastF: App.num(valid[valid.length - 1].f),
        })
      );

      for (const p of panels) {
        add(svg, "rect", { class: "panel", x: m.l - PAD, y: p.y0 - PAD,
          width: W - m.l - m.r + 2 * PAD, height: PLOT + 2 * PAD, rx: 4 });
        for (const tick of p.ticks) {
          add(svg, "line", { class: "grid", x1: m.l, x2: W - m.r, y1: y(p, tick), y2: y(p, tick) });
          add(svg, "text", { class: "axis", x: m.l - 10, y: y(p, tick) + 4, "text-anchor": "end" },
            p.tick(tick));
        }
        // A panel of more than one line names each beside a square of its colour.
        const title = add(svg, "text", { class: "panel-title", x: m.l - PAD, y: p.title });
        const legend = p.series.length > 1;
        p.series.forEach((sr, k) => {
          if (legend) add(title, "tspan", { class: "swatch swatch-" + sr.kind, dx: k ? 14 : 0 }, "\u25A0");
          add(title, "tspan", { dx: legend ? 4 : 0 }, sr.name);
          sr.value = add(title, "tspan", { class: "panel-value", dx: 4 });
        });
      }
      for (const { p, sr } of lines) {
        let path = "";
        let pen = false;
        sr.values.forEach((v, i) => {
          if (v === null) {
            pen = false;
            return;
          }
          path += (pen ? "L" : "M") + x(i).toFixed(1) + " " + y(p, v).toFixed(1);
          pen = true;
        });
        add(svg, "path", { class: "line line-" + sr.kind, d: path });
      }
      add(svg, "text", { class: "axis", x: m.l, y: H - 8, "text-anchor": "start" }, points[0].tag);
      add(svg, "text", { class: "axis", x: W - m.r, y: H - 8, "text-anchor": "end" },
        points[n - 1].tag);

      // The selected version; it follows the pointer while dragging. Each
      // panel's row shows its value there, or at the latest version.
      const marker = add(svg, "line", { class: "marker", y1: m.t, y2: last.y1, visibility: "hidden" });
      const markerDots = lines.map(({ sr }) =>
        add(svg, "circle", { class: "dot dot-" + sr.kind, r: 5, visibility: "hidden" }));
      const select = (i) => {
        const shown = i !== undefined && i !== null && values[i] !== null && values[i] !== undefined;
        if (shown && options && options.onSelect) {
          svg.setAttribute("aria-valuenow", i);
          svg.setAttribute("aria-valuetext", points[i].tag + ", " + App.pctShort(points[i].rate) + ", " +
            App.t("bar.label", { p: App.num(points[i].p), f: App.num(points[i].f), s: App.num(points[i].s) }));
        }
        const at = shown ? i : values.findLastIndex((v) => v !== null);
        for (const { sr } of lines) sr.value.textContent = sr.text(at);
        marker.setAttribute("visibility", shown ? "visible" : "hidden");
        lines.forEach(({ p, sr }, k) => {
          markerDots[k].setAttribute("visibility", shown ? "visible" : "hidden");
          if (!shown) return;
          markerDots[k].setAttribute("cx", x(i));
          markerDots[k].setAttribute("cy", y(p, sr.values[i]));
        });
        if (!shown) return;
        marker.setAttribute("x1", x(i));
        marker.setAttribute("x2", x(i));
      };
      select(selected);
      const hoverLine = add(svg, "line", { class: "cross", y1: m.t, y2: last.y1, visibility: "hidden" });
      const hoverDots = lines.map(({ sr }) =>
        add(svg, "circle", { class: "dot dot-" + sr.kind, r: 5, visibility: "hidden" }));

      function nearest(event) {
        const box = svg.getBoundingClientRect();
        const raw = Math.round(((event.clientX - box.left - m.l) / (W - m.l - m.r)) * (n - 1));
        let i = Math.min(n - 1, Math.max(0, raw));
        for (let d = 0; d < n; d++) {
          if (values[i - d] !== undefined && values[i - d] !== null) return i - d;
          if (values[i + d] !== undefined && values[i + d] !== null) return i + d;
        }
        return i;
      }
      svg.addEventListener("pointermove", (event) => {
        const i = nearest(event);
        const pt = points[i];
        hoverLine.setAttribute("x1", x(i));
        hoverLine.setAttribute("x2", x(i));
        hoverLine.setAttribute("visibility", "visible");
        lines.forEach(({ p, sr }, k) => {
          hoverDots[k].setAttribute("cx", x(i));
          hoverDots[k].setAttribute("cy", y(p, sr.values[i]));
          hoverDots[k].setAttribute("visibility", "visible");
        });
        tip.textContent = "";
        tip.append(...[
          el("strong", { text: pt.tag }),
          pt.at ? el("span", { class: "muted", text: App.date(pt.at) }) : null,
          el("span", { text: App.pctShort(pt.rate) }),
          el("span", { class: "muted",
            text: App.t("bar.label", { p: App.num(pt.p), f: App.num(pt.f), s: App.num(pt.s) }) }),
        ].filter(Boolean));
        tip.hidden = false;
        // Beside the pointer, never under it: to its right, or to its left
        // when there is no room; a finger hides more than a mouse pointer.
        const box = wrap.getBoundingClientRect();
        const px = event.clientX - box.left;
        const py = event.clientY - box.top;
        const gap = event.pointerType === "touch" ? 32 : 16;
        const tw = tip.offsetWidth;
        const th = tip.offsetHeight;
        const left = px + gap + tw <= W ? px + gap : Math.max(0, px - gap - tw);
        tip.style.left = left + "px";
        tip.style.top = Math.min(Math.max(0, H - th), Math.max(0, py - th / 2)) + "px";
      });
      svg.addEventListener("pointerleave", () => {
        tip.hidden = true;
        hoverLine.setAttribute("visibility", "hidden");
        for (const dot of hoverDots) dot.setAttribute("visibility", "hidden");
      });
      if (options && options.onSelect) {
        // Pressing selects a version; dragging walks through versions, calling
        // onScrub on the way, and onSelect once the pointer is released.
        svg.classList.add("clickable");
        let dragging = false;
        const scrub = (event) => {
          const i = nearest(event);
          if (i === selected) return;
          selected = i;
          select(i);
          if (options.onScrub) options.onScrub(i);
        };
        // The chart is a slider over the versions: once it has the focus,
        // the arrow keys step through them.
        svg.setAttribute("role", "slider");
        svg.setAttribute("tabindex", "0");
        svg.setAttribute("aria-valuemin", 0);
        svg.setAttribute("aria-valuemax", n - 1);
        select(selected);
        svg.addEventListener("keydown", (event) => {
          const step = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1,
            PageDown: -10, PageUp: 10, Home: -n, End: n }[event.key];
          if (!step || event.altKey || event.ctrlKey || event.metaKey) return;
          event.preventDefault();
          let i = Math.min(n - 1, Math.max(0, (selected === null || selected === undefined ? n - 1 : selected) + step));
          // Skip versions without a rate, in the direction of travel, then back.
          const dir = step > 0 ? 1 : -1;
          while (values[i] === null && i + dir >= 0 && i + dir < n) i += dir;
          while (values[i] === null && i - dir >= 0 && i - dir < n) i -= dir;
          if (i === selected || values[i] === null) return;
          selected = i;
          select(i);
          if (options.onScrub) options.onScrub(i);
          clearTimeout(commit);
          commit = setTimeout(() => options.onSelect(selected), 500);
        });
        svg.addEventListener("pointerdown", (event) => {
          if (event.button !== 0) return;
          dragging = true;
          svg.setPointerCapture(event.pointerId);
          event.preventDefault();
          svg.focus({ preventScroll: true });
          scrub(event);
        });
        svg.addEventListener("pointermove", (event) => {
          if (dragging) scrub(event);
        });
        const finish = (event) => {
          if (!dragging) return;
          dragging = false;
          if (event.type === "pointerup") options.onSelect(selected);
        };
        svg.addEventListener("pointerup", finish);
        svg.addEventListener("pointercancel", finish);
      }
      refocus = refocus || wrap.contains(document.activeElement);
      wrap.textContent = "";
      wrap.append(svg, tip);
      if (refocus) svg.focus({ preventScroll: true });
      refocus = false;
    }

    draw();
    if (window.ResizeObserver) new ResizeObserver(draw).observe(wrap);

    // The same numbers as a table, built only when asked for.
    const details = el("details", { class: "chart-table" }, el("summary", { text: App.t("trend.table") }));
    details.addEventListener("toggle", () => {
      if (!details.open || details.querySelector("table")) return;
      const table = el("table", { class: "data" },
        el("caption", { class: "sr-only", text: App.t("trend.h2") }),
        el("thead", {}, el("tr", {},
          el("th", { scope: "col", text: App.t("version.label") }),
          el("th", { scope: "col", text: App.t("col.released") }),
          ...["col.rate", "col.passed", "col.failed", "col.skipped"].map((k) =>
            el("th", { scope: "col", class: "num", text: App.t(k) })))));
      const body = el("tbody");
      for (let i = n - 1; i >= Math.max(0, n - 300); i--) {
        const pt = points[i];
        body.append(el("tr", {},
          el("th", { scope: "row", text: pt.tag }),
          el("td", { class: "nowrap", text: App.date(pt.at) }),
          ...[App.pctShort(pt.rate), App.num(pt.p), App.num(pt.f), App.num(pt.s)].map((text) =>
            el("td", { class: "num", text: text }))));
      }
      table.append(body);
      details.append(App.scrollable(table, App.t("trend.h2")));
    });
    container.append(details);
  };

  // ---------------------------------------------------------------- prefetch

  // Resting on a link for this long is taken as an intention to follow it.
  const PREFETCH_DELAY_MS = 150;
  // At most this many service files are fetched ahead per page view, so that
  // sweeping the pointer over a long table cannot use up bandwidth.
  const PREFETCH_MAX_SERVICES = 8;

  function initPrefetch() {
    const connection = navigator.connection;
    if (connection && (connection.saveData || /2g/.test(connection.effectiveType || ""))) return;

    const done = new Set([location.href]);
    let timer = null;
    let services = 0;

    function linkOf(event) {
      const link = event.target instanceof Element ? event.target.closest("a[href]") : null;
      return link && link.origin === location.origin ? link : null;
    }

    function prefetch(link) {
      const page = link.pathname.split("/").pop();
      if (!["", "index.html", "service.html", "diff.html"].includes(page)) return;
      if (page === "service.html") {
        const slug = new URLSearchParams(link.search).get("s");
        if (!slug || !App.services.some((svc) => svc.slug === slug)) return;
        if (!done.has("service:" + slug)) {
          if (services >= PREFETCH_MAX_SERVICES) return;
          done.add("service:" + slug);
          services++;
          // Stored in Cache Storage under its content hash: free if it is already
          // there, and the service page then opens without waiting for it.
          App.loadService(slug).catch(() => {});
        }
      }
      // The page itself is a few kilobytes; fetching it puts it in the HTTP cache.
      if (!done.has(link.href)) {
        done.add(link.href);
        fetch(link.href).catch(() => {});
      }
    }

    function schedule(event, delay) {
      const link = linkOf(event);
      clearTimeout(timer);
      if (link) timer = setTimeout(() => prefetch(link), delay);
    }
    const cancel = () => clearTimeout(timer);

    document.addEventListener("pointerover", (event) => {
      if (event.pointerType === "mouse") schedule(event, PREFETCH_DELAY_MS);
    });
    document.addEventListener("pointerout", cancel);
    document.addEventListener("focusin", (event) => schedule(event, PREFETCH_DELAY_MS));
    document.addEventListener("focusout", cancel);
    // A touch on a link is almost always followed by the navigation itself.
    document.addEventListener("touchstart", (event) => schedule(event, 0), { passive: true });
  }

  // ---------------------------------------------------------------- start-up

  // Share links are plain links to each service's share page, built from the
  // address of the page as it is at that moment. No script of theirs is
  // loaded, so nothing is sent to them unless a link is followed.
  // Brand marks from Simple Icons (CC0), drawn in the text colour.
  const SHARE = [
    ["X", (url, title) => "https://x.com/intent/post?url=" + url + "&text=" + title,
      "M18.901 1.153h3.68l-8.04 9.19L24 22.846h-7.406l-5.8-7.584-6.638 7.584H.474l8.6-9.83L0 1.154h7.594l5.243 6.932ZM17.61 20.644h2.039L6.486 3.24H4.298Z"],
    ["Bluesky", (url, title) => "https://bsky.app/intent/compose?text=" + title + "%20" + url,
      "M12 10.8c-1.087-2.114-4.046-6.053-6.798-7.995C2.566.944 1.561 1.266.902 1.565.139 1.908 0 3.08 0 3.768c0 .69.378 5.65.624 6.479.815 2.736 3.713 3.66 6.383 3.364.136-.02.275-.039.415-.056-.138.022-.276.04-.415.056-3.912.58-7.387 2.005-2.83 7.078 5.013 5.19 6.87-1.113 7.823-4.308.953 3.195 2.05 9.271 7.733 4.308 4.267-4.308 1.172-6.498-2.74-7.078a8.741 8.741 0 0 1-.415-.056c.14.017.279.036.415.056 2.67.297 5.568-.628 6.383-3.364.246-.828.624-5.79.624-6.478 0-.69-.139-1.861-.902-2.206-.659-.298-1.664-.62-4.3 1.24C16.046 4.748 13.087 8.687 12 10.8Z"],
    ["Reddit", (url, title) => "https://www.reddit.com/submit?url=" + url + "&title=" + title,
      "M12 0C5.373 0 0 5.373 0 12c0 3.314 1.343 6.314 3.515 8.485l-2.286 2.286C.775 23.225 1.097 24 1.738 24H12c6.627 0 12-5.373 12-12S18.627 0 12 0Zm4.388 3.199c1.104 0 1.999.895 1.999 1.999 0 1.105-.895 2-1.999 2-.946 0-1.739-.657-1.947-1.539v.002c-1.147.162-2.032 1.15-2.032 2.341v.007c1.776.067 3.4.567 4.686 1.363.473-.363 1.064-.58 1.707-.58 1.547 0 2.802 1.254 2.802 2.802 0 1.117-.655 2.081-1.601 2.531-.088 3.256-3.637 5.876-7.997 5.876-4.361 0-7.905-2.617-7.998-5.87-.954-.447-1.614-1.415-1.614-2.538 0-1.548 1.255-2.802 2.803-2.802.645 0 1.239.218 1.712.585 1.275-.79 2.881-1.291 4.64-1.365v-.01c0-1.663 1.263-3.034 2.88-3.207.188-.911.993-1.595 1.959-1.595Zm-8.085 8.376c-.784 0-1.459.78-1.506 1.797-.047 1.016.64 1.429 1.426 1.429.786 0 1.371-.369 1.418-1.385.047-1.017-.553-1.841-1.338-1.841Zm7.406 0c-.786 0-1.385.824-1.338 1.841.047 1.017.634 1.385 1.418 1.385.785 0 1.473-.413 1.426-1.429-.046-1.017-.721-1.797-1.506-1.797Zm-3.703 4.013c-.974 0-1.907.048-2.77.135-.147.015-.241.168-.183.305.483 1.154 1.622 1.964 2.953 1.964 1.33 0 2.47-.81 2.953-1.964.057-.137-.037-.29-.184-.305-.863-.087-1.795-.135-2.769-.135Z"],
    ["Hacker News", (url, title) => "https://news.ycombinator.com/submitlink?u=" + url + "&t=" + title,
      "M0 24V0h24v24H0zM6.951 5.896l4.112 7.708v5.064h1.583v-4.972l4.148-7.799h-1.749l-2.457 4.875c-.372.745-.688 1.434-.688 1.434s-.297-.708-.651-1.434L8.831 5.896h-1.88z"],
    ["Hatena Bookmark", (url, title) => "https://b.hatena.ne.jp/entry/panel/?url=" + url + "&btitle=" + title,
      "M20.47 0C22.42 0 24 1.58 24 3.53v16.94c0 1.95-1.58 3.53-3.53 3.53H3.53C1.58 24 0 22.42 0 20.47V3.53C0 1.58 1.58 0 3.53 0h16.94zm-3.705 14.47c-.78 0-1.41.63-1.41 1.41s.63 1.414 1.41 1.414 1.41-.634 1.41-1.414-.63-1.41-1.41-1.41zM8.61 17.247c1.2 0 2.056-.042 2.58-.12.526-.084.976-.222 1.32-.412.45-.232.78-.564 1.02-.99s.36-.915.36-1.48c0-.78-.21-1.403-.63-1.87-.42-.48-.99-.734-1.74-.794.66-.18 1.156-.45 1.456-.81.315-.344.465-.824.465-1.424 0-.48-.103-.885-.3-1.26-.21-.36-.493-.645-.883-.87-.345-.195-.735-.315-1.215-.405-.464-.074-1.29-.12-2.474-.12H5.654v10.486H8.61zm.736-4.185c.705 0 1.185.088 1.44.262.27.18.39.495.39.93 0 .405-.135.69-.42.855-.27.18-.765.254-1.44.254H8.31v-2.297h1.05zm8.656.706v-7.06h-2.46v7.06H18zM8.925 9.08c.71 0 1.185.08 1.432.24.245.16.367.435.367.83 0 .38-.13.646-.39.804-.265.154-.747.232-1.452.232h-.57V9.08h.615z"],
  ];
  const ICON_LINK = "M10 13a5 5 0 0 0 7.07 0l3-3a5 5 0 0 0-7.07-7.07l-1.5 1.5M14 11a5 5 0 0 0-7.07 0l-3 3a5 5 0 0 0 7.07 7.07l1.5-1.5";
  const ICON_CHECK = "M5 12.5l4.5 4.5L19 7.5";

  function icon(path, stroked) {
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    const attrs = { viewBox: "0 0 24 24", width: "18", height: "18", "aria-hidden": "true", focusable: "false" };
    if (stroked) {
      Object.assign(attrs, { fill: "none", stroke: "currentColor", "stroke-width": "2",
        "stroke-linecap": "round", "stroke-linejoin": "round" });
    } else {
      attrs.fill = "currentColor";
    }
    for (const [name, value] of Object.entries(attrs)) svg.setAttribute(name, value);
    const shape = document.createElementNS(ns, "path");
    shape.setAttribute("d", path);
    svg.append(shape);
    return svg;
  }

  function initShare() {
    const host = document.getElementById("share");
    if (!host) return;
    // The language is the reader's own setting, not part of what is shared.
    const pageUrl = () => {
      const url = new URL(location.href);
      url.searchParams.delete("lang");
      url.hash = "";
      // The overview of one version is shared as that version's own page,
      // v/<tag>/, which gives sites showing links its picture and figures
      // (see cmd/ingest/share.go) and leads on to this one.
      const tag = url.searchParams.get("v");
      const page = url.pathname.slice(url.pathname.lastIndexOf("/") + 1);
      if (tag && (page === "" || page === "index.html") && [...url.searchParams.keys()].length === 1 &&
          App.tagIndex && App.tagIndex.has(tag)) {
        return new URL("v/" + encodeURIComponent(tag) + "/", url).toString();
      }
      return url.toString();
    };
    const shareLink = ([name, build, path]) => {
      const link = el("a", { class: "share-button", target: "_blank", rel: "noopener noreferrer" }, icon(path));
      const refresh = () => {
        link.href = build(encodeURIComponent(pageUrl()), encodeURIComponent(document.title));
      };
      // The address changes as filters and versions are chosen; follow it.
      for (const type of ["pointerdown", "focus", "mouseenter"]) link.addEventListener(type, refresh);
      refresh();
      return { link, name };
    };
    const label = el("span", { class: "share-label" });
    const links = SHARE.map(shareLink);
    const copy = el("button", { type: "button", class: "share-button" }, icon(ICON_LINK, true));
    copy.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(pageUrl());
        App.announce(App.t("share.copied"));
        copy.replaceChildren(icon(ICON_CHECK, true));
        copy.title = App.t("share.copied");
        setTimeout(() => {
          copy.replaceChildren(icon(ICON_LINK, true));
          copy.title = App.t("share.copy");
        }, 2000);
      } catch (error) {
        App.announce(App.t("share.copyFailed"));
      }
    });
    host.append(label, el("ul", {}, links.map(({ link }) => el("li", {}, link)), el("li", {}, copy)));

    // X also sits at the top of the page, next to the settings.
    const prefs = document.querySelector(".prefs");
    if (prefs) {
      const top = shareLink(SHARE[0]);
      links.push(top);
      prefs.append(top.link);
    }

    App.onRender(() => {
      label.textContent = App.t("share.label");
      copy.title = App.t("share.copy");
      copy.setAttribute("aria-label", App.t("share.copy"));
      for (const { link, name } of links) {
        link.setAttribute("aria-label", App.t("share.on", { name }));
        link.title = App.t("share.on", { name });
      }
    });
  }

  // Visits are counted with GoatCounter: one image request per page view,
  // carrying the page, its title, the referring site and the screen size.
  // No cookie is set and no script of theirs is loaded. What a reader typed
  // (search words, filters) is never sent, and a reader who asks not to be
  // tracked is not counted.
  const COUNTER = "https://ciarana.goatcounter.com/count";

  function countVisit() {
    const local = /^(localhost|127\.|\[::1\])|\.(localhost|test)$/.test(location.hostname);
    if (local || navigator.webdriver || navigator.globalPrivacyControl || navigator.doNotTrack === "1" ||
        document.visibilityState === "prerender") return;
    // A service page is identified by its service; other settings are left out.
    const service = /\/service\.html$/.test(location.pathname) ? App.params.get("s") : null;
    const query = new URLSearchParams({
      p: location.pathname + (service ? "?s=" + service : ""),
      t: document.title,
      r: document.referrer,
      s: [screen.width, screen.height, window.devicePixelRatio || 1].join(","),
      rnd: Math.random().toString(36).slice(2, 8),
    });
    new Image().src = COUNTER + "?" + query.toString();
  }

  App.start = async function (init) {
    initPreferences();
    initMenu();
    trackHeader();
    App.onRender(() => {
      const footer = document.getElementById("generated");
      if (footer && footer.dataset.date) {
        footer.textContent = App.t("footer.generated", { date: App.date(footer.dataset.date) });
      }
    });
    applyStaticText();
    try {
      await App.loadCore();
      if (App.versions.length === 0) throw new Error("no versions");
      await init();
      initShare();
      App.render();
      initPrefetch();
      if (App.initSearchBox) App.initSearchBox();
      countVisit();
      registerWorker();
      try {
        dropOldCopies();
        // Later, so that it does not compete with showing the page.
        setTimeout(dropStaleCopies, 4000);
      } catch (e) {
        /* storage unavailable: nothing to clean */
      }
    } catch (error) {
      console.error(error);
      App.showError(error.userKey || "error.load");
    } finally {
      const loading = document.getElementById("loading");
      if (loading) loading.remove();
      document.documentElement.classList.remove("booting");
    }
  };
})();

// Comparison page: what changed between two versions, overall and per service.
(function () {
  "use strict";
  const { el } = App;
  const $ = (id) => document.getElementById(id);
  const AUTO_LOAD_MAX = 40; // more changed services than this are fetched on request only
  const CONCURRENCY = 6;
  const LIST_PAGE = 100;

  let from = 0;
  let to = 0;
  const sort = { key: "rate", dir: "desc" }; // the largest rise first
  let counts = null; // checks changed, per kind, when counted in advance (App.loadPair)
  let svcCounts = null; // per service, fixed and regressed (App.loadServicePairs)
  // Check-level results per "from:to" pair: {status: "loading"|"done"|"error", changes: Map}
  const loaded = new Map();

  const key = () => from + ":" + to;

  function changedServices() {
    const lo = Math.min(from, to);
    const hi = Math.max(from, to);
    return App.services.filter((svc) => App.changedBetween(svc.t || [], lo, hi));
  }

  function renderTiles() {
    const a = App.versions[from];
    const b = App.versions[to];
    $("tiles").replaceChildren(...App.summaryTiles([b.p, b.f, b.s], [a.p, a.f, a.s]));
  }

  /** Per service, fixed and regressed: counted in advance, or from the
      checks once they are loaded; null until then. */
  function serviceChanges() {
    if (svcCounts) return svcCounts;
    const entry = loaded.get(key());
    if (!entry || entry.status !== "done") return null;
    const result = new Map();
    for (const item of entry.changes.values()) {
      if (item.change !== "fixed" && item.change !== "regressed") continue;
      for (const slug of item.services) {
        if (!result.has(slug)) result.set(slug, { fixed: 0, regressed: 0 });
        result.get(slug)[item.change]++;
      }
    }
    return result;
  }

  function renderServices(services) {
    const target = $("services");
    target.textContent = "";
    if (services.length === 0) {
      target.append(el("p", { class: "muted", text: App.t("diff.services.none") }));
      return;
    }
    const fromTag = App.versions[from].tag;
    const toTag = App.versions[to].tag;
    const changes = serviceChanges();
    const rows = services.map((svc) => {
      const a = App.countsAt(svc.t || [], from);
      const b = App.countsAt(svc.t || [], to);
      const rateA = App.rate(...a);
      const rateB = App.rate(...b);
      return {
        slug: svc.slug, name: svc.name, rateA, rateB,
        rate: rateA === null || rateB === null ? null : rateB - rateA,
        p: b[0] - a[0], f: b[1] - a[1],
        fixed: changes ? (changes.get(svc.slug) || { fixed: 0 }).fixed : null,
        regressed: changes ? (changes.get(svc.slug) || { regressed: 0 }).regressed : null,
      };
    });
    const caption = App.t("diff.services.caption", { from: fromTag, to: toTag });
    target.append(App.table({
      caption, rowHeader: "slug", state: sort, rows,
      columns: [
        { key: "slug", label: App.t("col.service"), value: (r) => r.slug,
          cell: (r) => el("span", { class: "svc" }, App.serviceIcon(r.slug),
            el("span", {}, r.slug, el("span", { class: "svc-name", text: r.name }))) },
        { key: "rate", label: App.t("col.delta.rate"), num: true, value: (r) => r.rate,
          cell: (r) => el("span", {}, App.pctShort(r.rateA) + " → " + App.pctShort(r.rateB), el("br"),
            el("span", { class: "muted", text: App.pointsDelta(r.rateA, r.rateB, 1) })) },
        ...["fixed", "regressed"].map((name) => ({
          key: name, label: App.t("change." + name), num: true, value: (r) => r[name],
          // Not counted yet: the checks of the services are loaded on request.
          cell: (r) => (r[name] === null
            ? el("span", { class: "muted", title: App.t("diff.notCounted"), text: "–" })
            : App.num(r[name])),
        })),
        { key: "p", label: App.t("col.delta.passed"), num: true, value: (r) => r.p,
          cell: (r) => App.signed(r.p) },
        { key: "f", label: App.t("col.delta.failed"), num: true, value: (r) => r.f,
          cell: (r) => App.signed(r.f) },
        { key: "link", label: App.t("col.details"), sortable: false, value: () => 0,
          cell: (r) => el("a", {
            href: serviceHref(r.slug, toTag, fromTag),
            "aria-label": App.t("diff.viewFor", { service: r.slug }),
            text: App.t("diff.view"),
          }) },
      ],
    }));
  }

  async function loadChanges(services) {
    const id = key();
    const entry = { status: "loading", done: 0, changes: new Map() };
    loaded.set(id, entry);
    const [a, b] = [from, to];
    const queue = services.slice();
    async function worker() {
      while (queue.length) {
        const svc = queue.shift();
        const doc = await App.loadService(svc.slug);
        for (const unit of doc.units) {
          if (entry.changes.has(unit.id)) continue;
          const before = App.stateAt(unit.t, a);
          const after = App.stateAt(unit.t, b);
          const change = App.classify(before, after);
          if (change !== "unchanged") {
            entry.changes.set(unit.id, { id: unit.id, services: unit.s, before, after, change });
          }
        }
        entry.done++;
        if (key() === id) updateChanges(services);
      }
    }
    try {
      await Promise.all(Array.from({ length: CONCURRENCY }, worker));
      entry.status = "done";
    } catch (error) {
      console.error(error);
      entry.status = "error";
    }
    if (key() === id) {
      updateChanges(services);
      if (!svcCounts && entry.status === "done") renderServices(services);
      if (entry.status === "done") {
        App.announce(App.t("diff.changes") + ": " +
          App.t("diff.listCount", { n: App.num(entry.changes.size) }));
      }
    }
  }

  // A service page comparing the two versions. A service that has no checks
  // in one of them (added or removed in between) is shown, without a
  // comparison, at the version that has them.
  function serviceHref(slug, toTag, fromTag, q) {
    const svc = App.services.find((s) => s.slug === slug);
    const total = (tag) => {
      if (!svc || !svc.t) return 1;
      const [p, f, s] = App.countsAt(svc.t, App.tagIndex.get(tag));
      return p + f + s;
    };
    if (total(fromTag) === 0) return App.href("service.html", { s: slug, v: toTag, base: "none", q });
    if (total(toTag) === 0) return App.href("service.html", { s: slug, v: fromTag, base: "none", q });
    return App.href("service.html", { s: slug, v: toTag, base: fromTag, q });
  }

  function changeList(items, toTag, fromTag) {
    const list = el("ul", { class: "change-list" });
    let shown = 0;
    const more = el("button", { type: "button", class: "more", onclick: () => append() });
    function append() {
      const end = Math.min(items.length, shown + LIST_PAGE);
      for (; shown < end; shown++) {
        const item = items[shown];
        // The check's own row on a service page links to what it is about.
        list.append(el("li", {},
          el("a", { href: serviceHref(item.services[0], toTag, fromTag, item.id) },
            el("code", { class: "check-id", text: item.id })), " ",
          el("span", { class: "muted" }, "(",
            item.services.map((s, i) => [i ? ", " : "",
              el("a", { href: serviceHref(s, toTag, fromTag), text: s })]),
            ")")));
      }
      const left = items.length - shown;
      more.hidden = left === 0;
      more.textContent = App.t("units.more", { n: App.num(Math.min(left, LIST_PAGE)) });
    }
    append();
    return [list, more];
  }

  const openGroups = new Set(); // names of the lists of changes that are open

  let drawn = null; // the lists on the page: kind -> {details, body}

  /** What stands in for the check-level list until it is there. */
  function pendingChanges(services) {
    const entry = loaded.get(key());
    const button = () => el("button", { type: "button", onclick: () => loadChanges(services),
      text: App.t("diff.load", { n: App.num(services.length) }) });
    if (!entry) return [el("p", { class: "muted", text: App.t("diff.loadNote") }), button()];
    if (entry.status === "error") {
      return [el("p", { class: "notice", role: "alert", text: App.t("error.load") }), button()];
    }
    return [el("p", { class: "muted",
      text: App.t("diff.loading", { done: App.num(entry.done), n: App.num(services.length) }) })];
  }

  function fillList(name, services) {
    const { details, body } = drawn.get(name);
    if (!details.open) return;
    if (!loaded.has(key()) && services.length <= AUTO_LOAD_MAX) loadChanges(services);
    const entry = loaded.get(key());
    if (!entry || entry.status !== "done") {
      body.replaceChildren(...pendingChanges(services));
      return;
    }
    if (body.dataset.filled) return;
    body.dataset.filled = "1";
    const items = [...entry.changes.values()].filter((item) => item.change === name);
    items.sort((x, y) => x.id.localeCompare(y.id));
    body.replaceChildren(...changeList(items, App.versions[to].tag, App.versions[from].tag));
  }

  /** Follows the loading of the checks. The lists stay in place, so that the
      keyboard focus on one of them is not lost. */
  function updateChanges(services) {
    if (!drawn) {
      renderChanges(services);
      return;
    }
    for (const name of drawn.keys()) fillList(name, services);
  }

  function renderChanges(services) {
    const target = $("changes");
    target.textContent = "";
    // The counts are shown with the other figures, under "Overall".
    const tiles = $("change-tiles");
    tiles.textContent = "";
    drawn = null;
    const entry = loaded.get(key());
    let totals = counts;
    if (!totals && entry && entry.status === "done") {
      totals = Object.fromEntries(App.CHANGE_ORDER.map((name) => [name, 0]));
      for (const item of entry.changes.values()) totals[item.change]++;
    }
    if (totals || services.length === 0) {
      tiles.append(...App.changeTiles(totals ||
        Object.fromEntries(App.CHANGE_ORDER.map((name) => [name, 0]))));
    }
    tiles.hidden = tiles.childElementCount === 0;
    if (services.length === 0 || (totals && App.CHANGE_ORDER.every((name) => totals[name] === 0))) {
      target.append(el("p", { class: "muted", text: App.t("diff.none") }));
      return;
    }
    if (!totals) {
      target.append(...pendingChanges(services));
      return;
    }
    drawn = new Map();
    for (const name of App.CHANGE_ORDER) {
      if (totals[name] === 0) continue;
      // Closed at first, and the checks are only loaded once a list is opened.
      // A list that the reader opened stays open when the page is redrawn.
      const body = el("div", {});
      const details = el("details", {},
        el("summary", {}, el("strong", { text: App.t("change." + name) }), " — ",
          App.t("diff.listCount", { n: App.num(totals[name]) })), body);
      details.open = openGroups.has(name);
      details.addEventListener("toggle", () => {
        if (details.open) openGroups.add(name);
        else openGroups.delete(name);
        if (drawn && drawn.get(name)?.details === details) fillList(name, services);
      });
      drawn.set(name, { details, body });
      target.append(details);
    }
    for (const name of [...drawn.keys()]) fillList(name, services);
  }

  function render() {
    document.title = App.t("diff.h1") + " · " + App.t("site.title");
    App.fillVersions($("from"), from);
    App.fillVersions($("to"), to);
    const same = from === to;
    $("same").hidden = !same;
    $("content").hidden = same;
    if (same) return;
    renderTiles();
    const services = changedServices();
    renderServices(services);
    // Without counts made in advance, the checks themselves give them.
    if (!counts && !loaded.has(key()) && services.length > 0 && services.length <= AUTO_LOAD_MAX) {
      loadChanges(services);
    }
    renderChanges(services);
  }

  async function setState(nextFrom, nextTo) {
    let nextCounts;
    let nextSvcCounts;
    try {
      [nextCounts, nextSvcCounts] = await Promise.all([App.loadPair(nextFrom, nextTo),
        App.loadServicePairs(nextFrom, nextTo), App.loadHistory(nextFrom, nextTo)]);
    } catch (error) {
      console.error(error);
      App.showError("error.load");
      return;
    }
    from = nextFrom;
    to = nextTo;
    counts = nextCounts;
    svcCounts = nextSvcCounts;
    App.setParams({ from: App.versions[from].tag, to: App.versions[to].tag });
    App.render();
  }

  App.start(async () => {
    to = App.versionParam("to", App.latest);
    from = App.versionParam("from", Math.max(0, to - 1));
    [counts, svcCounts] = await Promise.all([App.loadPair(from, to),
      App.loadServicePairs(from, to), App.loadHistory(from, to)]);
    $("from").addEventListener("change", (e) => setState(App.tagIndex.get(e.target.value), to));
    $("to").addEventListener("change", (e) => setState(from, App.tagIndex.get(e.target.value)));
    $("swap").addEventListener("click", () => setState(to, from));
    App.onRender(render);
    // The icons of the services that changed, so that they come with the list.
    if (from !== to) await App.preloadIcons(changedServices().map((svc) => svc.slug));
  });
})();

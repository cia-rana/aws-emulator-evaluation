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
  const sort = { key: "rate", dir: "asc" };
  // Check-level results per "from:to" pair: {status: "loading"|"done", changes: Map}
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
    const rateA = App.rate(a.p, a.f, a.s);
    const rateB = App.rate(b.p, b.f, b.s);
    const tiles = $("tiles");
    tiles.textContent = "";
    tiles.append(
      App.tile(App.t("stat.rate"), [...App.pctParts(rateA), " → ", ...App.pctParts(rateB)],
        App.pointsDelta(rateA, rateB), "tile-hero tile-wide"),
      App.tile(App.t("stat.passed"), App.num(b.p), App.signed(b.p - a.p)),
      App.tile(App.t("stat.failed"), App.num(b.f), App.signed(b.f - a.f)),
      App.tile(App.t("stat.skipped"), App.num(b.s), App.signed(b.s - a.s)),
      App.tile(App.t("stat.units"), App.num(b.p + b.f + b.s),
        App.signed(b.p + b.f + b.s - a.p - a.f - a.s))
    );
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
    const rows = services.map((svc) => {
      const a = App.countsAt(svc.t || [], from);
      const b = App.countsAt(svc.t || [], to);
      const rateA = App.rate(...a);
      const rateB = App.rate(...b);
      return {
        slug: svc.slug, name: svc.name, rateA, rateB,
        rate: rateA === null || rateB === null ? null : rateB - rateA,
        p: b[0] - a[0], f: b[1] - a[1],
        total: b[0] + b[1] + b[2] - a[0] - a[1] - a[2],
      };
    });
    const caption = App.t("diff.services.caption", { from: fromTag, to: toTag });
    target.append(App.table({
      caption, rowHeader: "slug", state: sort, rows,
      columns: [
        { key: "slug", label: App.t("col.service"), value: (r) => r.slug,
          cell: (r) => el("span", {}, r.slug, el("span", { class: "svc-name", text: r.name })) },
        { key: "rate", label: App.t("col.delta.rate"), num: true, value: (r) => r.rate,
          cell: (r) => el("span", {}, App.pctShort(r.rateA) + " → " + App.pctShort(r.rateB), el("br"),
            el("span", { class: "muted", text: App.pointsDelta(r.rateA, r.rateB, 1) })) },
        { key: "p", label: App.t("col.delta.passed"), num: true, value: (r) => r.p,
          cell: (r) => App.signed(r.p) },
        { key: "f", label: App.t("col.delta.failed"), num: true, value: (r) => r.f,
          cell: (r) => App.signed(r.f) },
        { key: "total", label: App.t("col.delta.total"), num: true, value: (r) => r.total,
          cell: (r) => App.signed(r.total) },
        { key: "link", label: App.t("col.details"), sortable: false, value: () => 0,
          cell: (r) => el("a", {
            href: App.href("service.html", { s: r.slug, v: toTag, base: fromTag }),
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
        if (key() === id) renderChanges(services);
      }
    }
    try {
      await Promise.all(Array.from({ length: CONCURRENCY }, worker));
      entry.status = "done";
    } catch (error) {
      console.error(error);
      loaded.delete(id);
      entry.status = "error";
    }
    if (key() === id) {
      renderChanges(services);
      if (entry.status === "done") {
        App.announce(App.t("diff.changes") + ": " +
          App.t("diff.listCount", { n: App.num(entry.changes.size) }));
      }
    }
  }

  function changeList(items, toTag, fromTag) {
    const list = el("ul", { class: "change-list" });
    let shown = 0;
    const more = el("button", { type: "button", class: "more", onclick: () => append() });
    function append() {
      const end = Math.min(items.length, shown + LIST_PAGE);
      for (; shown < end; shown++) {
        const item = items[shown];
        list.append(el("li", {},
          el("code", { class: "check-id", text: item.id }), " ",
          el("span", { class: "muted" }, "(",
            item.services.map((s, i) => [i ? ", " : "",
              el("a", { href: App.href("service.html", { s, v: toTag, base: fromTag }), text: s })]),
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

  function renderChanges(services) {
    const target = $("changes");
    target.textContent = "";
    if (services.length === 0) {
      target.append(el("p", { class: "muted", text: App.t("diff.none") }));
      return;
    }
    const entry = loaded.get(key());
    if (!entry) {
      target.append(
        el("p", { class: "muted", text: App.t("diff.loadNote") }),
        el("button", { type: "button", onclick: () => loadChanges(services),
          text: App.t("diff.load", { n: App.num(services.length) }) }));
      return;
    }
    if (entry.status === "error") {
      target.append(el("p", { class: "notice", role: "alert", text: App.t("error.load") }));
      return;
    }
    if (entry.status === "loading") {
      target.append(el("p", { class: "muted",
        text: App.t("diff.loading", { done: App.num(entry.done), n: App.num(services.length) }) }));
      return;
    }

    const groups = new Map(App.CHANGE_ORDER.map((name) => [name, []]));
    for (const item of entry.changes.values()) groups.get(item.change).push(item);
    if (entry.changes.size === 0) {
      target.append(el("p", { class: "muted", text: App.t("diff.none") }));
      return;
    }
    const fromTag = App.versions[from].tag;
    const toTag = App.versions[to].tag;
    target.append(el("dl", { class: "tiles tiles-top" }, App.CHANGE_ORDER.map((name) =>
      App.tile(App.t("change." + name), App.num(groups.get(name).length),
        ["fixed", "regressed", "other"].includes(name) ? App.t("change." + name + ".desc") : null))));
    for (const name of App.CHANGE_ORDER) {
      const items = groups.get(name);
      if (items.length === 0) continue;
      items.sort((x, y) => x.id.localeCompare(y.id));
      // Closed at first; a list that the reader opened stays open when the page is redrawn.
      const details = el("details", {},
        el("summary", {}, el("strong", { text: App.t("change." + name) }), " — ",
          App.t("diff.listCount", { n: App.num(items.length) })));
      details.open = openGroups.has(name);
      details.addEventListener("toggle", () => {
        if (details.open) openGroups.add(name);
        else openGroups.delete(name);
      });
      details.append(...changeList(items, toTag, fromTag));
      target.append(details);
    }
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
    if (!loaded.has(key()) && services.length > 0 && services.length <= AUTO_LOAD_MAX) {
      loadChanges(services);
    }
    renderChanges(services);
  }

  async function setState(nextFrom, nextTo) {
    try {
      await App.loadHistory(nextFrom, nextTo);
    } catch (error) {
      console.error(error);
      App.showError("error.load");
      return;
    }
    from = nextFrom;
    to = nextTo;
    App.setParams({ from: App.versions[from].tag, to: App.versions[to].tag });
    App.render();
  }

  App.start(async () => {
    to = App.versionParam("to", App.latest);
    from = App.versionParam("from", Math.max(0, to - 1));
    await App.loadHistory(from, to);
    $("from").addEventListener("change", (e) => setState(App.tagIndex.get(e.target.value), to));
    $("to").addEventListener("change", (e) => setState(from, App.tagIndex.get(e.target.value)));
    $("swap").addEventListener("click", () => setState(to, from));
    App.onRender(render);
  });
})();

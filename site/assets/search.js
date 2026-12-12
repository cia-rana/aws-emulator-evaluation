// Search page: finds checks by name across every service.
(function () {
  "use strict";
  const { el } = App;
  const $ = (id) => document.getElementById(id);
  const PAGE = 100;

  let query = "";
  let result = null; // last result of App.search, or {state: "error"}
  let busy = false;
  let run = 0;
  let timer = null;

  function renderServices() {
    const target = $("services");
    target.textContent = "";
    const hits = result && result.services ? result.services : [];
    if (hits.length === 0) {
      target.append(el("p", { class: "muted", text: App.t("search.none") }));
      return;
    }
    target.append(el("ul", { class: "related" }, hits.map((svc) =>
      el("li", {}, el("a", { href: App.href("service.html", { s: svc.slug }), text: svc.slug })))));
  }

  function renderChecks() {
    const target = $("checks");
    const status = $("status");
    target.textContent = "";
    if (busy) {
      status.textContent = App.t("search.loading");
      return;
    }
    if (!result || result.state === "short") {
      status.textContent = App.t("search.hint");
      return;
    }
    if (result.state === "error") {
      status.textContent = App.t("error.load");
      return;
    }
    if (result.state === "broad") {
      status.textContent = App.t("search.broad", { n: App.num(result.estimate) });
      target.append(el("button", { type: "button", onclick: () => search(false),
        text: App.t("search.showAll") }));
      return;
    }
    const hits = result.hits;
    status.textContent = App.t("search.count", { n: App.num(hits.length) });
    if (hits.length === 0) return;

    const list = el("ul", { class: "change-list" });
    let shown = 0;
    const more = el("button", { type: "button", class: "more", onclick: () => append() });
    function append() {
      const end = Math.min(hits.length, shown + PAGE);
      for (; shown < end; shown++) {
        const [name, ...slugs] = hits[shown];
        list.append(el("li", {},
          el("a", { href: App.href("service.html", { s: slugs[0], q: name }) },
            el("code", { class: "check-id", text: name })),
          " ",
          el("span", { class: "muted" }, "(", slugs.map((slug, i) => [i ? ", " : "",
            el("a", { href: App.href("service.html", { s: slug, q: name }), text: slug })]), ")")));
      }
      const left = hits.length - shown;
      more.hidden = left === 0;
      more.textContent = App.t("units.more", { n: App.num(Math.min(left, PAGE)) });
    }
    append();
    target.append(list, more);
  }

  function render() {
    document.title = (query ? query + " · " : "") + App.t("search.h1") + " · " + App.t("site.title");
    renderServices();
    renderChecks();
  }

  // Typing searches with a bounded cost per keystroke; submitting has no such bound.
  async function search(live) {
    const mine = ++run;
    busy = true;
    render();
    let next;
    try {
      next = await App.search(query, live);
    } catch (error) {
      console.error(error);
      next = { state: "error", services: [] };
    }
    if (mine !== run) return;
    busy = false;
    result = next;
    render();
  }

  App.start(async () => {
    const input = $("site-search");
    query = App.params.get("q") || "";
    input.value = query;
    input.addEventListener("input", () => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        query = input.value;
        App.setParams({ q: query.trim() || null });
        search(true);
      }, App.searchDebounceMs);
    });
    input.form.addEventListener("submit", (event) => {
      event.preventDefault();
      clearTimeout(timer);
      query = input.value;
      App.setParams({ q: query.trim() || null });
      search(false);
    });
    App.onRender(render);
    // Arriving with a query means it was submitted.
    search(false);
  });
})();

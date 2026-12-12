// Search page: finds checks by name across every service.
(function () {
  "use strict";
  const { el } = App;
  const $ = (id) => document.getElementById(id);
  const PAGE = 100;

  let query = "";
  let units = null; // [[name, slug, ...]] once the index has been loaded
  let failed = false;
  let timer = null;

  const terms = () => query.toLowerCase().split(/\s+/).filter(Boolean);
  const longEnough = () => query.trim().length >= 2;

  function renderServices(words) {
    const target = $("services");
    target.textContent = "";
    const hits = longEnough()
      ? App.services.filter((svc) => {
          const text = (svc.slug + " " + svc.name).toLowerCase();
          return words.every((word) => text.includes(word));
        })
      : [];
    if (hits.length === 0) {
      target.append(el("p", { class: "muted", text: App.t("search.none") }));
      return;
    }
    target.append(el("ul", { class: "related" }, hits.map((svc) =>
      el("li", {}, el("a", { href: App.href("service.html", { s: svc.slug }), text: svc.slug })))));
  }

  function renderChecks(words) {
    const target = $("checks");
    const status = $("status");
    target.textContent = "";
    if (!longEnough()) {
      status.textContent = App.t("search.hint");
      return;
    }
    if (failed) {
      status.textContent = App.t("error.load");
      return;
    }
    if (!units) {
      status.textContent = App.t("search.loading");
      return;
    }
    const hits = units.filter((unit) => {
      const text = unit.join(" ").toLowerCase();
      return words.every((word) => text.includes(word));
    });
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
    const words = terms();
    renderServices(words);
    renderChecks(words);
  }

  // The index is only downloaded once somebody actually searches.
  async function ensureIndex() {
    if (units || !longEnough()) return;
    try {
      units = await App.loadSearch();
      failed = false;
    } catch (error) {
      console.error(error);
      failed = true;
    }
    render();
  }

  App.start(async () => {
    const input = $("site-search");
    query = App.params.get("q") || "";
    input.value = query;
    // Once the index is here, typing filters it without any further request.
    input.addEventListener("input", () => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        query = input.value;
        App.setParams({ q: query.trim() || null });
        render();
        ensureIndex();
      }, 250);
    });
    input.form.addEventListener("submit", (event) => {
      event.preventDefault();
      clearTimeout(timer);
      query = input.value;
      App.setParams({ q: query.trim() || null });
      render();
      ensureIndex();
    });
    App.onRender(render);
    ensureIndex();
  });
})();

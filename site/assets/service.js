// Service page: every check of one service, for one version or as a diff of two.
(function () {
  "use strict";
  const { el } = App;
  const $ = (id) => document.getElementById(id);
  const PAGE = 100;

  let slug = "";
  let summary = null; // the service's entry in index.json
  let data = null; // the checks of the service (App.loadService)
  let about = null; // what the suite says each check does (App.loadAbout), once loaded
  let idx = 0;
  // The version compared with: the one chosen, or else the one before idx.
  // chosenBase is undefined while nothing is chosen, and null for "none".
  let chosenBase;
  let base = null;
  let announceTimer = null;
  const opsSort = { key: "failed", dir: "desc" };
  let opsOpen = false; // opened by the reader, or by a link to an operation
  let op = ""; // operation whose steps are listed
  let opShow = "f"; // which of its steps: f(ailed), p(assed), a(ll)
  // Filter values are remembered separately for the plain and the comparison view.
  const modeValue = { plain: "all", diff: "all" };

  function resolveBase() {
    base = chosenBase !== undefined ? chosenBase : idx > 0 ? idx - 1 : null;
    if (base === idx) base = null;
  }

  function fillSelect(select, options, value) {
    select.textContent = "";
    for (const [optionValue, label] of options) {
      select.append(el("option", { value: optionValue, text: label }));
    }
    select.value = value;
  }

  function renderHead() {
    const tag = App.versions[idx].tag;

    $("title").textContent = slug;
    $("subtitle").textContent = "";
    $("subtitle").append(el("code", { text: summary.id }));
    $("crumb-current").textContent = slug;
    $("crumb-home").href = App.href("./", { v: idx === App.latest ? null : tag });

    App.fillVersions($("version"), idx);
    App.fillVersions($("base"), base, "service.compare.none");

    const [p, f, s] = App.countsAt(summary.t, idx);
    const before = base === null ? null : App.countsAt(summary.t, base);
    App.setMeta(
      App.t("service.metaTitle", { name: slug }) + " · " + App.t("site.title"),
      App.t("service.metaDescription", {
        name: slug, tag, pass: App.num(p), total: App.num(p + f + s), rate: App.pctShort(App.rate(p, f, s)),
      }),
      "?s=" + encodeURIComponent(slug));

    $("swap").disabled = base === null;

    // Compared with another version, the tiles are those of the comparison page.
    $("tiles").replaceChildren(...App.summaryTiles([p, f, s], before));

    renderChangeTiles();

    const overall = $("overall");
    overall.textContent = "";
    if (p + f + s === 0) {
      overall.append(el("p", { class: "muted", text: App.t("service.absent", { tag }) }));
    } else {
      const bar = App.bar(p, f, s);
      bar.classList.add("bar-large");
      overall.append(bar, el("ul", { class: "legend" },
        ...["p", "f", "s"].map((code) => el("li", {}, App.badge(code)))));
    }
  }

  // How the checks changed since the version compared with. The checks are
  // all loaded, so this costs nothing.
  function renderChangeTiles() {
    const from = base;
    const tiles = $("change-tiles");
    tiles.textContent = "";
    tiles.hidden = from === null;
    if (tiles.hidden) return;
    const counts = Object.fromEntries(App.CHANGE_ORDER.map((name) => [name, 0]));
    for (const unit of data.units) {
      const change = App.classify(App.stateAt(unit.t, from), App.stateAt(unit.t, idx));
      if (change !== "unchanged") counts[change]++;
    }
    tiles.append(...App.changeTiles(counts));
  }

  function renderTrend() {
    const points = App.versions.map((v, i) => {
      const [p, f, s] = App.countsAt(summary.t, i);
      return { tag: v.tag, at: v.publishedAt, rate: App.rate(p, f, s), p, f, s };
    });
    App.trend($("trend"), points, {
      selected: idx,
      onScrub: scrub,
      onSelect: (i) => {
        scrubTo = null;
        setState({ idx: i });
      },
    });
  }

  // While the pointer is dragged along the chart, or the arrow keys are
  // pressed on it, the figures and the list follow at once. Everything
  // needed is already loaded with the service, so this fetches nothing.
  let scrubTo = null;
  function scrub(next) {
    scrubTo = next;
    requestAnimationFrame(() => {
      if (scrubTo === null || scrubTo === idx) return;
      idx = scrubTo;
      resolveBase();
      renderHead();
      renderFilters();
      renderUnits(false);
    });
  }

  // A step's phase (setup, task or teardown), in the page's language, with
  // what parts it from the text before it: a space, or Japanese brackets.
  // What did not match in a step (status, body, ...), in the page's language.
  function mismatchText(code) {
    const key = "mismatch." + code;
    return App.t(key) === key ? code : App.t(key);
  }

  function phaseText(phase) {
    const key = "phase." + phase;
    return App.t("step.phase", { phase: App.t(key) === key ? phase : App.t(key) });
  }

  // Operations and failure details live in a separate file that is fetched on first use.
  function renderOps() {
    const target = $("ops");
    target.textContent = "";
    const body = el("div", {});
    const details = el("details", {}, el("summary", { text: App.t("ops.show") }), body);
    const fill = async () => {
      if (!details.open || body.childNodes.length) return;
      body.append(el("p", { class: "muted", text: App.t("loading") }));
      try {
        const extra = await App.loadDetails(slug);
        body.textContent = "";
        const panel = el("div", { id: "op-steps" });
        const showOp = (name, show, move) => {
          op = name;
          opShow = show;
          App.setParams({ op: name || null, opshow: !name || show === "f" ? null : show });
          renderOpSteps(panel, extra, showOp);
          if (move && name) {
            const heading = panel.querySelector("h3");
            heading.scrollIntoView({ block: "start" });
            heading.focus({ preventScroll: true });
          }
        };
        body.append(opsTable(extra.ops, showOp), panel);
        renderOpSteps(panel, extra, showOp);
      } catch (error) {
        console.error(error);
        body.textContent = "";
        body.append(el("p", { class: "notice", role: "alert", text: App.t("error.load") }));
      }
    };
    details.addEventListener("toggle", fill);
    details.open = opsOpen;
    details.addEventListener("toggle", () => { opsOpen = details.open; });
    target.append(
      details);
    App.hint($("ops-hint"), App.t("ops.steps") + " " + App.t("ops.note", { tag: App.versions[App.latest].tag }),
      App.t("help.numbers"));
    fill();
  }

  // Where an operation is called: the checks whose steps call it, with the
  // numbers of the passing and failing steps. Only checks of this service
  // alone are listed, as in the table's counts.
  const OP_PAGE = 50;

  function renderOpSteps(panel, extra, showOp) {
    panel.textContent = "";
    if (!op) return;
    const mine = op;
    const status = el("p", { class: "muted", text: App.t("loading") });
    const list = el("ul", { class: "change-list" });
    const more = el("button", { type: "button", class: "more", hidden: true });
    const select = el("select", { id: "op-show" },
      ["f", "p", "a"].map((value) => el("option", { value, text: App.t("ops.steps.show." + value) })));
    select.value = opShow;
    select.addEventListener("change", () => {
      opShow = select.value;
      App.setParams({ opshow: opShow === "f" ? null : opShow });
      renderOpSteps(panel, extra, showOp);
      document.getElementById("op-show").focus();
    });
    panel.append(el("section", { class: "detail", "aria-labelledby": "h-op-steps" },
      el("h3", { id: "h-op-steps", tabindex: "-1" }, App.t("ops.steps.h") + " ", el("code", { text: op })),
      el("div", { class: "controls" },
        el("label", { class: "field" }, el("span", { text: App.t("ops.steps.show") }), select),
        el("button", { type: "button", text: App.t("ops.steps.close"), onclick: () => showOp("", "f", false) })),
      status, list, more));

    App.loadSteps(slug).then((doc) => {
      if (op !== mine || !panel.contains(list)) return;
      const rows = ((doc.ops && doc.ops[op]) || []).filter(([, , pass, fail]) =>
        opShow === "a" || (opShow === "p" ? pass.length > 0 : fail.length > 0));
      const count = (i) => rows.reduce((sum, row) => sum + row[i].length, 0);
      status.textContent = rows.length === 0 ? App.t("ops.steps.none")
        : App.t("ops.steps.count." + opShow, {
          checks: App.num(rows.length), pass: App.num(count(2)), fail: App.num(count(3)),
        });
      let shown = 0;
      const append = () => {
        const end = Math.min(rows.length, shown + OP_PAGE);
        for (; shown < end; shown++) list.append(opStepItem(rows[shown], extra));
        const left = rows.length - shown;
        more.hidden = left === 0;
        more.textContent = App.t("units.more", { n: App.num(Math.min(left, OP_PAGE)) });
      };
      more.onclick = append;
      append();
    }).catch((error) => {
      console.error(error);
      status.textContent = App.t("error.load");
      status.setAttribute("role", "alert");
    });
  }

  function opStepItem([id, total, pass, fail], extra) {
    const d = extra.d[id];
    const unit = data.units.find((u) => u.id === id);
    const url = unit ? App.suiteUrl(unit) : null;
    const name = el("code", { class: "check-id", text: id });
    const item = el("li", {},
      url ? el("a", { href: url }, name) : name, " ",
      el("button", { type: "button", class: "link-button", text: App.t("ops.steps.inList"),
        onclick: () => {
          $("query").value = id;
          $("units-details").open = true;
          renderUnits(true);
          $("h-units").scrollIntoView({ block: "start" });
        } }));
    const lines = el("ul", { class: "steps" });
    if (opShow !== "f" && pass.length) {
      lines.append(el("li", { text: "✓ " + App.t("ops.steps.passed", { steps: pass.join(", "), total }) }));
    }
    if (opShow !== "p") {
      for (const n of fail) {
        // Details keep the first steps of a check only; later ones lack the reason.
        const step = d && d.steps ? d.steps[n - 1] : null;
        lines.append(el("li", { class: "step-bad", text: "✕ " + App.t("ops.steps.failed", { i: n, total }) +
          (step ? phaseText(step[0]) + " — " + App.t("step." + step[2]) + (step[3] ? ": " + mismatchText(step[3]) : "") : "") }));
      }
    }
    item.append(lines);
    if (d && opShow !== "p" && fail.length) {
      item.append(el("details", {}, el("summary", { text: App.t("detail.summary") }), failureDetail(d)));
    }
    return item;
  }

  function opsTable(ops, showOp) {
    if (!ops || ops.length === 0) return el("p", { class: "muted", text: App.t("ops.none") });
    const rows = ops.map(([name, passed, failed]) => ({ name, passed, failed }));
    const stepsLink = (name, show, content, label) => el("a", {
      href: App.href("service.html", { s: slug, op: name, opshow: show === "f" ? null : show }),
      "aria-label": label,
      onclick: (event) => {
        event.preventDefault();
        showOp(name, show, true);
      },
    }, content);
    const failing = rows.filter((r) => r.failed > 0).length;
    const table = App.table({
      caption: App.t("ops.caption"),
      rowHeader: "name",
      state: opsSort,
      rows,
      columns: [
        { key: "name", label: App.t("col.operation"), value: (r) => r.name,
          cell: (r) => stepsLink(r.name, "a", el("code", { class: "check-id", text: r.name }),
            App.t("ops.steps.link.a", { op: r.name })) },
        { key: "passed", label: App.t("col.stepsPassed"), num: true, value: (r) => r.passed,
          cell: (r) => (r.passed === 0 ? App.num(r.passed) : stepsLink(r.name, "p", App.num(r.passed),
            App.t("ops.steps.link.p", { n: App.num(r.passed), op: r.name }))) },
        { key: "failed", label: App.t("col.stepsFailed"), num: true, value: (r) => r.failed,
          cell: (r) => (r.failed === 0 ? App.num(r.failed) : stepsLink(r.name, "f", App.num(r.failed),
            App.t("ops.steps.link.f", { n: App.num(r.failed), op: r.name }))) },
      ],
    });
    return el("div", {},
      el("p", { text: App.t("ops.summary", { n: App.num(rows.length), failing: App.num(failing) }) }),
      table);
  }

  function failureDetail(d) {
    const rows = [];
    const add = (key, node) => rows.push(el("dt", { text: App.t(key) }), el("dd", {}, node));
    const json = (value) => el("pre", { text: JSON.stringify(value, null, 1) });
    if (d.cause) add("detail.cause", el("code", { text: d.cause }));
    if (d.op) add("detail.operation", el("code", { text: d.op }));
    if (d.mm) add("detail.mismatch", mismatchText(d.mm));
    // The operation, mismatch and values above describe the first step that failed.
    if (d.fs) add("detail.failedStep", App.t("detail.stepOf", { i: d.fs, total: d.ts || "?" }));
    // Long checks keep only their first steps, so the tally is shown when complete.
    if (d.steps && d.steps.length && (!d.ts || d.steps.length === d.ts)) {
      const passed = d.steps.filter((step) => step[2] === "p").length;
      add("detail.stepResults", App.t("detail.stepTally", {
        pass: passed, fail: d.steps.length - passed, total: d.steps.length }));
    }
    if (d.exp !== undefined) add("detail.expected", json(d.exp));
    if (d.act !== undefined) add("detail.actual", json(d.act));
    const box = el("div", { class: "detail" }, el("dl", {}, rows));
    if (d.steps && d.steps.length) {
      box.append(
        el("h4", { class: "muted", style: "margin:.6rem 0 0;font-size:inherit", text: App.t("detail.steps") }),
        el("ol", { class: "steps" }, d.steps.map(([phase, op, outcome, mismatch]) =>
          el("li", { class: outcome === "p" ? null : "step-bad" },
            el("code", { text: op }),
            el("span", { class: "muted", text: phaseText(phase) }), " — ",
            (outcome === "p" ? "✓ " : "✕ ") + App.t("step." + outcome) + (mismatch ? ": " + mismatchText(mismatch) : ""))))
      );
    }
    return box;
  }

  function relatedLinks(unit, tag) {
    const others = unit.s.filter((other) => other !== slug);
    if (others.length === 0) return null;
    return el("ul", { class: "related" }, others.map((other) =>
      el("li", {}, el("a", { href: App.href("service.html",
        { s: other, v: idx === App.latest ? null : tag }), text: other }))));
  }

  // A scenario as the suite words it, in English, with its references as links.
  function scenario(text) {
    const node = el("p", { class: "about", lang: "en" });
    for (const part of text.split(/(https:\/\/[^\s"'<>]+)/)) {
      const match = /^(https:\/\/[^\s"'<>]+?)([.,;:)]*)$/.exec(part);
      if (!match) {
        node.append(part);
        continue;
      }
      node.append(el("a", { href: match[1] }, match[1]), match[2]);
    }
    return node;
  }

  // A wire check's steps in order: the phase and the operation of each.
  function stepOutline(steps) {
    const PHASES = { s: "phase.setup", t: "phase.task", d: "phase.teardown", o: "phase.other" };
    return el("details", { class: "about-steps" },
      el("summary", { text: App.t("about.steps", { n: App.num(steps.length) }) }),
      el("ol", { class: "steps" }, steps.map((step) => el("li", {},
        el("span", { class: "muted", text: App.t(PHASES[step[0]] || "phase.other") }), " ",
        el("code", { text: step.slice(1) })))));
  }

  // The scenario goes into the check's cell once the file is in.
  function fillAbout(holder) {
    const entry = about && about[holder.dataset.id];
    if (!entry || holder.childNodes.length) return;
    if (entry.x) holder.append(scenario(entry.x));
    if (entry.s && entry.s.length) holder.append(stepOutline(entry.s));
  }

  function checkCell(unit, state) {
    // The name leads to the check's test in the evaluation suite.
    const name = el("code", { class: "check-id", text: unit.id });
    const url = App.suiteUrl(unit);
    const holder = el("div", { class: "about-holder", "data-id": unit.id });
    fillAbout(holder);
    const cell = [url ? el("a", { href: url }, name) : name, holder];
    // Details exist for the latest version only, and only for checks that did not pass.
    // Behavioral failures carry nothing beyond their name, so they get no expander.
    const hasDetail = (state === "f" && unit.k === "w") || state === "s";
    if (hasDetail && idx === App.latest) {
      const details = el("details", {}, el("summary", { text: App.t("detail.summary") }));
      details.addEventListener("toggle", async () => {
        if (!details.open || details.querySelector(".detail, .muted, .notice")) return;
        const wait = el("p", { class: "muted", text: App.t("loading") });
        details.append(wait);
        try {
          const extra = await App.loadDetails(slug);
          const d = extra.d[unit.id];
          wait.replaceWith(d ? failureDetail(d) : el("p", { class: "muted", text: App.t("detail.none") }));
        } catch (error) {
          console.error(error);
          wait.replaceWith(el("p", { class: "notice", role: "alert", text: App.t("error.load") }));
        }
      });
      cell.push(details);
    }
    return cell;
  }

  function renderUnits(announce) {
    const diff = base !== null;
    const tag = App.versions[idx].tag;
    const mode = $("mode").value;
    const kind = $("kind").value;
    const query = $("query").value.trim().toLowerCase();

    const all = [];
    for (const unit of data.units) {
      const point = App.pointAt(unit.t, idx);
      const after = point ? point[1] : "-";
      const before = diff ? App.stateAt(unit.t, base) : null;
      if (after === "-" && (!diff || before === "-")) continue;
      all.push({ unit, after, before, since: point ? point[0] : null,
        change: diff ? App.classify(before, after) : null });
    }
    const rows = all.filter((row) => {
      if (kind !== "all" && row.unit.k !== kind) return false;
      if (query && !row.unit.id.toLowerCase().includes(query)) return false;
      if (diff) {
        if (mode === "all") return true;
        if (mode === "changed") return row.change !== "unchanged";
        if (["p", "f", "s"].includes(mode)) return row.after === mode;
        return row.change === mode;
      }
      return mode === "all" || row.after === mode;
    });
    // By name; when comparing two versions, grouped by kind of change first.
    const changeOrder = App.CHANGE_ORDER.concat("unchanged");
    rows.sort((a, b) =>
      (diff ? changeOrder.indexOf(a.change) - changeOrder.indexOf(b.change) : 0) ||
      a.unit.id.localeCompare(b.unit.id));

    const countText = App.t("units.count", { n: App.num(rows.length), total: App.num(all.length) });
    $("units-count").textContent = countText;
    if (announce) {
      clearTimeout(announceTimer);
      announceTimer = setTimeout(() => App.announce(countText), 400);
    }

    const target = $("units");
    target.textContent = "";
    if (rows.length === 0) {
      target.append(el("p", { class: "muted", text: App.t("units.empty") }));
      return;
    }

    const caption = App.t("units.caption", { service: slug, tag });
    const headers = diff
      ? ["col.before", "col.after", "col.check", "col.kind", "col.related"]
      : ["col.status", "col.check", "col.kind", "col.since", "col.related"];
    const tbody = el("tbody");
    // The columns have set widths, so that opening a check's steps or details
    // does not move them.
    const COLS = { "col.before": "c-status", "col.after": "c-status", "col.status": "c-status",
      "col.check": "c-check", "col.kind": "c-kind", "col.since": "c-since", "col.related": "c-related" };
    const table = el("table", { class: "data units-table" },
      el("caption", { class: "sr-only", text: caption }),
      el("colgroup", {}, headers.map((key) => el("col", { class: COLS[key] }))),
      el("thead", {}, el("tr", {}, headers.map((key) => el("th", { scope: "col", text: App.t(key) })))),
      tbody);

    let shown = 0;
    const more = el("button", { type: "button", class: "more", onclick: () => append() });
    function append() {
      const end = Math.min(rows.length, shown + PAGE);
      for (; shown < end; shown++) {
        const row = rows[shown];
        const cells = diff
          ? [el("td", {}, App.badge(row.before)), el("td", {}, App.badge(row.after))]
          : [el("td", {}, App.badge(row.after))];
        cells.push(
          el("th", { scope: "row" }, checkCell(row.unit, row.after)),
          el("td", { class: "nowrap", text: App.t("kind." + row.unit.k) }));
        if (!diff) {
          cells.push(el("td", {}, row.since === null ? "" : el("span", { class: "nowrap",
            text: App.versions[row.since].tag })));
        }
        cells.push(el("td", {}, relatedLinks(row.unit, tag)));
        tbody.append(el("tr", {}, cells));
      }
      const left = rows.length - shown;
      more.hidden = left === 0;
      more.textContent = App.t("units.more", { n: App.num(Math.min(left, PAGE)) });
    }
    append();
    target.append(more, App.scrollable(table, caption));
  }

  function renderFilters() {
    const diff = base !== null;
    $("mode-label").textContent = App.t(diff ? "units.which" : "units.status");
    const statuses = ["p", "f", "s"].map((code) => [code, App.t("status." + code)]);
    if (diff) {
      // Checks by their status now, or by how they changed.
      const select = $("mode");
      select.textContent = "";
      const group = (key, options) => el("optgroup", { label: App.t(key) },
        options.map(([value, label]) => el("option", { value, text: label })));
      select.append(
        el("option", { value: "all", text: App.t("units.status.all") }),
        group("units.which.status", statuses),
        group("units.which.change", [["changed", App.t("units.change.changed")],
          ...App.CHANGE_ORDER.map((name) => [name, App.t("change." + name)])]));
      select.value = modeValue.diff;
    } else {
      fillSelect($("mode"), [["all", App.t("units.status.all")], ...statuses], modeValue.plain);
    }
    const kind = $("kind").value || "all";
    fillSelect($("kind"), [
      ["all", App.t("units.kind.all")], ["w", App.t("kind.w")], ["b", App.t("kind.b")],
    ], kind);
  }

  function setState(changes) {
    if ("idx" in changes) idx = changes.idx;
    if ("base" in changes) chosenBase = changes.base;
    resolveBase();
    App.setParams({
      v: idx === App.latest ? null : App.versions[idx].tag,
      base: chosenBase === undefined ? null : chosenBase === null ? "none" : App.versions[chosenBase].tag,
    });
    App.render();
  }

  App.start(async () => {
    slug = App.params.get("s") || "";
    summary = App.services.find((svc) => svc.slug === slug);
    if (!summary) {
      const error = new Error("unknown service " + slug);
      error.userKey = "error.noService";
      throw error;
    }
    idx = App.versionParam("v", App.latest);
    // Unless the address says otherwise, compare with the version before.
    const asked = App.params.get("base");
    chosenBase = asked === "none" ? null : App.versionParam("base", undefined);
    resolveBase();
    // Asked for a comparison (as from the comparison page): list what changed.
    if (chosenBase !== undefined) modeValue.diff = "changed";
    data = await App.loadService(slug);
    // The scenarios are not needed to draw the page, so they follow it.
    App.loadAbout(slug).then((doc) => {
      about = doc || {};
      document.querySelectorAll("#units .about-holder").forEach(fillAbout);
    }, (error) => console.error(error));
    // The service's own history is computed from its checks, so this page
    // never needs the site-wide history file.
    summary = Object.assign({}, summary, { t: App.timelineOf(data.units) });

    // A search result links here with the name of the check to show.
    op = App.params.get("op") || "";
    opShow = ["p", "a"].includes(App.params.get("opshow")) ? App.params.get("opshow") : "f";
    $("query").value = App.params.get("q") || "";
    opsOpen = op !== "";
    $("version").addEventListener("change", (e) => setState({ idx: App.tagIndex.get(e.target.value) }));
    $("base").addEventListener("change", (e) =>
      setState({ base: e.target.value === "" ? null : App.tagIndex.get(e.target.value) }));
    $("swap").addEventListener("click", () => {
      if (base !== null) setState({ idx: base, base: idx });
    });
    $("mode").addEventListener("change", (e) => {
      modeValue[base === null ? "plain" : "diff"] = e.target.value;
      renderUnits(true);
    });
    $("kind").addEventListener("change", () => renderUnits(true));
    $("query").addEventListener("input", () => renderUnits(true));

    App.onRender(() => {
      renderHead();
      renderTrend();
      renderOps();
      renderFilters();
      renderUnits(false);
    });
  });
})();

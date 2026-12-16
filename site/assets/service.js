// Service page: every check of one service, for one version or as a diff of two.
(function () {
  "use strict";
  const { el } = App;
  const $ = (id) => document.getElementById(id);
  const PAGE = 100;

  let slug = "";
  // Its icon, while the data loads, so that it is in when the heading is drawn.
  const firstIcon = App.preloadIcons([new URLSearchParams(location.search).get("s") || ""]);
  let summary = null; // the service's entry in index.json
  let data = null; // the checks of the service (App.loadService)
  // What the suite says each check does, and the operations it calls
  // (App.loadAbout), once loaded.
  let about = null;
  // The failure details of the latest version (App.loadDetails), once loaded:
  // they say how each step of a failing wire check went.
  let failures = null;
  let idx = 0;
  // The first and last versions that have checks of this service: nothing
  // outside them is offered, as there is nothing to show or to compare with.
  let first = 0;
  let last = 0;
  // The version compared with: the one chosen, or else the one before idx.
  // chosenBase is undefined while nothing is chosen, and null for "none".
  let chosenBase;
  let base = null;
  let announceTimer = null;
  let op = ""; // the operation the checks are filtered by, as "<service>:<name>"
  let unitsShown = 0; // how many checks the list shows
  // Filter values are remembered separately for the plain and the comparison view.
  const modeValue = { plain: "all", diff: "all" };

  function resolveBase() {
    base = chosenBase !== undefined ? chosenBase : idx > first ? idx - 1 : null;
    if (base === idx || (base !== null && (base < first || base > last))) base = null;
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

    $("title").replaceChildren(App.serviceIcon(slug), slug);
    $("subtitle").textContent = "";
    $("subtitle").append(el("code", { text: summary.id }));
    // A service the emulator no longer has: say since when.
    if (last < App.latest) {
      $("subtitle").append(" ", el("span", { class: "muted",
        text: App.t("service.gone", { tag: App.versions[last].tag }) }));
    }
    $("crumb-current").textContent = slug;
    $("crumb-home").href = App.href("./", { v: idx === App.latest ? null : tag });

    App.fillVersions($("version"), idx, null, first, last);
    App.fillVersions($("base"), base, "service.compare.none", first, last);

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
    $("tiles").replaceChildren(...App.summaryTiles([p, f, s], before, true));

    renderChangeTiles();

    const overall = $("overall");
    overall.textContent = "";
    if (p + f + s === 0) {
      overall.append(el("p", { class: "muted", text: App.t("service.absent", { tag }) }));
    } else {
      // The service's history has a point wherever its counts changed.
      const most = Math.max(...summary.t.map(([, a, b, c]) => a + b + c));
      overall.append(...App.summaryBar(p, f, s, most));
    }
  }

  // How the checks changed since the version compared with. The checks are
  // all loaded, so this costs nothing. With nothing compared with, the tiles
  // stay, each with a dash, so that what is under them does not move up.
  function renderChangeTiles() {
    const from = base;
    const tiles = $("change-tiles");
    tiles.textContent = "";
    tiles.classList.toggle("tiles-none", from === null);
    if (from === null) {
      const none = App.t("service.compare.none");
      tiles.append(...App.changeTiles(Object.fromEntries(App.CHANGE_ORDER.map((name) =>
        [name, [el("span", { "aria-hidden": "true", text: "\u2014" }), el("span", { class: "sr-only", text: none })]]))));
      return;
    }
    const counts = Object.fromEntries(App.CHANGE_ORDER.map((name) => [name, 0]));
    for (const unit of data.units) {
      const change = App.classify(App.stateAt(unit.t, from), App.stateAt(unit.t, idx));
      if (change !== "unchanged") counts[change]++;
    }
    tiles.append(...App.changeTiles(counts));
  }

  function renderTrend() {
    // From the version the service first appeared in; the chart counts its
    // points from there.
    const points = App.versions.slice(first, last + 1).map((v, i) => {
      const [p, f, s] = App.countsAt(summary.t, first + i);
      return { tag: v.tag, at: v.publishedAt, rate: App.rate(p, f, s), p, f, s };
    });
    App.trend($("trend"), points, {
      selected: idx - first,
      onScrub: (i) => scrub(first + i),
      onSelect: (i) => {
        scrubTo = null;
        setState({ idx: first + i });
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

  // What did not match in a step (status, body, ...), in the page's language.
  function mismatchText(code) {
    const key = "mismatch." + code;
    return App.t(key) === key ? code : App.t(key);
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
    // The scores keep only the status and error code of the two responses.
    // When those agree, the difference is in what they do not keep.
    if (d.exp !== undefined && JSON.stringify(d.exp) === JSON.stringify(d.act)) {
      add("detail.summaryOnly", el("span", {}, json(d.exp),
        el("p", { class: "muted", text: App.t("detail.sameSummary", { part: mismatchText(d.mm || "body") }) })));
    } else {
      if (d.exp !== undefined) add("detail.expected", json(d.exp));
      if (d.act !== undefined) add("detail.actual", json(d.act));
    }
    return el("div", { class: "detail" }, el("dl", {}, rows));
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

  const PHASES = { s: "setup", t: "task", d: "teardown", o: "other" };

  function phaseName(phase) {
    const key = "phase." + phase;
    return App.t(key) === key ? phase : App.t(key);
  }

  // One step: whether it passed, its phase and operation, and, when it did
  // not pass, why. outcome is undefined when the result is not known.
  // With unit and the step's place (from 0), a step that did not pass offers
  // what was sent and what AWS answered, from the check's file in the suite.
  function stepItem(phase, operation, outcome, mismatch, unit, place) {
    const bad = outcome !== undefined && outcome !== "p";
    const item = el("li", { class: bad ? "step-bad" : null });
    if (outcome !== undefined) {
      item.append(el("span", { class: "step-mark", "aria-hidden": "true" }, App.icon(bad ? "f" : "p")),
        el("span", { class: "sr-only", text: App.t("step." + outcome) + ": " }));
    }
    item.append(el("span", { class: "muted", text: phaseName(phase) }), " ", el("code", { text: operation }));
    if (bad) {
      item.append(" — " + App.t("step." + outcome) + (mismatch ? ": " + mismatchText(mismatch) : ""));
      if (unit && App.suiteUrl(unit)) item.append(awsAnswer(unit, place, operation));
    }
    return item;
  }

  function awsAnswer(unit, place, operation) {
    const box = el("details", { class: "aws-answer" }, el("summary", { text: App.t("step.aws") }));
    box.addEventListener("toggle", async () => {
      if (!box.open || box.dataset.filled) return;
      box.dataset.filled = "1";
      const wait = el("p", { class: "muted", text: App.t("loading") });
      box.append(wait);
      try {
        const file = await App.loadSuiteFile(unit);
        const steps = Array.isArray(file.steps) ? file.steps : [];
        // The scores list the steps in the file's order; the operation confirms it.
        const step = steps[place] && steps[place].operation === operation ? steps[place] : null;
        wait.replaceWith(step ? stepExchange(step) : el("p", { class: "muted", text: App.t("step.awsNone") }));
      } catch (error) {
        console.error(error);
        wait.replaceWith(el("p", { class: "notice", role: "alert", text: App.t("error.load") }));
      }
    });
    return box;
  }

  // A step as the suite records it: the request, AWS's response, and the
  // parts of the response that are not compared as they are.
  function stepExchange(step) {
    const rows = [];
    const add = (key, node) => rows.push(el("dt", { text: App.t(key) }), el("dd", {}, node));
    const json = (value) => el("pre", { text: JSON.stringify(value, null, 1) });
    const input = step.input || {};
    if (input.body !== undefined) add("step.request", json(input.body));
    const output = step.output || {};
    if (output.status !== undefined) add("step.status", String(output.status));
    if (output.body !== undefined) add("step.body", json(output.body));
    if (output.headers !== undefined) add("step.headers", json(output.headers));
    const match = step.match || {};
    const loose = [];
    for (const path of Array.isArray(match.ignore) ? match.ignore : []) {
      loose.push(el("li", {}, el("code", { text: String(path) }), " — " + App.t("step.ignored")));
    }
    for (const rule of Array.isArray(match.overrides) ? match.overrides : []) {
      loose.push(el("li", {}, el("code", { text: String(rule.path) }), " — ", el("code", { text: String(rule.policy) })));
    }
    if (loose.length) add("step.loose", el("ul", { class: "loose" }, loose));
    return el("div", { class: "detail" }, el("dl", {}, rows));
  }

  // A wire check's steps in order, with how each went when that is known:
  // all passed when the check did, and from the failure details of the latest
  // version when it failed.
  function stepOutline(unit, steps, state) {
    const list = el("ol", { class: "steps" });
    const note = el("p", { class: "muted", hidden: true });
    let label = App.t("about.steps", { n: App.num(steps.length) });
    const d = state === "f" && idx === App.latest && failures ? failures.d[unit.id] : null;
    if (d && d.steps && d.steps.length) {
      // The details hold the steps as they ran; a long check keeps its first ones.
      d.steps.forEach(([phase, operation, outcome, mismatch], place) => {
        list.append(stepItem(phase, operation, outcome, mismatch, unit, place));
      });
      const total = d.ts || d.steps.length;
      if (total > d.steps.length) {
        steps.slice(d.steps.length).forEach((step) =>
          list.append(stepItem(PHASES[step[0]] || "other", step.slice(1), undefined)));
        note.textContent = App.t("about.stepsCut", { n: App.num(d.steps.length) });
        note.hidden = false;
      }
      const failed = d.steps.filter((step) => step[2] !== "p").length;
      label = App.t("about.stepsFailed", { n: App.num(total), fail: App.num(failed) });
    } else {
      for (const step of steps) {
        list.append(stepItem(PHASES[step[0]] || "other", step.slice(1), state === "p" ? "p" : undefined));
      }
      if (state === "f" && idx !== App.latest) {
        note.textContent = App.t("about.stepsLatest");
        note.hidden = false;
      }
    }
    return el("details", { class: "about-steps" }, el("summary", { text: label }), list, note);
  }

  // The scenario goes into the check's cell once the file is in.
  function fillAbout(holder) {
    const entry = about && about.c && about.c[holder.dataset.id];
    if (!entry || holder.childNodes.length) return;
    if (entry.x) holder.append(scenario(entry.x));
    if (entry.s && entry.s.length) {
      const unit = data.units.find((u) => u.id === holder.dataset.id);
      holder.append(stepOutline(unit, entry.s, holder.dataset.state));
    }
  }

  function checkCell(unit, state) {
    // The name leads to the check's test in the evaluation suite.
    const name = el("code", { class: "check-id", text: unit.id });
    const url = App.suiteUrl(unit);
    const holder = el("div", { class: "about-holder", "data-id": unit.id, "data-state": state });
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
    const opIndex = op && about ? about.ops.indexOf(op) : -1;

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
      if (opIndex >= 0 && !callsOp(row.unit.id, opIndex)) return false;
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
    if (rows.length === 0) {
      target.replaceChildren(el("p", { class: "muted", text: App.t("units.empty") }));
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
      unitsShown = shown;
      const left = rows.length - shown;
      more.hidden = left === 0;
      more.textContent = App.t("units.more", { n: App.num(Math.min(left, PAGE)) });
    }
    // Drawn again for another version (announce is false), the list shows as
    // many checks as before and keeps its place; a new filter starts afresh.
    const want = announce ? 0 : unitsShown;
    append();
    while (shown < Math.min(want, rows.length)) append();
    App.replaceKeepingScroll(target, [more, App.scrollable(table, caption)], !announce);
  }

  function callsOp(id, n) {
    const entry = about.c[id];
    return !!(entry && entry.o && entry.o.includes(n));
  }

  // The operations the checks call, this service's first, each with how many
  // of the checks calling it fail in the version shown.
  function renderOpFilter() {
    const select = $("op");
    select.textContent = "";
    select.append(el("option", { value: "", text: App.t("units.op.all") }));
    if (!about || !about.ops || about.ops.length === 0) {
      select.disabled = !about;
      select.value = "";
      return;
    }
    select.disabled = false;
    const counts = about.ops.map(() => ({ n: 0, fail: 0 }));
    for (const unit of data.units) {
      const entry = about.c[unit.id];
      if (!entry || !entry.o) continue;
      const point = App.pointAt(unit.t, idx);
      const now = point ? point[1] : "-";
      if (now === "-") continue;
      for (const n of entry.o) {
        counts[n].n++;
        if (now === "f") counts[n].fail++;
      }
    }
    const own = [];
    const other = [];
    about.ops.forEach((name, n) => {
      if (counts[n].n === 0) return;
      const [service, operation] = name.split(":");
      const mine = service === slug;
      const text = App.t("units.op.option", { op: mine ? operation : name,
        n: App.num(counts[n].n), fail: App.num(counts[n].fail) });
      (mine ? own : other).push(el("option", { value: name, text }));
    });
    if (own.length) select.append(el("optgroup", { label: App.t("units.op.own") }, own));
    if (other.length) select.append(el("optgroup", { label: App.t("units.op.other") }, other));
    select.value = op;
    // An operation no check calls in this version is not offered.
    if (select.value !== op) select.value = "";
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
    // The details are small, and say from the start which steps failed.
    Promise.all([App.loadAbout(slug), App.loadDetails(slug).catch((error) => {
      console.error(error);
      return null;
    })]).then(([doc, extra]) => {
      failures = extra;
      about = doc && doc.c ? doc : { ops: [], c: {} };
      renderOpFilter();
      if (op) renderUnits(false);
      else document.querySelectorAll("#units .about-holder").forEach(fillAbout);
    }, (error) => {
      console.error(error);
      about = { ops: [], c: {} };
      renderOpFilter();
    });
    // The service's own history is computed from its checks, so this page
    // never needs the site-wide history file.
    summary = Object.assign({}, summary, { t: App.timelineOf(data.units) });
    first = App.firstVersion(summary.t) || 0;
    last = App.lastVersion(summary.t);
    if (last === null) last = App.latest;
    // An address from before the service existed or after it was removed (an
    // old link, or a comparison in which it was added) shows the nearest
    // version that has it.
    idx = Math.min(Math.max(idx, first), last);
    if (chosenBase !== undefined && chosenBase !== null && (chosenBase < first || chosenBase > last)) {
      chosenBase = null;
    }
    resolveBase();
    if (App.params.get("v") !== null || App.params.get("base") !== null) {
      App.setParams({
        v: idx === App.latest ? null : App.versions[idx].tag,
        base: chosenBase === undefined ? null : base === null ? "none" : App.versions[base].tag,
      });
    }

    // A search result links here with the name of the check to show.
    op = App.params.get("op") || "";
    // An operation of this service may be named without the service.
    if (op && !op.includes(":")) op = slug + ":" + op;
    $("query").value = App.params.get("q") || "";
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
    $("op").addEventListener("change", (e) => {
      op = e.target.value;
      App.setParams({ op: op || null });
      renderUnits(true);
    });
    $("query").addEventListener("input", () => renderUnits(true));

    App.onRender(() => {
      renderHead();
      renderTrend();
      renderFilters();
      renderOpFilter();
      renderUnits(false);
    });
    await firstIcon;
  });
})();

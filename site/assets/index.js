// Overview page: summary for one version and the table of contents of services.
(function () {
  "use strict";
  const { el } = App;
  const $ = (id) => document.getElementById(id);

  let idx = 0;
  let announceTimer = null;
  const sort = { key: "slug", dir: "asc" };

  async function setVersion(next) {
    // Totals of the latest version come with the page; older ones need the history.
    if (next !== App.latest) await App.loadHistory(next, next);
    idx = next;
    App.setParams({ v: idx === App.latest ? null : App.versions[idx].tag });
    App.render();
  }

  // The services in the order the list shows them (as App.table sorts them).
  function listOrder(rows) {
    const sign = sort.dir === "desc" ? -1 : 1;
    return rows.slice().sort((a, b) => {
      const x = a[sort.key];
      const y = b[sort.key];
      if (x === y) return 0;
      if (x === null) return 1;
      if (y === null) return -1;
      return (typeof x === "string" ? x.localeCompare(y) : x - y) * sign;
    }).map((row) => row.slug);
  }

  // The rows the whole list shows first, whose icons it waits for.
  const FIRST_ROWS = 20;

  function serviceRows() {
    return App.services
      .map((svc) => {
        const [p, f, s] = App.serviceCounts(svc, idx);
        // Each service's bar is on the scale of its own most checks of any version.
        return { slug: svc.slug, name: svc.name, p, f, s, total: p + f + s, rate: App.rate(p, f, s),
          most: svc.m };
      })
      .filter((row) => row.total > 0);
  }

  function renderSummary(rows) {
    const v = App.versions[idx];
    App.fillVersions($("version"), idx);

    const meta = el("p", { id: "version-meta", class: "muted" });
    meta.append(App.t("version.published", { date: App.date(v.publishedAt) }));
    if (v.commit) {
      meta.append(" · ", App.t("version.commit"), " ",
        el("a", { href: App.commitUrl(v.commit) }, el("code", { text: v.commit.slice(0, 7) })));
    }
    meta.append(" · ", el("a", { href: App.releaseUrl(v.tag), text: App.t("version.release") }));

    const tiles = $("tiles");
    tiles.textContent = "";
    tiles.append(
      App.tile(App.t("stat.rate"), App.pctParts(App.rate(v.p, v.f, v.s)), null, "tile-hero"),
      App.tile(App.t("stat.passed"), App.num(v.p)),
      App.tile(App.t("stat.failed"), App.num(v.f)),
      App.tile(App.t("stat.skipped"), App.num(v.s)),
      App.tile(App.t("stat.units"), App.num(v.p + v.f + v.s)),
      App.tile(App.t("stat.services"), App.num(rows.length))
    );

    const overall = $("overall");
    overall.textContent = "";
    const most = Math.max(...App.versions.map((x) => x.p + x.f + x.s));
    const [bar, legend] = App.summaryBar(v.p, v.f, v.s, most);
    // Below the bar: the legend on the left, the release's details on the right.
    overall.append(bar, el("div", { class: "summary-foot" }, legend, meta));
  }

  // While the pointer is dragged over the chart, the summary and the list
  // follow it. The chart itself is left alone, and the address is updated
  // only on release (setVersion).
  let scrubTo = null;
  function scrub(next) {
    scrubTo = next;
    // Older versions need their part of the history; it is fetched on first use.
    if (next !== App.latest && !App.hasHistory(next)) {
      App.loadHistory(next, next).then(() => {
        if (scrubTo !== null) scrub(scrubTo);
      }).catch((error) => console.error(error));
      return;
    }
    requestAnimationFrame(() => {
      if (scrubTo === null || scrubTo === idx) return;
      idx = scrubTo;
      const rows = serviceRows();
      renderSummary(rows);
      renderServices(rows, false);
    });
  }

  function renderTrend() {
    const points = App.versions.map((v) => ({
      tag: v.tag, at: v.publishedAt, rate: App.rate(v.p, v.f, v.s), p: v.p, f: v.f, s: v.s,
    }));
    App.trend($("trend"), points, {
      selected: idx,
      onScrub: scrub,
      onSelect: (next) => {
        scrubTo = null;
        setVersion(next);
      },
    });
  }

  // Shown first, so the overview stays short. The choice is this site's own:
  // services most projects are likely to use.
  const MAJOR = new Set([
    "acm", "apigateway", "apigatewayv2", "athena", "bedrockruntime", "cloudformation", "cloudfront",
    "cloudwatch", "cloudwatchlogs", "cognitoidentityprovider", "dynamodb", "ec2", "ecr", "ecs", "eks",
    "elasticache", "elasticloadbalancingv2", "eventbridge", "firehose", "glue", "iam", "kinesis", "kms",
    "lambda", "opensearch", "rds", "redshift", "route53", "s3", "secretsmanager", "sesv2", "sfn",
    "sns", "sqs", "ssm", "sts",
  ]);
  let showAll = false;
  // The list first shows these, by name: fetch their icons while the data loads.
  const firstIcons = App.preloadIcons([...MAJOR].sort());

  function renderServices(rows, announce) {
    const query = $("filter").value.trim().toLowerCase();
    const tag = App.versions[idx].tag;
    // A filter looks through every service, whatever is listed.
    const majorOnly = !showAll && !query;
    $("scope").textContent = App.t(showAll ? "services.major" : "services.all", { total: App.num(rows.length) });
    $("scope-note").hidden = !majorOnly;
    const visible = rows.filter((row) => {
      if (majorOnly && !MAJOR.has(row.slug)) return false;
      return !query || row.slug.includes(query) || row.name.toLowerCase().includes(query);
    });

    const countText = App.t("services.count", { n: App.num(visible.length), total: App.num(rows.length) });
    $("services-count").textContent = countText;
    if (announce) {
      clearTimeout(announceTimer);
      announceTimer = setTimeout(() => App.announce(countText), 400);
    }

    const target = $("services");
    if (visible.length === 0) {
      target.replaceChildren(el("p", { class: "muted", text: App.t("services.empty") }));
      return;
    }
    // Drawn again for another version (announce is false), the list keeps
    // its place; a new filter starts it from the top.
    App.replaceKeepingScroll(target, [App.table({
      caption: App.t("services.caption", { tag }),
      rowHeader: "slug",
      state: sort,
      rows: visible,
      columns: [
        {
          key: "slug", label: App.t("col.service"), value: (r) => r.slug,
          cell: (r) => el("span", { class: "svc" }, App.serviceIcon(r.slug), el("span", {},
            el("a", { href: App.href("service.html", { s: r.slug, v: idx === App.latest ? null : tag }),
              text: r.slug }),
            el("span", { class: "svc-name", text: r.name }))),
        },
        {
          key: "rate", label: App.t("col.rate"), num: true, value: (r) => r.rate,
          cell: (r) => el("span", { class: "rate-cell" }, App.bar(r.p, r.f, r.s, r.most),
            el("span", { class: "pct", text: App.pctShort(r.rate) })),
        },
        { key: "p", label: App.t("col.passed"), num: true, value: (r) => r.p, cell: (r) => App.num(r.p) },
        { key: "f", label: App.t("col.failed"), num: true, value: (r) => r.f, cell: (r) => App.num(r.f) },
        { key: "s", label: App.t("col.skipped"), num: true, value: (r) => r.s, cell: (r) => App.num(r.s) },
        { key: "total", label: App.t("col.total"), num: true, value: (r) => r.total,
          cell: (r) => App.num(r.total) },
      ],
    })], !announce);
  }

  App.start(async () => {
    idx = App.versionParam("v", App.latest);
    if (idx !== App.latest) await App.loadHistory(idx, idx);
    $("version").addEventListener("change", (event) => setVersion(App.tagIndex.get(event.target.value)));
    $("filter").addEventListener("input", () => renderServices(serviceRows(), true));
    showAll = App.params.get("all") === "1";
    // About to show every service (pointer over the button, or focus on it):
    // fetch their icons, in the order the list shows them, so that they are
    // in by the time it does. Only then: most readers never ask for it.
    const preloadAll = () => {
      if (!showAll) App.preloadIcons(listOrder(serviceRows()), 0);
    };
    for (const type of ["pointerenter", "focus", "touchstart"]) {
      $("scope").addEventListener(type, preloadAll, { passive: true });
    }
    $("scope").addEventListener("click", async () => {
      showAll = !showAll;
      App.setParams({ all: showAll ? "1" : null });
      if (showAll) await App.preloadIcons(listOrder(serviceRows()).slice(0, FIRST_ROWS));
      renderServices(serviceRows(), true);
    });
    App.onRender(() => {
      App.setMeta(App.t("site.title") + ": " + App.t("site.tagline"));
      const rows = serviceRows();
      renderSummary(rows);
      renderTrend();
      renderServices(rows, false);
    });
    await firstIcons;
    if (showAll) await App.preloadIcons(listOrder(serviceRows()).slice(0, FIRST_ROWS));
  });
})();

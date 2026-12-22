"use strict";

(function () {
  const BAR_COUNT = 30;
  const REFRESH_MS = 30000;

  const slugLabel = document.getElementById("status-slug-label");
  const errorBox = document.getElementById("status-error");
  const contentBox = document.getElementById("status-content");
  const banner = document.getElementById("overall-banner");
  const overallTitle = document.getElementById("overall-title");
  const overallUpdated = document.getElementById("overall-updated");
  const monitorsBox = document.getElementById("public-monitors");
  const incidentsBox = document.getElementById("public-incidents");

  function el(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function safeHttpURL(raw) {
    try {
      const parsed = new URL(raw);
      if (parsed.protocol === "http:" || parsed.protocol === "https:") {
        return parsed.href;
      }
    } catch (_) {
      return "";
    }
    return "";
  }

  function getSlugFromPath() {
    const prefix = "/status/";
    const path = window.location.pathname;
    if (!path.startsWith(prefix)) return "";
    const raw = path.slice(prefix.length).replace(/\/+$/, "");
    try {
      return decodeURIComponent(raw);
    } catch (_) {
      return raw;
    }
  }

  function formatTime(iso) {
    if (!iso) return "never";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString();
  }

  function statusBadge(status) {
    if (status === "up") return el("span", "badge badge-up", "UP");
    if (status === "down") return el("span", "badge badge-down", "DOWN");
    return el("span", "badge badge-unknown", "UNKNOWN");
  }

  function overallLabel(status) {
    if (status === "major_outage") return "Major Outage";
    if (status === "degraded") return "Degraded Performance";
    return "All Systems Operational";
  }

  function buildBars(recentChecks) {
    const wrap = el("div", "bars-wrap");
    const strip = el("div", "bars");

    // Backend returns public recent_checks sorted oldest-to-newest.
    const items = (recentChecks || []).slice(-BAR_COUNT);
    const padCount = Math.max(0, BAR_COUNT - items.length);

    for (let i = 0; i < padCount; i++) {
      const empty = el("div", "bar bar-empty");
      empty.title = "No check yet";
      strip.appendChild(empty);
    }

    items.forEach(function (chk) {
      const bar = el("div", chk.ok ? "bar bar-ok" : "bar bar-fail");
      bar.title = [
        chk.ok ? "UP" : "DOWN",
        chk.latency_ms + " ms",
        formatTime(chk.checked_at)
      ].join(" · ");
      strip.appendChild(bar);
    });

    const caption = el("div", "bars-caption");
    caption.appendChild(el("span", "", "Older"));
    caption.appendChild(el("span", "", "Last " + items.length + " checks"));
    wrap.appendChild(strip);
    wrap.appendChild(caption);
    return wrap;
  }

  function showError(msg) {
    contentBox.classList.add("hidden");
    errorBox.textContent = msg;
    errorBox.classList.remove("hidden");
  }

  function renderStatusPage(page) {
    errorBox.classList.add("hidden");
    contentBox.classList.remove("hidden");

    const overall = page.overall_status || "operational";
    banner.className = "status-banner " + (overall === "degraded" || overall === "major_outage" ? overall : "operational");
    overallTitle.textContent = overallLabel(overall);
    overallUpdated.textContent = "Updated " + formatTime(page.updated_at);
    document.title = page.slug + " · PulseWatch Status";

    monitorsBox.replaceChildren();
    const monitors = page.monitors || [];
    if (monitors.length === 0) {
      monitorsBox.appendChild(el("div", "card empty-state", "No public monitors configured yet."));
    } else {
      monitors.forEach(function (m) {
        const card = el("article", "monitor-card");
        const top = el("div", "monitor-top");
        const info = el("div");
        const titleRow = el("div", "monitor-title-row");
        titleRow.appendChild(el("span", "monitor-name", m.name));
        titleRow.appendChild(statusBadge(m.status));
        info.appendChild(titleRow);

        const safeHref = safeHttpURL(m.url);
        if (safeHref) {
          const link = el("a", "monitor-url", m.url);
          link.href = safeHref;
          link.target = "_blank";
          link.rel = "noopener noreferrer";
          info.appendChild(link);
        } else {
          info.appendChild(el("span", "monitor-url", m.url));
        }

        const right = el("div", "muted");
        const uptime = typeof m.uptime_24h === "number" ? m.uptime_24h.toFixed(1) + "%" : "0.0%";
        right.appendChild(document.createTextNode("24h uptime: "));
        right.appendChild(el("strong", "", uptime));
        right.style.color = "var(--text)";

        top.appendChild(info);
        top.appendChild(right);
        card.appendChild(top);

        const meta = el("div", "monitor-metrics");
        const lastCheck = el("span");
        lastCheck.appendChild(document.createTextNode("Last checked: "));
        lastCheck.appendChild(el("strong", "", formatTime(m.last_checked_at)));
        meta.appendChild(lastCheck);
        card.appendChild(meta);

        card.appendChild(buildBars(m.recent_checks));
        monitorsBox.appendChild(card);
      });
    }

    incidentsBox.replaceChildren();
    const incidents = page.incidents || [];
    if (incidents.length === 0) {
      incidentsBox.appendChild(el("p", "muted", "No recent incidents reported."));
    } else {
      incidents.forEach(function (inc) {
        const item = el("div", inc.resolved_at ? "incident-item resolved" : "incident-item");
        const head = el("div", "incident-head");
        const prefix = inc.monitor_name ? inc.monitor_name + " · " : "";
        const state = inc.resolved_at ? "Resolved" : "Ongoing";
        head.appendChild(el("span", "", prefix + state));
        head.appendChild(el("span", "muted", formatTime(inc.started_at)));
        item.appendChild(head);
        if (inc.resolved_at) {
          item.appendChild(el("div", "muted", "Resolved at " + formatTime(inc.resolved_at)));
        }
        if (inc.initial_error) {
          item.appendChild(el("div", "incident-err", inc.initial_error));
        }
        incidentsBox.appendChild(item);
      });
    }
  }

  async function loadStatus() {
    const slug = getSlugFromPath();
    if (!slug) {
      showError("Invalid status page URL.");
      return;
    }
    slugLabel.textContent = "/status/" + slug;

    try {
      const resp = await fetch("/api/v1/public/status/" + encodeURIComponent(slug));
      let data = null;
      const ct = resp.headers.get("Content-Type") || "";
      if (ct.includes("application/json")) {
        data = await resp.json();
      }
      if (!resp.ok) {
        const msg = resp.status === 404 ? "Status page not found." : (data && data.error ? data.error : "Unable to load status page.");
        showError(msg);
        return;
      }
      renderStatusPage(data);
    } catch (_) {
      showError("Network error while loading status page.");
    }
  }

  loadStatus();
  setInterval(loadStatus, REFRESH_MS);
})();

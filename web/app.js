"use strict";

(function () {
  const TOKEN_KEY = "pulsewatch_token";
  const BAR_COUNT = 30;
  const REFRESH_MS = 15000;

  let authMode = "login";
  let currentUser = null;
  let refreshTimer = null;
  const openDrawers = new Set();

  const authView = document.getElementById("auth-view");
  const dashboardView = document.getElementById("dashboard-view");
  const tabLogin = document.getElementById("tab-login");
  const tabRegister = document.getElementById("tab-register");
  const slugField = document.getElementById("slug-field");
  const authForm = document.getElementById("auth-form");
  const authEmail = document.getElementById("auth-email");
  const authPassword = document.getElementById("auth-password");
  const authSlug = document.getElementById("auth-slug");
  const authSubmit = document.getElementById("auth-submit");
  const authError = document.getElementById("auth-error");

  const userEmailEl = document.getElementById("user-email");
  const publicStatusLink = document.getElementById("public-status-link");
  const refreshBtn = document.getElementById("refresh-btn");
  const logoutBtn = document.getElementById("logout-btn");
  const dashNotice = document.getElementById("dash-notice");

  const kpiTotal = document.getElementById("kpi-total");
  const kpiUp = document.getElementById("kpi-up");
  const kpiDown = document.getElementById("kpi-down");
  const kpiUptime = document.getElementById("kpi-uptime");
  const lastUpdatedEl = document.getElementById("last-updated");
  const createForm = document.getElementById("create-monitor-form");
  const createBtn = document.getElementById("create-monitor-btn");
  const monitorsList = document.getElementById("monitors-list");

  function getToken() {
    return localStorage.getItem(TOKEN_KEY) || "";
  }

  function setToken(token) {
    if (token) {
      localStorage.setItem(TOKEN_KEY, token);
    } else {
      localStorage.removeItem(TOKEN_KEY);
    }
  }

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

  function showAuthError(msg) {
    if (!msg) {
      authError.textContent = "";
      authError.classList.add("hidden");
      return;
    }
    authError.textContent = msg;
    authError.classList.remove("hidden");
  }

  function showNotice(msg, isError) {
    if (!msg) {
      dashNotice.textContent = "";
      dashNotice.classList.add("hidden");
      dashNotice.classList.remove("alert-error", "alert-ok");
      return;
    }
    dashNotice.textContent = msg;
    dashNotice.classList.remove("hidden", "alert-error", "alert-ok");
    dashNotice.classList.add(isError ? "alert-error" : "alert-ok");
  }

  function formatTime(iso) {
    if (!iso) return "never";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString();
  }

  function formatLatency(ms) {
    if (ms === null || ms === undefined) return "—";
    return ms + " ms";
  }

  function formatUptime(val) {
    if (typeof val !== "number" || Number.isNaN(val)) return "0.0%";
    return val.toFixed(1) + "%";
  }

  async function apiFetch(path, options) {
    const opts = options || {};
    const headers = Object.assign({}, opts.headers || {});
    const token = getToken();
    if (token) {
      headers.Authorization = "Bearer " + token;
    }
    if (opts.body !== undefined) {
      headers["Content-Type"] = "application/json";
    }

    const resp = await fetch(path, {
      method: opts.method || "GET",
      headers: headers,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined
    });

    if (resp.status === 204) {
      return null;
    }

    let data = null;
    const ct = resp.headers.get("Content-Type") || "";
    if (ct.includes("application/json")) {
      data = await resp.json();
    }

    if (!resp.ok) {
      if (resp.status === 401 && getToken() && !path.startsWith("/api/v1/auth/login")) {
        signOut();
      }
      const errMsg = data && data.error ? data.error : "Request failed (" + resp.status + ")";
      throw new Error(errMsg);
    }
    return data;
  }

  function setAuthMode(mode) {
    authMode = mode;
    const isReg = mode === "register";
    tabLogin.classList.toggle("active", !isReg);
    tabLogin.setAttribute("aria-selected", String(!isReg));
    tabRegister.classList.toggle("active", isReg);
    tabRegister.setAttribute("aria-selected", String(isReg));
    slugField.classList.toggle("hidden", !isReg);
    authPassword.autocomplete = isReg ? "new-password" : "current-password";
    authSubmit.textContent = isReg ? "Create Account" : "Sign In";
    showAuthError("");
  }

  function showAuthView() {
    if (refreshTimer) {
      clearInterval(refreshTimer);
      refreshTimer = null;
    }
    dashboardView.classList.add("hidden");
    authView.classList.remove("hidden");
  }

  function showDashboardView(user) {
    currentUser = user;
    userEmailEl.textContent = user.email;
    publicStatusLink.href = "/status/" + encodeURIComponent(user.status_slug);
    authView.classList.add("hidden");
    dashboardView.classList.remove("hidden");
    showNotice("", false);

    if (refreshTimer) clearInterval(refreshTimer);
    refreshTimer = setInterval(loadMonitors, REFRESH_MS);
    loadMonitors();
  }

  function signOut() {
    setToken("");
    currentUser = null;
    openDrawers.clear();
    monitorsList.replaceChildren();
    showAuthView();
  }

  function buildStatusBadge(monitor) {
    if (!monitor.is_active) {
      return el("span", "badge badge-paused", "PAUSED");
    }
    const status = monitor.status || "unknown";
    if (status === "up") return el("span", "badge badge-up", "UP");
    if (status === "down") return el("span", "badge badge-down", "DOWN");
    return el("span", "badge badge-unknown", "UNKNOWN");
  }

  function buildBars(checks) {
    const wrap = el("div", "bars-wrap");
    const strip = el("div", "bars");

    // API returns newest-first; display oldest-to-newest left-to-right.
    const ordered = (checks || []).slice(0, BAR_COUNT).reverse();
    const padCount = Math.max(0, BAR_COUNT - ordered.length);

    for (let i = 0; i < padCount; i++) {
      const empty = el("div", "bar bar-empty");
      empty.title = "No check yet";
      strip.appendChild(empty);
    }

    ordered.forEach(function (chk) {
      const bar = el("div", chk.ok ? "bar bar-ok" : "bar bar-fail");
      const parts = [
        chk.ok ? "UP" : "DOWN",
        chk.status_code ? "HTTP " + chk.status_code : "no response",
        chk.latency_ms + " ms",
        formatTime(chk.checked_at)
      ];
      if (chk.error_message) {
        parts.push(chk.error_message);
      }
      bar.title = parts.join(" · ");
      strip.appendChild(bar);
    });

    const caption = el("div", "bars-caption");
    caption.appendChild(el("span", "", "Older"));
    caption.appendChild(el("span", "", "Last " + ordered.length + " checks"));
    wrap.appendChild(strip);
    wrap.appendChild(caption);
    return wrap;
  }

  function renderDrawerContent(drawer, detail, incidents) {
    drawer.replaceChildren();

    const statsRow = el("div", "monitor-metrics");
    const addStat = function (label, value) {
      const span = el("span");
      span.appendChild(document.createTextNode(label + ": "));
      span.appendChild(el("strong", "", value));
      statsRow.appendChild(span);
    };
    addStat("Avg latency (24h)", formatLatency(detail.avg_latency_ms));
    addStat("P95 latency (24h)", formatLatency(detail.p95_latency_ms));
    addStat("Failure threshold", String(detail.failure_threshold));
    addStat("Consecutive failures", String(detail.consecutive_failures));
    addStat("Public", detail.is_public ? "Yes" : "No");
    if (detail.webhook_url) {
      addStat("Webhook", detail.webhook_url);
    }
    drawer.appendChild(statsRow);

    const incTitle = el("h3", "section-title", "Recent Incidents");
    incTitle.style.fontSize = "0.92rem";
    incTitle.style.marginTop = "14px";
    drawer.appendChild(incTitle);

    if (!incidents || incidents.length === 0) {
      drawer.appendChild(el("p", "muted", "No incidents recorded for this monitor."));
      return;
    }

    const list = el("div", "incident-list");
    incidents.forEach(function (inc) {
      const item = el("div", inc.resolved_at ? "incident-item resolved" : "incident-item");
      const head = el("div", "incident-head");
      const stateLabel = inc.resolved_at ? "Resolved" : "Ongoing";
      head.appendChild(el("span", "", stateLabel + " · Started " + formatTime(inc.started_at)));
      if (inc.resolved_at) {
        head.appendChild(el("span", "muted", "Resolved " + formatTime(inc.resolved_at)));
      }
      item.appendChild(head);
      if (inc.initial_error) {
        item.appendChild(el("div", "incident-err", inc.initial_error));
      }
      list.appendChild(item);
    });
    drawer.appendChild(list);
  }

  async function loadDrawer(monitorId, drawer) {
    drawer.replaceChildren(el("p", "muted", "Loading details..."));
    try {
      const results = await Promise.all([
        apiFetch("/api/v1/monitors/" + monitorId),
        apiFetch("/api/v1/monitors/" + monitorId + "/incidents?limit=15")
      ]);
      renderDrawerContent(drawer, results[0], results[1]);
    } catch (err) {
      drawer.replaceChildren(el("p", "muted", "Failed to load details: " + err.message));
    }
  }

  function renderMonitorCard(monitor, checks) {
    const card = el("article", "monitor-card");

    const top = el("div", "monitor-top");
    const info = el("div");
    const titleRow = el("div", "monitor-title-row");
    titleRow.appendChild(el("span", "monitor-name", monitor.name));
    titleRow.appendChild(buildStatusBadge(monitor));
    if (!monitor.is_public) {
      titleRow.appendChild(el("span", "badge badge-unknown", "PRIVATE"));
    }
    info.appendChild(titleRow);

    const safeHref = safeHttpURL(monitor.url);
    if (safeHref) {
      const link = el("a", "monitor-url", monitor.url);
      link.href = safeHref;
      link.target = "_blank";
      link.rel = "noopener noreferrer";
      info.appendChild(link);
    } else {
      info.appendChild(el("span", "monitor-url", monitor.url));
    }

    const actions = el("div", "monitor-actions");
    const detailsBtn = el("button", "btn btn-sm", openDrawers.has(monitor.id) ? "Hide Details" : "Details & Incidents");
    detailsBtn.type = "button";

    const toggleBtn = el("button", "btn btn-sm", monitor.is_active ? "Pause" : "Resume");
    toggleBtn.type = "button";
    toggleBtn.addEventListener("click", async function () {
      toggleBtn.disabled = true;
      try {
        await apiFetch("/api/v1/monitors/" + monitor.id, {
          method: "PATCH",
          body: { is_active: !monitor.is_active }
        });
        await loadMonitors();
      } catch (err) {
        showNotice(err.message, true);
        toggleBtn.disabled = false;
      }
    });

    const deleteBtn = el("button", "btn btn-sm btn-danger", "Delete");
    deleteBtn.type = "button";
    deleteBtn.addEventListener("click", async function () {
      if (!window.confirm('Delete monitor "' + monitor.name + '"?')) return;
      deleteBtn.disabled = true;
      try {
        await apiFetch("/api/v1/monitors/" + monitor.id, { method: "DELETE" });
        openDrawers.delete(monitor.id);
        showNotice("Monitor deleted.", false);
        await loadMonitors();
      } catch (err) {
        showNotice(err.message, true);
        deleteBtn.disabled = false;
      }
    });

    actions.appendChild(detailsBtn);
    actions.appendChild(toggleBtn);
    actions.appendChild(deleteBtn);

    top.appendChild(info);
    top.appendChild(actions);
    card.appendChild(top);

    const metrics = el("div", "monitor-metrics");
    const addMetric = function (label, value) {
      const span = el("span");
      span.appendChild(document.createTextNode(label + ": "));
      span.appendChild(el("strong", "", value));
      metrics.appendChild(span);
    };
    addMetric("Uptime 24h", formatUptime(monitor.uptime_24h));
    addMetric("Last latency", formatLatency(monitor.last_latency_ms));
    addMetric("Interval", monitor.interval_sec + "s");
    addMetric("Expected", "HTTP " + monitor.expected_status);
    addMetric("Last check", formatTime(monitor.last_checked_at));
    card.appendChild(metrics);

    card.appendChild(buildBars(checks));

    const drawer = el("div", openDrawers.has(monitor.id) ? "drawer" : "drawer hidden");
    card.appendChild(drawer);

    detailsBtn.addEventListener("click", function () {
      if (openDrawers.has(monitor.id)) {
        openDrawers.delete(monitor.id);
        drawer.classList.add("hidden");
        detailsBtn.textContent = "Details & Incidents";
      } else {
        openDrawers.add(monitor.id);
        drawer.classList.remove("hidden");
        detailsBtn.textContent = "Hide Details";
        loadDrawer(monitor.id, drawer);
      }
    });

    if (openDrawers.has(monitor.id)) {
      loadDrawer(monitor.id, drawer);
    }

    return card;
  }

  function updateKPIs(monitors) {
    const total = monitors.length;
    let up = 0;
    let down = 0;
    let uptimeSum = 0;

    monitors.forEach(function (m) {
      if (m.is_active && m.status === "up") up++;
      if (m.is_active && m.status === "down") down++;
      uptimeSum += typeof m.uptime_24h === "number" ? m.uptime_24h : 0;
    });

    kpiTotal.textContent = String(total);
    kpiUp.textContent = String(up);
    kpiDown.textContent = String(down);
    kpiUptime.textContent = total > 0 ? (uptimeSum / total).toFixed(1) + "%" : "—";
  }

  async function loadMonitors() {
    if (!getToken()) return;
    try {
      const monitors = await apiFetch("/api/v1/monitors");
      updateKPIs(monitors);

      const checksList = await Promise.all(
        monitors.map(function (m) {
          return apiFetch("/api/v1/monitors/" + m.id + "/checks?limit=" + BAR_COUNT).catch(function () {
            return [];
          });
        })
      );

      monitorsList.replaceChildren();
      if (monitors.length === 0) {
        const empty = el("div", "card empty-state", "No monitors yet. Add your first HTTP endpoint above to start checking.");
        monitorsList.appendChild(empty);
      } else {
        monitors.forEach(function (m, idx) {
          monitorsList.appendChild(renderMonitorCard(m, checksList[idx]));
        });
      }
      lastUpdatedEl.textContent = "Updated " + new Date().toLocaleTimeString();
    } catch (err) {
      showNotice(err.message, true);
    }
  }

  tabLogin.addEventListener("click", function () { setAuthMode("login"); });
  tabRegister.addEventListener("click", function () { setAuthMode("register"); });

  authForm.addEventListener("submit", async function (ev) {
    ev.preventDefault();
    showAuthError("");
    authSubmit.disabled = true;

    const payload = {
      email: authEmail.value.trim(),
      password: authPassword.value
    };
    let endpoint = "/api/v1/auth/login";
    if (authMode === "register") {
      endpoint = "/api/v1/auth/register";
      const slug = authSlug.value.trim().toLowerCase();
      if (slug) {
        payload.status_slug = slug;
      }
    }

    try {
      const res = await apiFetch(endpoint, { method: "POST", body: payload });
      setToken(res.token);
      authPassword.value = "";
      showDashboardView(res.user);
    } catch (err) {
      showAuthError(err.message);
    } finally {
      authSubmit.disabled = false;
    }
  });

  createForm.addEventListener("submit", async function (ev) {
    ev.preventDefault();
    showNotice("", false);
    createBtn.disabled = true;

    const webhookVal = document.getElementById("m-webhook").value.trim();
    const payload = {
      name: document.getElementById("m-name").value.trim(),
      url: document.getElementById("m-url").value.trim(),
      interval_sec: Number(document.getElementById("m-interval").value),
      timeout_ms: Number(document.getElementById("m-timeout").value),
      expected_status: Number(document.getElementById("m-expected").value),
      failure_threshold: Number(document.getElementById("m-threshold").value),
      is_public: document.getElementById("m-public").checked
    };
    if (webhookVal) {
      payload.webhook_url = webhookVal;
    }

    try {
      await apiFetch("/api/v1/monitors", { method: "POST", body: payload });
      createForm.reset();
      document.getElementById("m-interval").value = "60";
      document.getElementById("m-timeout").value = "5000";
      document.getElementById("m-expected").value = "200";
      document.getElementById("m-threshold").value = "2";
      document.getElementById("m-public").checked = true;
      showNotice("Monitor created. First check will run shortly.", false);
      await loadMonitors();
    } catch (err) {
      showNotice(err.message, true);
    } finally {
      createBtn.disabled = false;
    }
  });

  refreshBtn.addEventListener("click", loadMonitors);
  logoutBtn.addEventListener("click", signOut);

  async function bootstrap() {
    if (!getToken()) {
      showAuthView();
      return;
    }
    try {
      const user = await apiFetch("/api/v1/auth/me");
      showDashboardView(user);
    } catch (_) {
      signOut();
    }
  }

  bootstrap();
})();

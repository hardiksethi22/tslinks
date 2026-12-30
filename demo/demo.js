(() => {
  "use strict";

  const STORAGE_KEY = "tslinks_demo_v1";
  const SLUG_RE = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;
  const SHORT_SEGMENT_RE = /^[a-z0-9_-]+$/;

  function createSeedState() {
    return {
      version: 1,
      activeNamespace: "homelab",
      nextId: 20,
      namespaces: [
        {
          slug: "homelab",
          display_name: "Homelab",
          description: "Shared infrastructure dashboards, storage, and local services",
          read_policy: "tailnet",
          edit_policy: "allowlist",
          owner_login: "alice@example.com",
          allowlist: ["alice@example.com", "bob@example.com", "tag:homelab"],
          show_health_dots: true,
          status: { state: "running", ips: ["100.64.0.10"] },
          links: [
            {
              id: 1,
              short_path: "grafana",
              target_url: "http://100.64.0.11:3000",
              title: "Grafana Dashboards",
              description: "Cluster metrics, panels, and alerting rules",
              tags: ["monitoring", "ops"],
              mode: "redirect",
              allow_path_append: false,
              click_count: 42,
              owner: "alice@example.com",
            },
            {
              id: 2,
              short_path: "prom",
              target_url: "http://100.64.0.12:9090",
              title: "Prometheus",
              description: "Time-series scraper and target health",
              tags: ["monitoring"],
              mode: "redirect",
              allow_path_append: false,
              click_count: 18,
              owner: "alice@example.com",
            },
            {
              id: 3,
              short_path: "nas",
              target_url: "http://100.64.0.20:5000",
              title: "NAS Storage",
              description: "Backups, snapshots, and SMB shares",
              tags: ["storage", "infra"],
              mode: "redirect",
              allow_path_append: true,
              click_count: 31,
              owner: "alice@example.com",
            },
            {
              id: 4,
              short_path: "pve",
              target_url: "http://100.64.0.21:8006",
              title: "Proxmox Cluster",
              description: "VM and container hypervisor console",
              tags: ["infra", "ops"],
              mode: "redirect",
              allow_path_append: false,
              click_count: 27,
              owner: "bob@example.com",
            },
            {
              id: 5,
              short_path: "git",
              target_url: "http://100.64.0.30:3000",
              title: "Git Server",
              description: "Self-hosted repositories and CI runners",
              tags: ["dev"],
              mode: "redirect",
              allow_path_append: true,
              click_count: 56,
              owner: "bob@example.com",
            },
            {
              id: 6,
              short_path: "dns",
              target_url: "http://100.64.0.40:8080",
              title: "Local DNS",
              description: "Internal rewrites and query filtering",
              tags: ["network", "infra"],
              mode: "redirect",
              allow_path_append: false,
              click_count: 19,
              owner: "alice@example.com",
            },
            {
              id: 7,
              short_path: "status",
              target_url: "http://100.64.0.50:3001",
              title: "Uptime Monitor",
              description: "Simulated unreachable probe and proxy mode example",
              tags: ["monitoring", "ops"],
              mode: "proxy",
              allow_path_append: false,
              click_count: 11,
              owner: "alice@example.com",
            },
            {
              id: 8,
              short_path: "docs",
              target_url: "http://100.64.0.60:8000",
              title: "Runbooks & Wiki",
              description: "Architecture notes and recovery playbooks",
              tags: ["docs", "ops"],
              mode: "redirect",
              allow_path_append: true,
              click_count: 24,
              owner: "bob@example.com",
            },
          ],
          health: {
            "http://100.64.0.11:3000": { status: "up", code: 200, latency_ms: 14 },
            "http://100.64.0.12:9090": { status: "up", code: 200, latency_ms: 9 },
            "http://100.64.0.20:5000": { status: "up", code: 200, latency_ms: 11 },
            "http://100.64.0.21:8006": { status: "up", code: 200, latency_ms: 16 },
            "http://100.64.0.30:3000": { status: "up", code: 200, latency_ms: 7 },
            "http://100.64.0.40:8080": { status: "up", code: 200, latency_ms: 6 },
            "http://100.64.0.50:3001": { status: "down", code: 502, error: "bad gateway (simulated)" },
            "http://100.64.0.60:8000": { status: "unknown" },
          },
        },
        {
          slug: "personal",
          display_name: "Personal",
          description: "Private bookmarks, reading notes, and home tools",
          read_policy: "owner_only",
          edit_policy: "owner_only",
          owner_login: "alice@example.com",
          allowlist: ["alice@example.com"],
          show_health_dots: false,
          status: { state: "running", ips: ["100.64.0.15"] },
          links: [
            {
              id: 9,
              short_path: "notes",
              target_url: "http://100.64.0.70:8090",
              title: "Notes Vault",
              description: "Daily scratchpad and checklists",
              tags: ["writing", "daily"],
              mode: "redirect",
              allow_path_append: true,
              click_count: 38,
              owner: "alice@example.com",
            },
            {
              id: 10,
              short_path: "photos",
              target_url: "http://100.64.0.71:2283",
              title: "Photo Library",
              description: "Albums and automated phone backups",
              tags: ["media"],
              mode: "redirect",
              allow_path_append: false,
              click_count: 22,
              owner: "alice@example.com",
            },
            {
              id: 11,
              short_path: "media",
              target_url: "http://100.64.0.72:8096",
              title: "Media Server",
              description: "Movies, shows, and music library",
              tags: ["media", "home"],
              mode: "redirect",
              allow_path_append: false,
              click_count: 29,
              owner: "alice@example.com",
            },
            {
              id: 12,
              short_path: "recipes",
              target_url: "http://100.64.0.73:9000",
              title: "Recipe Box",
              description: "Weekly meal planner and grocery list",
              tags: ["home"],
              mode: "redirect",
              allow_path_append: false,
              click_count: 14,
              owner: "alice@example.com",
            },
            {
              id: 13,
              short_path: "home",
              target_url: "http://100.64.0.74:8123",
              title: "Home Automation",
              description: "Lights, sensors, and climate scenes",
              tags: ["home", "iot"],
              mode: "redirect",
              allow_path_append: false,
              click_count: 47,
              owner: "alice@example.com",
            },
            {
              id: 14,
              short_path: "budget",
              target_url: "http://100.64.0.75:5006",
              title: "Budget Tracker",
              description: "Monthly categories and recurring bills",
              tags: ["finance", "daily"],
              mode: "redirect",
              allow_path_append: false,
              click_count: 16,
              owner: "alice@example.com",
            },
          ],
          health: {
            "http://100.64.0.70:8090": { status: "up", code: 200, latency_ms: 8 },
            "http://100.64.0.71:2283": { status: "up", code: 200, latency_ms: 19 },
            "http://100.64.0.72:8096": { status: "up", code: 200, latency_ms: 12 },
            "http://100.64.0.73:9000": { status: "unknown" },
            "http://100.64.0.74:8123": { status: "up", code: 200, latency_ms: 5 },
            "http://100.64.0.75:5006": { status: "up", code: 200, latency_ms: 10 },
          },
        },
      ],
    };
  }

  function isValidPersistedState(data) {
    if (!data || typeof data !== "object") return false;
    if (data.version !== 1) return false;
    if (!Array.isArray(data.namespaces) || data.namespaces.length === 0) return false;
    return data.namespaces.every(
      (ns) => ns && typeof ns.slug === "string" && SLUG_RE.test(ns.slug) && Array.isArray(ns.links)
    );
  }

  function loadState() {
    try {
      const raw = window.localStorage.getItem(STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (isValidPersistedState(parsed)) {
          if (!parsed.namespaces.some((ns) => ns.slug === parsed.activeNamespace)) {
            parsed.activeNamespace = parsed.namespaces[0].slug;
          }
          return parsed;
        }
      }
    } catch {
      // Ignore unavailable or corrupted localStorage.
    }
    return createSeedState();
  }

  function saveState() {
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
    } catch {
      // Ignore storage quota or privacy-mode errors.
    }
  }

  let state = loadState();
  let activeView = "dashboard";
  let activeTag = "";
  let query = "";
  let exportFormat = "json";

  // Elements
  const nsSwitcherEl = document.getElementById("ns-switcher");
  const tabDashboardBtn = document.getElementById("tab-dashboard");
  const tabAdminBtn = document.getElementById("tab-admin");
  const viewDashboardEl = document.getElementById("view-dashboard");
  const viewAdminEl = document.getElementById("view-admin");
  const ioBtn = document.getElementById("btn-import-export");
  const addLinkBtn = document.getElementById("btn-add-link");
  const newNsBtn = document.getElementById("btn-new-ns");
  const resetDemoBtn = document.getElementById("btn-reset-demo");
  const footerKeysEl = document.getElementById("footer-keys");

  const searchInput = document.getElementById("search-input");
  const tagChipsEl = document.getElementById("tag-chips");
  const linksEl = document.getElementById("links-container");
  const resultCountEl = document.getElementById("result-count");
  const resultLabelEl = document.getElementById("result-label");
  const namespacesListEl = document.getElementById("namespaces-list");
  const toastEl = document.getElementById("toast");

  const linkDialog = document.getElementById("link-dialog");
  const linkForm = document.getElementById("link-form");
  const linkDialogTitle = document.getElementById("link-dialog-title");
  const linkPrefixEl = document.getElementById("link-prefix");
  const linkIdInput = document.getElementById("link-id");
  const linkShortInput = document.getElementById("link-short");
  const linkTargetInput = document.getElementById("link-target");
  const linkTitleInput = document.getElementById("link-title");
  const linkTagsInput = document.getElementById("link-tags");
  const linkDescInput = document.getElementById("link-desc");
  const linkModeInput = document.getElementById("link-mode");
  const linkAppendInput = document.getElementById("link-append");
  const proxyWarningEl = document.getElementById("proxy-warning");
  const linkErrorEl = document.getElementById("link-error");
  const deleteLinkBtn = document.getElementById("btn-delete-link");

  const ioDialog = document.getElementById("io-dialog");
  const exportHeadingEl = document.getElementById("export-heading");
  const exportFmtJsonBtn = document.getElementById("export-fmt-json");
  const exportFmtJsonlBtn = document.getElementById("export-fmt-jsonl");
  const exportPreviewEl = document.getElementById("export-preview");
  const copyExportBtn = document.getElementById("btn-copy-export");
  const downloadExportBtn = document.getElementById("btn-download-export");
  const importFileInput = document.getElementById("import-file");
  const importTextInput = document.getElementById("import-text");
  const importResultEl = document.getElementById("import-result");
  const runImportBtn = document.getElementById("btn-run-import");

  const nsDialog = document.getElementById("ns-dialog");
  const nsForm = document.getElementById("ns-form");
  const nsDialogTitle = document.getElementById("ns-dialog-title");
  const nsEditingSlug = document.getElementById("ns-editing-slug");
  const nsSlugInput = document.getElementById("ns-slug");
  const nsDisplayInput = document.getElementById("ns-display-name");
  const nsDescInput = document.getElementById("ns-desc");
  const nsReadInput = document.getElementById("ns-read-policy");
  const nsEditInput = document.getElementById("ns-edit-policy");
  const nsOwnerInput = document.getElementById("ns-owner");
  const nsAllowInput = document.getElementById("ns-allowlist");
  const nsHealthInput = document.getElementById("ns-health-dots");
  const nsErrorEl = document.getElementById("ns-error");
  const deleteNsBtn = document.getElementById("btn-delete-ns");

  function currentNamespace() {
    let ns = state.namespaces.find((item) => item.slug === state.activeNamespace);
    if (!ns) {
      ns = state.namespaces[0];
      state.activeNamespace = ns.slug;
    }
    return ns;
  }

  let toastTimer = null;
  let toastHideTimer = null;
  function showToast(msg) {
    if (!toastEl) return;
    toastEl.textContent = msg;
    toastEl.hidden = false;
    clearTimeout(toastHideTimer);
    requestAnimationFrame(() => toastEl.classList.add("show"));
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toastEl.classList.remove("show");
      toastHideTimer = setTimeout(() => {
        toastEl.hidden = true;
      }, 190);
    }, 2800);
  }

  function showFormError(el, msg) {
    el.textContent = msg;
    el.hidden = !msg;
  }

  function validateTargetURL(raw) {
    const trimmed = String(raw || "").trim();
    if (!trimmed) {
      return { ok: false, error: "Destination URL is required." };
    }
    let parsed;
    try {
      parsed = new URL(trimmed);
    } catch {
      return { ok: false, error: "Enter a valid URL starting with http:// or https://." };
    }
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
      return { ok: false, error: "Only http:// and https:// URLs are allowed." };
    }
    if (!parsed.hostname) {
      return { ok: false, error: "Destination URL must include a hostname." };
    }
    return { ok: true, url: parsed.toString() };
  }

  function validateShortPath(raw) {
    const cleaned = String(raw || "").trim().replace(/^\/+/, "").replace(/\/+$/, "").toLowerCase();
    if (!cleaned) {
      return { ok: false, error: "Short path is required." };
    }
    const parts = cleaned.split("/");
    for (const part of parts) {
      if (!part || !SHORT_SEGMENT_RE.test(part)) {
        return {
          ok: false,
          error: "Use lowercase letters, numbers, hyphens, underscores, or single slashes.",
        };
      }
    }
    return { ok: true, value: cleaned };
  }

  function svgIcon(pathD) {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("width", "14");
    svg.setAttribute("height", "14");
    svg.setAttribute("fill", "none");
    svg.setAttribute("stroke", "currentColor");
    svg.setAttribute("stroke-width", "1.9");
    svg.setAttribute("stroke-linecap", "round");
    svg.setAttribute("stroke-linejoin", "round");
    svg.setAttribute("aria-hidden", "true");
    for (const d of pathD) {
      const p = document.createElementNS("http://www.w3.org/2000/svg", "path");
      p.setAttribute("d", d);
      svg.appendChild(p);
    }
    return svg;
  }

  function filteredLinks() {
    const ns = currentNamespace();
    const q = query.trim().toLowerCase();
    const tag = activeTag.toLowerCase();
    return ns.links.filter((l) => {
      if (tag && !(l.tags || []).some((t) => t.toLowerCase() === tag)) {
        return false;
      }
      if (!q) return true;
      return (
        l.short_path.toLowerCase().includes(q) ||
        l.target_url.toLowerCase().includes(q) ||
        (l.title || "").toLowerCase().includes(q) ||
        (l.description || "").toLowerCase().includes(q) ||
        (l.tags || []).some((t) => t.toLowerCase().includes(q))
      );
    });
  }

  function previewLink(link) {
    const ns = currentNamespace();
    link.click_count = (link.click_count || 0) + 1;
    saveState();
    renderLinks();
    const modeNote = link.mode === "proxy" ? "proxy relay" : "302 redirect";
    showToast(`Preview: http://${ns.slug}/${link.short_path} -> ${link.target_url} (${modeNote})`);
  }

  function renderNamespaceSwitcher() {
    nsSwitcherEl.textContent = "";
    for (const ns of state.namespaces) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "ns-tab" + (ns.slug === state.activeNamespace ? " active" : "");
      btn.textContent = ns.slug;
      btn.title = ns.display_name || ns.slug;
      btn.setAttribute("aria-pressed", ns.slug === state.activeNamespace ? "true" : "false");
      btn.addEventListener("click", () => {
        if (state.activeNamespace === ns.slug && activeView === "dashboard") return;
        state.activeNamespace = ns.slug;
        activeTag = "";
        query = "";
        searchInput.value = "";
        saveState();
        setView("dashboard");
        renderAll();
      });
      nsSwitcherEl.appendChild(btn);
    }
  }

  function renderTags() {
    const ns = currentNamespace();
    const counts = new Map();
    for (const l of ns.links) {
      for (const t of l.tags || []) {
        const key = String(t).toLowerCase();
        counts.set(key, (counts.get(key) || 0) + 1);
      }
    }
    tagChipsEl.textContent = "";
    if (counts.size === 0) return;

    const sorted = Array.from(counts.keys()).sort();
    const makeChip = (label, value) => {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "tag-chip" + (activeTag === value ? " active" : "");
      btn.textContent = label;
      btn.setAttribute("aria-pressed", activeTag === value ? "true" : "false");
      btn.addEventListener("click", () => {
        activeTag = activeTag === value ? "" : value;
        renderTags();
        renderLinks();
      });
      return btn;
    };

    tagChipsEl.appendChild(makeChip("All", ""));
    for (const t of sorted) {
      tagChipsEl.appendChild(makeChip(t, t));
    }
  }

  function renderLinks() {
    const ns = currentNamespace();
    const items = filteredLinks();
    resultCountEl.textContent = String(items.length);
    resultLabelEl.textContent = items.length === 1 ? "link" : "links";
    linksEl.textContent = "";

    if (items.length === 0) {
      const empty = document.createElement("div");
      empty.className = "empty-state";
      const h2 = document.createElement("h2");
      const p = document.createElement("p");
      if (ns.links.length === 0) {
        h2.textContent = "No short links yet";
        p.textContent = "Add your first link or import a JSON / JSONL payload.";
      } else {
        h2.textContent = "No matching links";
        p.textContent = "Try a different filter or press Escape to clear search.";
      }
      empty.appendChild(h2);
      empty.appendChild(p);
      linksEl.appendChild(empty);
      return;
    }

    const highlightTop = query.trim() !== "" && document.activeElement === searchInput;

    items.forEach((link, idx) => {
      const row = document.createElement("div");
      row.className = "link-row" + (highlightTop && idx === 0 ? " top-match" : "");

      const slugCol = document.createElement("div");
      slugCol.className = "link-slug-col";

      if (ns.show_health_dots) {
        const res = (ns.health && ns.health[link.target_url]) || null;
        const status = res ? res.status : "unknown";
        const dot = document.createElement("span");
        dot.className = "health-dot " + status;
        dot.title = res
          ? status === "up"
            ? `Simulated probe: reachable (${res.code}, ${res.latency_ms}ms)`
            : status === "down"
              ? `Simulated probe: unreachable (${res.code || res.error || "error"})`
              : "Simulated probe: pending"
          : "Simulated probe: pending";
        slugCol.appendChild(dot);
      }

      const a = document.createElement("a");
      a.className = "slug-link";
      a.href = "#preview-" + encodeURIComponent(ns.slug + "-" + link.short_path);
      a.textContent = link.short_path + (link.allow_path_append ? "/*" : "");
      a.title = `Preview http://${ns.slug}/${link.short_path} -> ${link.target_url}`;
      a.addEventListener("click", (e) => {
        e.preventDefault();
        previewLink(link);
      });
      slugCol.appendChild(a);

      if (link.mode === "proxy") {
        const badge = document.createElement("span");
        badge.className = "badge-mode";
        badge.textContent = "proxy";
        badge.title = "Reverse-proxied through tslinks";
        slugCol.appendChild(badge);
      }

      const destCol = document.createElement("div");
      destCol.className = "link-dest-col";

      const titleLine = document.createElement("div");
      titleLine.className = "link-title-line";
      const titleEl = document.createElement("span");
      titleEl.className = "link-title";
      titleEl.textContent = link.title || link.short_path;
      titleLine.appendChild(titleEl);

      if (Array.isArray(link.tags) && link.tags.length > 0) {
        const tagsInline = document.createElement("div");
        tagsInline.className = "link-tags-inline";
        for (const t of link.tags.slice(0, 3)) {
          const pill = document.createElement("span");
          pill.className = "row-tag";
          pill.textContent = t;
          tagsInline.appendChild(pill);
        }
        titleLine.appendChild(tagsInline);
      }

      const urlEl = document.createElement("span");
      urlEl.className = "link-url";
      urlEl.textContent = link.description
        ? `${link.target_url} — ${link.description}`
        : link.target_url;
      urlEl.title = link.target_url;

      destCol.appendChild(titleLine);
      destCol.appendChild(urlEl);

      const clicks = document.createElement("span");
      clicks.className = "link-clicks";
      clicks.textContent = String(link.click_count || 0);
      clicks.title = `${link.click_count || 0} preview clicks`;

      const actions = document.createElement("div");
      actions.className = "link-actions";

      const copyBtn = document.createElement("button");
      copyBtn.type = "button";
      copyBtn.className = "row-action";
      copyBtn.title = "Copy simulated short URL";
      copyBtn.setAttribute("aria-label", `Copy short URL for ${link.short_path}`);
      copyBtn.appendChild(svgIcon([
        "M9 9h10a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H9a2 2 0 0 1-2-2V11a2 2 0 0 1 2-2Z",
        "M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1",
      ]));
      copyBtn.addEventListener("click", async () => {
        const shortURL = `http://${ns.slug}/${link.short_path}`;
        try {
          await navigator.clipboard.writeText(shortURL);
          showToast(`Copied ${shortURL}`);
        } catch {
          showToast(shortURL);
        }
      });
      actions.appendChild(copyBtn);

      const editBtn = document.createElement("button");
      editBtn.type = "button";
      editBtn.className = "row-action";
      editBtn.title = "Edit link";
      editBtn.setAttribute("aria-label", `Edit ${link.short_path}`);
      editBtn.appendChild(svgIcon([
        "M12 20h9",
        "M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4 12.5-12.5Z",
      ]));
      editBtn.addEventListener("click", () => openLinkDialog(link));
      actions.appendChild(editBtn);

      row.appendChild(slugCol);
      row.appendChild(destCol);
      row.appendChild(clicks);
      row.appendChild(actions);
      linksEl.appendChild(row);
    });
  }

  function renderNamespaces() {
    namespacesListEl.textContent = "";
    for (const ns of state.namespaces) {
      const st = ns.status || { state: "needs_login", ips: [] };
      const card = document.createElement("article");
      card.className = "ns-card";

      const head = document.createElement("div");
      head.className = "ns-card-head";

      const titleGroup = document.createElement("div");
      titleGroup.className = "ns-title-group";

      const slugEl = document.createElement("span");
      slugEl.className = "ns-card-slug";
      slugEl.textContent = ns.slug;
      titleGroup.appendChild(slugEl);

      if (ns.display_name && ns.display_name !== ns.slug) {
        const nameEl = document.createElement("span");
        nameEl.className = "ns-card-name";
        nameEl.textContent = ns.display_name;
        titleGroup.appendChild(nameEl);
      }

      const badge = document.createElement("span");
      badge.className = "state-badge " + st.state;
      badge.textContent = st.state;
      titleGroup.appendChild(badge);

      head.appendChild(titleGroup);

      const cardActions = document.createElement("div");
      cardActions.className = "ns-card-actions";

      const openBtn = document.createElement("button");
      openBtn.type = "button";
      openBtn.className = "btn btn-ghost btn-sm";
      openBtn.textContent = "Open links";
      openBtn.addEventListener("click", () => {
        state.activeNamespace = ns.slug;
        activeTag = "";
        query = "";
        searchInput.value = "";
        saveState();
        setView("dashboard");
        renderAll();
      });
      cardActions.appendChild(openBtn);

      const editBtn = document.createElement("button");
      editBtn.type = "button";
      editBtn.className = "btn btn-secondary btn-sm";
      editBtn.textContent = "Settings";
      editBtn.addEventListener("click", () => openNsDialog(ns));
      cardActions.appendChild(editBtn);

      head.appendChild(cardActions);
      card.appendChild(head);

      if (ns.description) {
        const desc = document.createElement("p");
        desc.className = "ns-card-desc";
        desc.textContent = ns.description;
        card.appendChild(desc);
      }

      if (st.state === "needs_login") {
        const box = document.createElement("div");
        box.className = "login-url-box";
        const msg = document.createElement("span");
        msg.textContent = "Simulated tsnet node waiting for Tailscale OAuth or interactive login (no real node created in browser demo).";
        box.appendChild(msg);
        card.appendChild(box);
      }

      const meta = document.createElement("div");
      meta.className = "ns-meta-grid";
      const addMeta = (k, v) => {
        const span = document.createElement("span");
        const strong = document.createElement("strong");
        strong.textContent = k + ": ";
        span.appendChild(strong);
        span.appendChild(document.createTextNode(v));
        meta.appendChild(span);
      };
      addMeta("Links", String(ns.links.length));
      addMeta("Read", ns.read_policy);
      addMeta("Edit", ns.edit_policy);
      addMeta("Owner", ns.owner_login || "unassigned");
      if (Array.isArray(ns.allowlist) && ns.allowlist.length > 0) {
        addMeta("Allowlist", ns.allowlist.join(", "));
      }
      addMeta("Health dots", ns.show_health_dots ? "on" : "off");
      if (Array.isArray(st.ips) && st.ips.length > 0) {
        addMeta("Simulated IP", st.ips.join(", "));
      }
      card.appendChild(meta);

      namespacesListEl.appendChild(card);
    }
  }

  function renderFooterKeys() {
    footerKeysEl.textContent = "";
    if (activeView === "admin") {
      footerKeysEl.textContent = "Simulated tsnet namespaces — policies persist in localStorage";
      return;
    }
    const items = [
      ["/", " search · "],
      ["Enter", " preview top match · "],
      ["n", " add · "],
      ["Esc", " clear"],
    ];
    for (const [key, label] of items) {
      const kbd = document.createElement("kbd");
      kbd.textContent = key;
      footerKeysEl.appendChild(kbd);
      footerKeysEl.appendChild(document.createTextNode(label));
    }
  }

  function setView(view) {
    activeView = view === "admin" ? "admin" : "dashboard";
    const isDash = activeView === "dashboard";
    viewDashboardEl.hidden = !isDash;
    viewAdminEl.hidden = isDash;
    tabDashboardBtn.classList.toggle("active", isDash);
    tabDashboardBtn.setAttribute("aria-selected", isDash ? "true" : "false");
    tabAdminBtn.classList.toggle("active", !isDash);
    tabAdminBtn.setAttribute("aria-selected", !isDash ? "true" : "false");
    ioBtn.hidden = !isDash;
    addLinkBtn.hidden = !isDash;
    newNsBtn.hidden = isDash;
    renderFooterKeys();
  }

  function renderAll() {
    const ns = currentNamespace();
    linkPrefixEl.textContent = ns.slug + "/";
    renderNamespaceSwitcher();
    renderTags();
    renderLinks();
    renderNamespaces();
    renderFooterKeys();
  }

  function updateProxyWarning() {
    proxyWarningEl.hidden = linkModeInput.value !== "proxy";
  }

  function openLinkDialog(link) {
    const ns = currentNamespace();
    linkPrefixEl.textContent = ns.slug + "/";
    showFormError(linkErrorEl, "");
    if (link) {
      linkDialogTitle.textContent = "Edit link";
      linkIdInput.value = String(link.id);
      linkShortInput.value = link.short_path;
      linkTargetInput.value = link.target_url;
      linkTitleInput.value = link.title || "";
      linkTagsInput.value = (link.tags || []).join(", ");
      linkDescInput.value = link.description || "";
      linkModeInput.value = link.mode || "redirect";
      linkAppendInput.checked = Boolean(link.allow_path_append);
      deleteLinkBtn.hidden = false;
    } else {
      linkDialogTitle.textContent = "Add link";
      linkIdInput.value = "";
      linkShortInput.value = query.trim().replace(/^\/+/, "");
      linkTargetInput.value = "";
      linkTitleInput.value = "";
      linkTagsInput.value = activeTag || "";
      linkDescInput.value = "";
      linkModeInput.value = "redirect";
      linkAppendInput.checked = false;
      deleteLinkBtn.hidden = true;
    }
    updateProxyWarning();
    linkDialog.showModal();
    if (link) {
      linkTargetInput.focus();
    } else {
      linkShortInput.focus();
    }
  }

  function openNsDialog(ns) {
    showFormError(nsErrorEl, "");
    if (ns) {
      nsDialogTitle.textContent = `Edit ${ns.slug}`;
      nsEditingSlug.value = ns.slug;
      nsSlugInput.value = ns.slug;
      nsSlugInput.disabled = true;
      nsDisplayInput.value = ns.display_name || "";
      nsDescInput.value = ns.description || "";
      nsReadInput.value = ns.read_policy || "tailnet";
      nsEditInput.value = ns.edit_policy || "owner_only";
      nsOwnerInput.value = ns.owner_login || "";
      nsAllowInput.value = (ns.allowlist || []).join(", ");
      nsHealthInput.checked = Boolean(ns.show_health_dots);
      deleteNsBtn.hidden = state.namespaces.length <= 1;
    } else {
      nsDialogTitle.textContent = "New namespace";
      nsEditingSlug.value = "";
      nsSlugInput.value = "";
      nsSlugInput.disabled = false;
      nsDisplayInput.value = "";
      nsDescInput.value = "";
      nsReadInput.value = "tailnet";
      nsEditInput.value = "owner_only";
      nsOwnerInput.value = "alice@example.com";
      nsAllowInput.value = "";
      nsHealthInput.checked = true;
      deleteNsBtn.hidden = true;
    }
    nsDialog.showModal();
    if (ns) {
      nsDisplayInput.focus();
    } else {
      nsSlugInput.focus();
    }
  }

  function buildExportPayload(format) {
    const ns = currentNamespace();
    if (format === "jsonl") {
      return ns.links
        .map((l) =>
          JSON.stringify({
            Short: l.short_path,
            Long: l.target_url,
            Owner: l.owner || ns.owner_login || "alice@example.com",
          })
        )
        .join("\n");
    }
    return JSON.stringify(
      {
        namespace: ns.slug,
        links: ns.links.map((l) => ({
          short_path: l.short_path,
          target_url: l.target_url,
          title: l.title || "",
          description: l.description || "",
          tags: Array.isArray(l.tags) ? l.tags : [],
          mode: l.mode || "redirect",
          allow_path_append: Boolean(l.allow_path_append),
          click_count: l.click_count || 0,
        })),
      },
      null,
      2
    );
  }

  function updateExportPreview() {
    const ns = currentNamespace();
    exportHeadingEl.textContent = `Export ${ns.slug}`;
    exportFmtJsonBtn.classList.toggle("active", exportFormat === "json");
    exportFmtJsonBtn.setAttribute("aria-pressed", exportFormat === "json" ? "true" : "false");
    exportFmtJsonlBtn.classList.toggle("active", exportFormat === "jsonl");
    exportFmtJsonlBtn.setAttribute("aria-pressed", exportFormat === "jsonl" ? "true" : "false");
    exportPreviewEl.value = buildExportPayload(exportFormat);
  }

  function parseImportPayload(raw) {
    const trimmed = raw.trim();
    if (!trimmed) return { ok: false, error: "Paste JSON/JSONL or choose a file first." };

    let records;
    try {
      const parsed = JSON.parse(trimmed);
      if (Array.isArray(parsed)) {
        records = parsed;
      } else if (parsed && typeof parsed === "object" && Array.isArray(parsed.links)) {
        records = parsed.links;
      } else if (parsed && typeof parsed === "object") {
        records = [parsed];
      } else {
        return { ok: false, error: "JSON payload must be an object, array, or {\"links\":[...]}." };
      }
    } catch {
      records = [];
      const lines = trimmed.split(/\r?\n/);
      for (let i = 0; i < lines.length; i++) {
        const line = lines[i].trim();
        if (!line) continue;
        try {
          records.push(JSON.parse(line));
        } catch {
          return { ok: false, error: `Invalid JSON on line ${i + 1}.` };
        }
      }
    }
    return { ok: true, records };
  }

  function nextSimulatedIP() {
    const used = new Set();
    for (const ns of state.namespaces) {
      for (const ip of (ns.status && ns.status.ips) || []) {
        const m = /^100\.64\.0\.(\d+)$/.exec(ip);
        if (m) used.add(Number(m[1]));
      }
    }
    for (let octet = 100; octet <= 250; octet++) {
      if (!used.has(octet)) return `100.64.0.${octet}`;
    }
    return "100.64.1.10";
  }

  // Event bindings
  tabDashboardBtn.addEventListener("click", () => setView("dashboard"));
  tabAdminBtn.addEventListener("click", () => setView("admin"));

  resetDemoBtn.addEventListener("click", () => {
    state = createSeedState();
    activeTag = "";
    query = "";
    searchInput.value = "";
    saveState();
    setView("dashboard");
    renderAll();
    showToast("Demo data reset to defaults");
  });

  searchInput.addEventListener("input", () => {
    query = searchInput.value;
    renderLinks();
  });
  searchInput.addEventListener("focus", renderLinks);
  searchInput.addEventListener("blur", renderLinks);
  searchInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      const items = filteredLinks();
      if (items.length > 0) {
        e.preventDefault();
        previewLink(items[0]);
      }
    } else if (e.key === "Escape") {
      if (searchInput.value !== "") {
        e.preventDefault();
        searchInput.value = "";
        query = "";
        renderLinks();
      } else {
        searchInput.blur();
      }
    }
  });

  document.addEventListener("keydown", (e) => {
    const tag = e.target && e.target.tagName;
    const inInput =
      tag === "INPUT" ||
      tag === "TEXTAREA" ||
      tag === "SELECT" ||
      Boolean(e.target && e.target.isContentEditable);
    const anyDialogOpen = linkDialog.open || ioDialog.open || nsDialog.open;
    if (anyDialogOpen || activeView !== "dashboard") return;

    if (e.key === "/" && !inInput && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      searchInput.focus();
      searchInput.select();
    } else if (e.key === "n" && !inInput && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      openLinkDialog(null);
    } else if (e.key === "Escape" && (query || activeTag)) {
      query = "";
      activeTag = "";
      searchInput.value = "";
      renderTags();
      renderLinks();
    }
  });

  addLinkBtn.addEventListener("click", () => openLinkDialog(null));
  newNsBtn.addEventListener("click", () => openNsDialog(null));

  ioBtn.addEventListener("click", () => {
    importResultEl.hidden = true;
    importResultEl.textContent = "";
    updateExportPreview();
    ioDialog.showModal();
  });

  exportFmtJsonBtn.addEventListener("click", () => {
    exportFormat = "json";
    updateExportPreview();
  });
  exportFmtJsonlBtn.addEventListener("click", () => {
    exportFormat = "jsonl";
    updateExportPreview();
  });

  copyExportBtn.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(exportPreviewEl.value);
      showToast(`Copied ${exportFormat.toUpperCase()} export preview`);
    } catch {
      exportPreviewEl.select();
      showToast("Select and copy the preview text");
    }
  });

  downloadExportBtn.addEventListener("click", () => {
    const ns = currentNamespace();
    const ext = exportFormat === "jsonl" ? "jsonl" : "json";
    const mime = exportFormat === "jsonl" ? "application/x-ndjson" : "application/json";
    const blob = new Blob([exportPreviewEl.value], { type: mime });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `tslinks-${ns.slug}-demo.${ext}`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
    showToast(`Downloaded tslinks-${ns.slug}-demo.${ext}`);
  });

  document.querySelectorAll("[data-close]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const dlg = document.getElementById(btn.getAttribute("data-close"));
      if (dlg) dlg.close();
    });
  });

  [linkDialog, ioDialog, nsDialog].forEach((dlg) => {
    dlg.addEventListener("click", (e) => {
      if (e.target === dlg) dlg.close();
    });
  });

  linkModeInput.addEventListener("change", updateProxyWarning);

  linkForm.addEventListener("submit", (e) => {
    e.preventDefault();
    showFormError(linkErrorEl, "");
    const ns = currentNamespace();
    const editingId = Number(linkIdInput.value.trim()) || 0;

    const shortRes = validateShortPath(linkShortInput.value);
    if (!shortRes.ok) {
      showFormError(linkErrorEl, shortRes.error);
      return;
    }

    const urlRes = validateTargetURL(linkTargetInput.value);
    if (!urlRes.ok) {
      showFormError(linkErrorEl, urlRes.error);
      return;
    }

    const duplicate = ns.links.find(
      (l) => l.short_path === shortRes.value && l.id !== editingId
    );
    if (duplicate) {
      showFormError(linkErrorEl, `/${shortRes.value} already exists in ${ns.slug}.`);
      return;
    }

    const tags = linkTagsInput.value
      .split(",")
      .map((t) => t.trim().toLowerCase())
      .filter(Boolean);
    const mode = linkModeInput.value === "proxy" ? "proxy" : "redirect";

    if (editingId) {
      const existing = ns.links.find((l) => l.id === editingId);
      if (!existing) {
        showFormError(linkErrorEl, "Link could not be found.");
        return;
      }
      existing.short_path = shortRes.value;
      existing.target_url = urlRes.url;
      existing.title = linkTitleInput.value.trim();
      existing.description = linkDescInput.value.trim();
      existing.tags = tags;
      existing.mode = mode;
      existing.allow_path_append = linkAppendInput.checked;
      showToast(`Updated ${shortRes.value}`);
    } else {
      ns.links.push({
        id: state.nextId++,
        short_path: shortRes.value,
        target_url: urlRes.url,
        title: linkTitleInput.value.trim(),
        description: linkDescInput.value.trim(),
        tags,
        mode,
        allow_path_append: linkAppendInput.checked,
        click_count: 0,
        owner: ns.owner_login || "alice@example.com",
      });
      showToast(`Created ${shortRes.value}`);
    }

    saveState();
    linkDialog.close();
    renderAll();
  });

  deleteLinkBtn.addEventListener("click", () => {
    const ns = currentNamespace();
    const editingId = Number(linkIdInput.value.trim()) || 0;
    if (!editingId) return;
    ns.links = ns.links.filter((l) => l.id !== editingId);
    saveState();
    linkDialog.close();
    renderAll();
    showToast("Link deleted");
  });

  importFileInput.addEventListener("change", async () => {
    const file = importFileInput.files && importFileInput.files[0];
    if (!file) return;
    importTextInput.value = await file.text();
  });

  runImportBtn.addEventListener("click", () => {
    const parsed = parseImportPayload(importTextInput.value);
    importResultEl.hidden = false;
    if (!parsed.ok) {
      importResultEl.className = "notice notice-error";
      importResultEl.textContent = parsed.error;
      return;
    }

    const ns = currentNamespace();
    let imported = 0;
    let updated = 0;
    let skipped = 0;
    const errors = [];

    parsed.records.forEach((rec, idx) => {
      if (!rec || typeof rec !== "object") {
        skipped++;
        errors.push(`#${idx + 1}: expected object`);
        return;
      }
      const rawShort = rec.short_path ?? rec.Short ?? "";
      const rawTarget = rec.target_url ?? rec.Long ?? "";
      const shortRes = validateShortPath(rawShort);
      if (!shortRes.ok) {
        skipped++;
        errors.push(`${rawShort || "#" + (idx + 1)}: ${shortRes.error}`);
        return;
      }
      const urlRes = validateTargetURL(rawTarget);
      if (!urlRes.ok) {
        skipped++;
        errors.push(`${shortRes.value}: ${urlRes.error}`);
        return;
      }

      const tags = Array.isArray(rec.tags)
        ? rec.tags.map((t) => String(t).trim().toLowerCase()).filter(Boolean)
        : [];
      const mode = rec.mode === "proxy" ? "proxy" : "redirect";
      const existing = ns.links.find((l) => l.short_path === shortRes.value);
      if (existing) {
        existing.target_url = urlRes.url;
        if (typeof rec.title === "string") existing.title = rec.title.trim();
        if (typeof rec.description === "string") existing.description = rec.description.trim();
        if (tags.length > 0) existing.tags = tags;
        existing.mode = mode;
        if (typeof rec.allow_path_append === "boolean") {
          existing.allow_path_append = rec.allow_path_append;
        }
        updated++;
      } else {
        ns.links.push({
          id: state.nextId++,
          short_path: shortRes.value,
          target_url: urlRes.url,
          title: typeof rec.title === "string" ? rec.title.trim() : "",
          description: typeof rec.description === "string" ? rec.description.trim() : "",
          tags,
          mode,
          allow_path_append: Boolean(rec.allow_path_append),
          click_count: 0,
          owner: typeof rec.Owner === "string" && rec.Owner.trim() ? rec.Owner.trim() : "alice@example.com",
        });
        imported++;
      }
    });

    saveState();
    renderAll();
    updateExportPreview();

    const parts = [`Imported ${imported}`, `updated ${updated}`, `skipped ${skipped}`];
    if (errors.length > 0) {
      importResultEl.className = "notice notice-warning";
      importResultEl.textContent = `${parts.join(", ")}. Errors: ${errors.slice(0, 3).join("; ")}`;
    } else {
      importResultEl.className = "notice notice-ok";
      importResultEl.textContent = parts.join(", ") + ".";
    }
  });

  nsForm.addEventListener("submit", (e) => {
    e.preventDefault();
    showFormError(nsErrorEl, "");
    const editingSlug = nsEditingSlug.value.trim();
    const slug = (editingSlug || nsSlugInput.value.trim()).toLowerCase();

    if (!SLUG_RE.test(slug)) {
      showFormError(nsErrorEl, "Slug must be a lowercase RFC-1123 label (a-z, 0-9, hyphens).");
      return;
    }

    const allowlist = nsAllowInput.value
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);

    if (editingSlug) {
      const target = state.namespaces.find((ns) => ns.slug === editingSlug);
      if (!target) {
        showFormError(nsErrorEl, "Namespace not found.");
        return;
      }
      target.display_name = nsDisplayInput.value.trim() || target.slug;
      target.description = nsDescInput.value.trim();
      target.read_policy = nsReadInput.value;
      target.edit_policy = nsEditInput.value;
      target.owner_login = nsOwnerInput.value.trim() || "alice@example.com";
      target.allowlist = allowlist;
      target.show_health_dots = nsHealthInput.checked;
      showToast(`Updated ${editingSlug}`);
    } else {
      if (state.namespaces.some((ns) => ns.slug === slug)) {
        showFormError(nsErrorEl, `Namespace "${slug}" already exists.`);
        return;
      }
      state.namespaces.push({
        slug,
        display_name: nsDisplayInput.value.trim() || slug,
        description: nsDescInput.value.trim(),
        read_policy: nsReadInput.value,
        edit_policy: nsEditInput.value,
        owner_login: nsOwnerInput.value.trim() || "alice@example.com",
        allowlist,
        show_health_dots: nsHealthInput.checked,
        status: { state: "needs_login", ips: [nextSimulatedIP()] },
        links: [],
        health: {},
      });
      showToast(`Created simulated namespace ${slug}`);
    }

    saveState();
    nsDialog.close();
    renderAll();
  });

  deleteNsBtn.addEventListener("click", () => {
    const editingSlug = nsEditingSlug.value.trim();
    if (!editingSlug || state.namespaces.length <= 1) return;
    state.namespaces = state.namespaces.filter((ns) => ns.slug !== editingSlug);
    if (state.activeNamespace === editingSlug) {
      state.activeNamespace = state.namespaces[0].slug;
      activeTag = "";
      query = "";
      searchInput.value = "";
    }
    saveState();
    nsDialog.close();
    renderAll();
    showToast(`Removed ${editingSlug}`);
  });

  renderAll();
})();

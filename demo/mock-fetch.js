(() => {
  "use strict";

  const STORAGE_KEY = "tslinks_demo_v2";
  const SLUG_RE = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;
  const SHORT_SEG_RE = /^[a-z0-9_-]+$/;
  const RESERVED_SLUGS = new Set(["admin", "api", "healthz", "static", "tslinks"]);
  const DEMO_USER = {
    login: "alice@example.com",
    display_name: "Alice (demo admin)",
    node_name: "demo.example.ts.net",
    tagged: false,
    is_admin: true,
  };

  function seedState() {
    return {
      version: 2,
      activeNamespace: "homelab",
      nextId: 20,
      namespaces: [
        {
          id: 1,
          slug: "homelab",
          display_name: "Homelab",
          description: "Shared infrastructure dashboards, storage, and local services",
          owner_login: "alice@example.com",
          read_policy: "tailnet",
          edit_policy: "allowlist",
          allowlist: ["alice@example.com", "bob@example.com", "tag:homelab"],
          show_health_dots: true,
          status: { slug: "homelab", state: "running", ips: ["100.64.0.10"] },
          links: [
            { id: 1, namespace_id: 1, short_path: "grafana", target_url: "http://100.64.0.11:3000", title: "Grafana Dashboards", description: "Cluster metrics, panels, and alerting rules", tags: ["monitoring", "ops"], allow_path_append: false, click_count: 42 },
            { id: 2, namespace_id: 1, short_path: "prom", target_url: "http://100.64.0.12:9090", title: "Prometheus", description: "Time-series scraper and target health", tags: ["monitoring"], allow_path_append: false, click_count: 18 },
            { id: 3, namespace_id: 1, short_path: "nas", target_url: "http://100.64.0.20:5000", title: "NAS Storage", description: "Backups, snapshots, and SMB shares", tags: ["storage", "infra"], allow_path_append: true, click_count: 31 },
            { id: 4, namespace_id: 1, short_path: "pve", target_url: "http://100.64.0.21:8006", title: "Proxmox Cluster", description: "VM and container hypervisor console", tags: ["infra", "ops"], allow_path_append: false, click_count: 27 },
            { id: 5, namespace_id: 1, short_path: "git", target_url: "http://100.64.0.30:3000", title: "Git Server", description: "Self-hosted repositories and CI runners", tags: ["dev"], allow_path_append: true, click_count: 56 },
            { id: 6, namespace_id: 1, short_path: "status", target_url: "http://100.64.0.50:3001", title: "Uptime Monitor", description: "Simulated unreachable health probe example", tags: ["monitoring", "ops"], allow_path_append: false, click_count: 11 },
          ],
          health: {
            "http://100.64.0.11:3000": { url: "http://100.64.0.11:3000", status: "up", code: 200, latency_ms: 14 },
            "http://100.64.0.12:9090": { url: "http://100.64.0.12:9090", status: "up", code: 200, latency_ms: 9 },
            "http://100.64.0.20:5000": { url: "http://100.64.0.20:5000", status: "up", code: 200, latency_ms: 11 },
            "http://100.64.0.21:8006": { url: "http://100.64.0.21:8006", status: "up", code: 200, latency_ms: 16 },
            "http://100.64.0.30:3000": { url: "http://100.64.0.30:3000", status: "up", code: 200, latency_ms: 7 },
            "http://100.64.0.50:3001": { url: "http://100.64.0.50:3001", status: "down", code: 502, error: "bad gateway (simulated)" },
          },
        },
        {
          id: 2,
          slug: "personal",
          display_name: "Personal",
          description: "Private bookmarks, reading notes, and home tools",
          owner_login: "alice@example.com",
          read_policy: "owner_only",
          edit_policy: "owner_only",
          allowlist: ["alice@example.com"],
          show_health_dots: false,
          status: { slug: "personal", state: "running", ips: ["100.64.0.15"] },
          links: [
            { id: 9, namespace_id: 2, short_path: "notes", target_url: "http://100.64.0.70:8090", title: "Notes Vault", description: "Daily scratchpad and checklists", tags: ["writing", "daily"], allow_path_append: true, click_count: 38 },
            { id: 10, namespace_id: 2, short_path: "photos", target_url: "http://100.64.0.71:2283", title: "Photo Library", description: "Albums and automated phone backups", tags: ["media"], allow_path_append: false, click_count: 22 },
            { id: 11, namespace_id: 2, short_path: "home", target_url: "http://100.64.0.74:8123", title: "Home Automation", description: "Lights, sensors, and climate scenes", tags: ["home", "iot"], allow_path_append: false, click_count: 47 },
          ],
          health: {},
        },
      ],
    };
  }

  function loadState() {
    try {
      const raw = window.localStorage.getItem(STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (parsed && parsed.version === 2 && Array.isArray(parsed.namespaces) && parsed.namespaces.length > 0) {
          if (!parsed.namespaces.some((n) => n.slug === parsed.activeNamespace)) {
            parsed.activeNamespace = parsed.namespaces[0].slug;
          }
          return parsed;
        }
      }
    } catch {
      // Ignore storage errors and fall back to seed data.
    }
    return seedState();
  }

  function saveState(st) {
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(st));
    } catch {
      // Ignore storage errors in restricted contexts.
    }
  }

  const demo = loadState();
  function currentNS() {
    return demo.namespaces.find((n) => n.slug === demo.activeNamespace) || demo.namespaces[0];
  }

  function normShort(raw) {
    const clean = String(raw || "").trim().replace(/^\/+|\/+$/g, "").toLowerCase();
    if (!clean) return { err: "short path is required" };
    const parts = clean.split("/");
    if (parts.some((p) => !p || !SHORT_SEG_RE.test(p))) {
      return { err: "short path must use lowercase letters, numbers, hyphens, underscores, or single slashes" };
    }
    return { val: clean };
  }

  function checkURL(raw) {
    try {
      const u = new URL(String(raw || "").trim());
      if (u.protocol !== "http:" && u.protocol !== "https:") {
        return { err: "only http:// and https:// URLs are allowed" };
      }
      if (!u.hostname) return { err: "target URL must include a host" };
      return { val: u.toString() };
    } catch {
      return { err: "enter a valid http:// or https:// URL" };
    }
  }

  function jsonResp(status, body) {
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  }

  function namespacePayload(ns) {
    return {
      id: ns.id,
      slug: ns.slug,
      display_name: ns.display_name,
      description: ns.description,
      owner_login: ns.owner_login,
      read_policy: ns.read_policy,
      edit_policy: ns.edit_policy,
      allowlist: ns.allowlist || [],
      show_health_dots: Boolean(ns.show_health_dots),
    };
  }

  function adminItems() {
    return demo.namespaces.map((ns) => ({
      namespace: namespacePayload(ns),
      status: ns.status || { slug: ns.slug, state: "needs_login" },
      can_manage: true,
    }));
  }

  function writeBootstrap() {
    const el = document.getElementById("tslinks-bootstrap");
    if (!el) return;
    const isAdmin = document.body.dataset.demoPage === "admin";
    const ns = currentNS();
    if (isAdmin) {
      el.textContent = JSON.stringify({
        current_namespace: ns.slug,
        caller: DEMO_USER,
        can_create_dynamic: false,
        is_global_admin: true,
        namespaces: adminItems(),
        version: "demo",
      });
    } else {
      el.textContent = JSON.stringify({
        namespace: namespacePayload(ns),
        namespaces: demo.namespaces.map((n) => ({
          slug: n.slug,
          display_name: n.display_name,
          url: `./index.html?ns=${encodeURIComponent(n.slug)}`,
          active: n.slug === ns.slug,
        })),
        caller: DEMO_USER,
        can_edit: true,
        can_admin: true,
        links: ns.links,
        health: ns.show_health_dots ? ns.health || {} : {},
        dev_mode: false,
        version: "demo",
        base_url: ns.slug,
      });
    }
  }

  const params = new URLSearchParams(window.location.search);
  const requestedNS = params.get("ns");
  if (requestedNS && demo.namespaces.some((n) => n.slug === requestedNS)) {
    demo.activeNamespace = requestedNS;
    saveState(demo);
  }
  writeBootstrap();

  // Keep DOM prefix/title synced with selected namespace before app.js renders.
  const nsNow = currentNS();
  if (document.body.dataset.demoPage === "dashboard") {
    document.title = `${nsNow.slug} — tslinks demo`;
    const switcher = document.querySelector(".ns-switcher");
    if (switcher) {
      switcher.replaceChildren(...demo.namespaces.map((ns) => {
        const link = document.createElement("a");
        link.className = "ns-switch-link" + (ns.slug === nsNow.slug ? " active" : "");
        link.href = `./index.html?ns=${encodeURIComponent(ns.slug)}`;
        link.title = ns.display_name;
        link.textContent = ns.slug;
        if (ns.slug === nsNow.slug) link.setAttribute("aria-current", "page");
        return link;
      }));
    }
    const prefixEl = document.getElementById("link-prefix");
    if (prefixEl) prefixEl.textContent = `${nsNow.slug}/`;
    const exportTitle = document.querySelector("#io-dialog h3");
    if (exportTitle) exportTitle.textContent = `Export ${nsNow.slug}`;
  } else {
    const backBtn = document.querySelector('a.btn[href="./index.html"]');
    if (backBtn) backBtn.textContent = `Back to ${nsNow.slug}`;
  }

  // Mock fetch for /.api/* endpoints.
  const origFetch = window.fetch.bind(window);
  window.fetch = async (input, init = {}) => {
    const rawURL = typeof input === "string" ? input : input.url;
    const u = new URL(rawURL, window.location.origin);
    if (!u.pathname.startsWith("/.api/")) {
      return origFetch(input, init);
    }
    const method = (init.method || "GET").toUpperCase();
    const rest = u.pathname.slice("/.api/".length);
    const ns = currentNS();
    const parseBody = () => {
      try {
        return JSON.parse(init.body || "{}");
      } catch {
        return null;
      }
    };

    if (rest === "links" && method === "GET") {
      return jsonResp(200, { namespace: ns.slug, links: ns.links, health: ns.show_health_dots ? ns.health || {} : {} });
    }
    if (rest === "links" && method === "POST") {
      const b = parseBody();
      if (!b) return jsonResp(400, { error: "invalid JSON" });
      if ("mode" in b) return jsonResp(400, { error: "invalid JSON: unknown field \"mode\"" });
      const sp = normShort(b.short_path);
      if (sp.err) return jsonResp(400, { error: sp.err });
      const tu = checkURL(b.target_url);
      if (tu.err) return jsonResp(400, { error: tu.err });
      if (ns.links.some((l) => l.short_path === sp.val)) return jsonResp(409, { error: "resource already exists" });
      const created = {
        id: demo.nextId++,
        namespace_id: ns.id,
        short_path: sp.val,
        target_url: tu.val,
        title: String(b.title || "").trim(),
        description: String(b.description || "").trim(),
        tags: Array.isArray(b.tags) ? b.tags.map((t) => String(t).trim().toLowerCase()).filter(Boolean) : [],
        allow_path_append: Boolean(b.allow_path_append),
        click_count: 0,
      };
      ns.links.push(created);
      saveState(demo);
      return jsonResp(201, created);
    }
    if (rest.startsWith("links/")) {
      const id = Number(rest.slice("links/".length));
      const idx = ns.links.findIndex((l) => l.id === id);
      if (idx === -1) return jsonResp(404, { error: "resource not found" });
      if (method === "PUT") {
        const b = parseBody();
        if (!b) return jsonResp(400, { error: "invalid JSON" });
        const sp = normShort(b.short_path);
        if (sp.err) return jsonResp(400, { error: sp.err });
        const tu = checkURL(b.target_url);
        if (tu.err) return jsonResp(400, { error: tu.err });
        if (ns.links.some((l) => l.short_path === sp.val && l.id !== id)) return jsonResp(409, { error: "resource already exists" });
        ns.links[idx] = Object.assign({}, ns.links[idx], {
          short_path: sp.val,
          target_url: tu.val,
          title: String(b.title || "").trim(),
          description: String(b.description || "").trim(),
          tags: Array.isArray(b.tags) ? b.tags.map((t) => String(t).trim().toLowerCase()).filter(Boolean) : [],
          allow_path_append: Boolean(b.allow_path_append),
        });
        saveState(demo);
        return jsonResp(200, ns.links[idx]);
      }
      if (method === "DELETE") {
        ns.links.splice(idx, 1);
        saveState(demo);
        return jsonResp(200, { deleted: true });
      }
    }
    if (rest === "import" && method === "POST") {
      const raw = String(init.body || "").trim();
      let recs = [];
      try {
        const parsed = JSON.parse(raw);
        recs = Array.isArray(parsed) ? parsed : Array.isArray(parsed.links) ? parsed.links : [parsed];
      } catch {
        for (const line of raw.split(/\r?\n/)) {
          if (!line.trim()) continue;
          try {
            recs.push(JSON.parse(line));
          } catch {
            return jsonResp(400, { error: "invalid JSON/JSONL import payload" });
          }
        }
      }
      let imported = 0, updated = 0, skipped = 0;
      const errors = [];
      recs.forEach((r, i) => {
        const sp = normShort(r.Short ?? r.short_path);
        const tu = checkURL(r.Long ?? r.target_url);
        if (sp.err || tu.err) {
          skipped++;
          errors.push({ index: i, short: r.Short || r.short_path || "", reason: sp.err || tu.err });
          return;
        }
        const existing = ns.links.find((l) => l.short_path === sp.val);
        if (existing) {
          existing.target_url = tu.val;
          if (r.title) existing.title = String(r.title);
          if (r.description) existing.description = String(r.description);
          if (Array.isArray(r.tags)) existing.tags = r.tags.map((t) => String(t).toLowerCase());
          updated++;
        } else {
          ns.links.push({
            id: demo.nextId++,
            namespace_id: ns.id,
            short_path: sp.val,
            target_url: tu.val,
            title: String(r.title || ""),
            description: String(r.description || ""),
            tags: Array.isArray(r.tags) ? r.tags.map((t) => String(t).toLowerCase()) : [],
            allow_path_append: Boolean(r.allow_path_append),
            click_count: 0,
          });
          imported++;
        }
      });
      saveState(demo);
      return jsonResp(200, { imported, updated, skipped, errors });
    }
    if (rest === "namespaces" && method === "GET") {
      return jsonResp(200, { namespaces: adminItems(), can_create_dynamic: false });
    }
    if (rest === "namespaces" && method === "POST") {
      const b = parseBody();
      if (!b) return jsonResp(400, { error: "invalid JSON" });
      const slug = String(b.slug || "").trim().toLowerCase();
      if (!SLUG_RE.test(slug) || RESERVED_SLUGS.has(slug)) return jsonResp(400, { error: "invalid or reserved namespace slug" });
      if (demo.namespaces.some((n) => n.slug === slug)) return jsonResp(409, { error: "resource already exists" });
      const created = {
        id: demo.nextId++,
        slug,
        display_name: String(b.display_name || slug).trim(),
        description: String(b.description || "").trim(),
        owner_login: String(b.owner_login || DEMO_USER.login).trim(),
        read_policy: b.read_policy || "tailnet",
        edit_policy: b.edit_policy || "owner_only",
        allowlist: Array.isArray(b.allowlist) ? b.allowlist : [],
        show_health_dots: Boolean(b.show_health_dots),
        status: { slug, state: "needs_login", ips: [`100.64.0.${100 + demo.namespaces.length}`] },
        links: [],
        health: {},
      };
      demo.namespaces.push(created);
      saveState(demo);
      return jsonResp(201, { namespace: namespacePayload(created), status: created.status, can_manage: true });
    }
    if (rest.startsWith("namespaces/")) {
      const slug = rest.slice("namespaces/".length);
      const idx = demo.namespaces.findIndex((n) => n.slug === slug);
      if (idx === -1) return jsonResp(404, { error: "resource not found" });
      if (method === "PUT") {
        const b = parseBody();
        if (!b) return jsonResp(400, { error: "invalid JSON" });
        const targetSlug = String(b.slug || slug).trim().toLowerCase();
        if (!SLUG_RE.test(targetSlug) || RESERVED_SLUGS.has(targetSlug)) return jsonResp(400, { error: "invalid or reserved namespace slug" });
        if (targetSlug !== slug && demo.namespaces.some((n) => n.slug === targetSlug)) return jsonResp(409, { error: "resource already exists" });
        const item = demo.namespaces[idx];
        item.slug = targetSlug;
        item.display_name = String(b.display_name || targetSlug).trim();
        item.description = String(b.description || "").trim();
        item.read_policy = b.read_policy || item.read_policy;
        item.edit_policy = b.edit_policy || item.edit_policy;
        item.owner_login = String(b.owner_login || item.owner_login).trim();
        item.allowlist = Array.isArray(b.allowlist) ? b.allowlist : [];
        item.show_health_dots = Boolean(b.show_health_dots);
        if (demo.activeNamespace === slug) demo.activeNamespace = targetSlug;
        saveState(demo);
        return jsonResp(200, { namespace: namespacePayload(item), status: item.status, can_manage: true });
      }
      if (method === "DELETE") {
        if (demo.namespaces.length <= 1) return jsonResp(400, { error: "cannot delete last demo namespace" });
        demo.namespaces.splice(idx, 1);
        if (demo.activeNamespace === slug) demo.activeNamespace = demo.namespaces[0].slug;
        saveState(demo);
        return jsonResp(200, { deleted: true });
      }
    }
    if (rest === "audit" && method === "GET") {
      return jsonResp(200, { entries: [] });
    }
    return jsonResp(404, { error: "unknown demo endpoint" });
  };

  function showDemoToast(msg) {
    const el = document.getElementById("toast");
    if (!el) return;
    el.textContent = msg;
    el.hidden = false;
    requestAnimationFrame(() => el.classList.add("show"));
    setTimeout(() => {
      el.classList.remove("show");
      setTimeout(() => { el.hidden = true; }, 190);
    }, 2600);
  }

  document.addEventListener("click", (e) => {
    const resetBtn = e.target.closest("#btn-reset-demo");
    if (resetBtn) {
      window.localStorage.removeItem(STORAGE_KEY);
      window.location.href = "./index.html";
      return;
    }
    const anchor = e.target.closest("a");
    if (!anchor) return;
    const href = anchor.getAttribute("href") || "";
    if (href.startsWith("/.api/export")) {
      e.preventDefault();
      const ns = currentNS();
      const jsonl = href.includes("format=jsonl");
      const recs = ns.links.map((l) => ({ Short: l.short_path, Long: l.target_url, title: l.title, description: l.description, tags: l.tags, allow_path_append: l.allow_path_append }));
      const content = jsonl ? recs.map((r) => JSON.stringify(r)).join("\n") : JSON.stringify(recs, null, 2);
      const blob = new Blob([content], { type: jsonl ? "application/x-ndjson" : "application/json" });
      const url = URL.createObjectURL(blob);
      const dl = document.createElement("a");
      dl.href = url;
      dl.download = `${ns.slug}-links.${jsonl ? "jsonl" : "json"}`;
      document.body.appendChild(dl);
      dl.click();
      dl.remove();
      URL.revokeObjectURL(url);
      showDemoToast(`Downloaded ${dl.download}`);
      return;
    }
    if (anchor.classList.contains("slug-link")) {
      e.preventDefault();
      const ns = currentNS();
      const short = href.replace(/^\/+/, "");
      const link = ns.links.find((l) => l.short_path === short);
      if (link) {
        link.click_count = (link.click_count || 0) + 1;
        saveState(demo);
        const clicksEl = anchor.closest(".link-row")?.querySelector(".link-clicks");
        if (clicksEl) clicksEl.textContent = String(link.click_count);
        showDemoToast(`Preview: http://${ns.slug}/${link.short_path} -> ${link.target_url} (302 redirect)`);
      }
      return;
    }
    if (anchor.closest(".ns-card-actions") && /^http:\/\/([^/]+)\/$/.test(href)) {
      e.preventDefault();
      const m = /^http:\/\/([^/]+)\/$/.exec(href);
      window.location.href = `./index.html?ns=${encodeURIComponent(m[1])}`;
      return;
    }
    if (href === "/.admin") {
      e.preventDefault();
      window.location.href = "./admin.html";
      return;
    }
    if (href === "/" && document.body.dataset.demoPage === "admin") {
      e.preventDefault();
      window.location.href = "./index.html";
    }
  }, true);
})();

(() => {
  "use strict";

  const bootEl = document.getElementById("tslinks-bootstrap");
  if (!bootEl) return;
  const state = JSON.parse(bootEl.textContent || "{}");
  state.namespaces = Array.isArray(state.namespaces) ? state.namespaces : [];

  const listEl = document.getElementById("namespaces-list");
  const auditListEl = document.getElementById("audit-log-list");
  const refreshErrorEl = document.getElementById("refresh-error");
  const auditErrorEl = document.getElementById("audit-log-error");
  const auditErrorMessageEl = document.getElementById("audit-log-error-message");
  const oauthNoteEl = document.getElementById("oauth-note");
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
  const toastEl = document.getElementById("toast");

  if (oauthNoteEl) {
    oauthNoteEl.hidden = !state.is_global_admin || Boolean(state.can_create_dynamic);
  }

  let toastTimer = null;
  function showToast(msg) {
    if (!toastEl) return;
    toastEl.textContent = msg;
    toastEl.hidden = false;
    requestAnimationFrame(() => toastEl.classList.add("show"));
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toastEl.classList.remove("show");
      setTimeout(() => { toastEl.hidden = true; }, 190);
    }, 2400);
  }

  function render() {
    listEl.textContent = "";
    if (state.namespaces.length === 0) {
      const empty = document.createElement("div");
      empty.className = "card empty-state";
      const h2 = document.createElement("h2");
      h2.textContent = "No manageable namespaces";
      empty.appendChild(h2);
      listEl.appendChild(empty);
      return;
    }

    for (const item of state.namespaces) {
      const ns = item.namespace;
      const st = item.status || { state: "stopped" };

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

      const actions = document.createElement("div");
      actions.className = "ns-card-actions";

      const openLink = document.createElement("a");
      openLink.className = "btn btn-ghost btn-sm";
      openLink.href = state.current_namespace === ns.slug ? "/" : `http://${ns.slug}/`;
      openLink.textContent = "Open";
      actions.appendChild(openLink);

      if (item.can_manage) {
        const editBtn = document.createElement("button");
        editBtn.type = "button";
        editBtn.className = "btn btn-secondary btn-sm";
        editBtn.textContent = "Settings";
        editBtn.addEventListener("click", () => openDialog(item));
        actions.appendChild(editBtn);
      }

      head.appendChild(actions);

      card.appendChild(head);

      if (st.login_url && st.login_url.startsWith("https://")) {
        const box = document.createElement("div");
        box.className = "login-url-box";
        const label = document.createElement("span");
        label.textContent = "Authorize this namespace node:";
        const link = document.createElement("a");
        link.className = "login-url-link";
        link.href = st.login_url;
        link.target = "_blank";
        link.rel = "noopener noreferrer";
        link.textContent = st.login_url;
        box.appendChild(label);
        box.appendChild(link);
        card.appendChild(box);
      }

      if (st.error) {
        const errBox = document.createElement("div");
        errBox.className = "notice notice-error";
        errBox.textContent = st.error;
        card.appendChild(errBox);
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
      addMeta("Read", ns.read_policy);
      addMeta("Edit", ns.edit_policy);
      addMeta("Owner", ns.owner_login || "unassigned");
      addMeta("Health dots", ns.show_health_dots ? "on" : "off");
      if (Array.isArray(st.ips) && st.ips.length > 0) {
        addMeta("IPs", st.ips.join(", "));
      }
      card.appendChild(meta);

      listEl.appendChild(card);
    }
  }

  function showError(msg) {
    nsErrorEl.textContent = msg;
    nsErrorEl.hidden = !msg;
  }

  function openDialog(item) {
    showError("");
    if (item) {
      const ns = item.namespace;
      nsDialogTitle.textContent = `Edit ${ns.slug}`;
      nsEditingSlug.value = ns.slug;
      nsSlugInput.value = ns.slug;
      nsSlugInput.disabled = !state.is_global_admin;
      nsDisplayInput.value = ns.display_name || "";
      nsDescInput.value = ns.description || "";
      nsReadInput.value = ns.read_policy || "tailnet";
      nsEditInput.value = ns.edit_policy || "owner_only";
      nsOwnerInput.value = ns.owner_login || "";
      nsOwnerInput.disabled = !state.is_global_admin;
      nsAllowInput.value = (ns.allowlist || []).join(", ");
      nsHealthInput.checked = Boolean(ns.show_health_dots);
      deleteNsBtn.hidden = !state.is_global_admin;
    } else {
      nsDialogTitle.textContent = "New namespace";
      nsEditingSlug.value = "";
      nsSlugInput.value = "";
      nsSlugInput.disabled = false;
      nsDisplayInput.value = "";
      nsDescInput.value = "";
      nsReadInput.value = "tailnet";
      nsEditInput.value = "owner_only";
      nsOwnerInput.value = state.caller && state.caller.login ? state.caller.login : "";
      nsOwnerInput.disabled = false;
      nsAllowInput.value = "";
      nsHealthInput.checked = false;
      deleteNsBtn.hidden = true;
    }
    nsDialog.showModal();
    if (item) nsDisplayInput.focus(); else nsSlugInput.focus();
  }

  async function refreshAudit() {
    if (!auditListEl) return;
    try {
      const resp = await fetch("/.api/audit?limit=50", { headers: { "Accept": "application/json" } });
      if (!resp.ok) throw new Error("Audit request failed");
      const data = await resp.json();
      if (!Array.isArray(data.entries)) throw new Error("Invalid audit entries");
      const entries = data.entries;
      auditListEl.textContent = "";
      if (entries.length === 0) {
        const empty = document.createElement("p");
        empty.className = "field-hint";
        empty.textContent = "No audit events recorded yet.";
        auditListEl.appendChild(empty);
      } else {
        for (const e of entries) {
          const card = document.createElement("article");
          card.className = "ns-card";
          const meta = document.createElement("div");
          meta.className = "ns-meta-grid";
          const add = (k, v) => {
            const s = document.createElement("span");
            const strong = document.createElement("strong");
            strong.textContent = k + ": ";
            s.appendChild(strong);
            s.appendChild(document.createTextNode(v));
            meta.appendChild(s);
          };
          add("Action", e.action);
          add("Actor", e.actor);
          add("Namespace", e.namespace_slug);
          add("Resource", `${e.resource_type} #${e.resource_id}`);
          add("When", e.created_at);
          card.appendChild(meta);
          if (e.before_json || e.after_json) {
            const details = document.createElement("details");
            const summary = document.createElement("summary");
            summary.textContent = "Before / After JSON";
            details.appendChild(summary);
            const pre = document.createElement("pre");
            pre.style.overflowX = "auto";
            pre.style.fontSize = "0.75rem";
            pre.textContent = JSON.stringify({
              before: e.before_json ? JSON.parse(e.before_json) : null,
              after: e.after_json ? JSON.parse(e.after_json) : null,
            }, null, 2);
            details.appendChild(pre);
            card.appendChild(details);
          }
          auditListEl.appendChild(card);
        }
      }
      if (auditErrorEl) auditErrorEl.hidden = true;
    } catch {
      if (auditErrorMessageEl) auditErrorMessageEl.textContent = "Could not refresh the audit log. Check your connection and try again.";
      if (auditErrorEl) auditErrorEl.hidden = false;
    }
  }

  async function refresh() {
    try {
      const resp = await fetch("/.api/namespaces", { headers: { "Accept": "application/json" } });
      if (!resp.ok) throw new Error("Namespace request failed");
      const data = await resp.json();
      if (!Array.isArray(data.namespaces)) throw new Error("Invalid namespace list");
      state.namespaces = data.namespaces;
      render();
      if (refreshErrorEl) refreshErrorEl.hidden = true;
    } catch {
      if (refreshErrorEl) refreshErrorEl.hidden = false;
    }
    await refreshAudit();
  }

  const newBtn = document.getElementById("btn-new-ns");
  if (newBtn) {
    newBtn.addEventListener("click", () => openDialog(null));
  }

  const retryRefreshBtn = document.getElementById("btn-retry-refresh");
  if (retryRefreshBtn) retryRefreshBtn.addEventListener("click", refresh);
  const retryAuditBtn = document.getElementById("btn-retry-audit");
  if (retryAuditBtn) retryAuditBtn.addEventListener("click", () => { void refreshAudit(); });

  document.querySelectorAll("[data-close]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const dlg = document.getElementById(btn.getAttribute("data-close"));
      if (dlg) dlg.close();
    });
  });

  if (nsDialog) {
    nsDialog.addEventListener("click", (e) => {
      if (e.target === nsDialog) nsDialog.close();
    });
  }

  if (nsForm) {
    nsForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      showError("");
      const editingSlug = nsEditingSlug.value.trim();
      const payload = {
        slug: nsSlugInput.value.trim(),
        display_name: nsDisplayInput.value.trim(),
        description: nsDescInput.value.trim(),
        read_policy: nsReadInput.value,
        edit_policy: nsEditInput.value,
        owner_login: nsOwnerInput.value.trim(),
        allowlist: nsAllowInput.value.split(",").map((s) => s.trim()).filter(Boolean),
        show_health_dots: nsHealthInput.checked,
      };
      const url = editingSlug ? `/.api/namespaces/${editingSlug}` : "/.api/namespaces";
      const method = editingSlug ? "PUT" : "POST";

      let resp;
      try {
        resp = await fetch(url, {
          method,
          headers: { "X-TSLinks-Request": "1", "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
      } catch {
        if (refreshErrorEl) refreshErrorEl.hidden = false;
        showError("Could not reach the server. The save may have completed; close this dialog and refresh the namespace list before retrying.");
        return;
      }
      const body = await resp.json().catch(() => ({}));
      if (!resp.ok) {
        showError(body.error || "Could not save namespace.");
        return;
      }
      nsDialog.close();
      if (body && body.redirect_url && body.redirect_url.startsWith("http")) {
        showToast(`Renamed to ${payload.slug} — opening new hostname...`);
        setTimeout(() => { window.location.assign(body.redirect_url); }, 850);
        return;
      }
      await refresh();
      if (editingSlug && payload.slug && payload.slug !== editingSlug) {
        showToast(`Renamed ${editingSlug} → ${payload.slug}`);
      } else {
        showToast(editingSlug ? `Updated ${editingSlug}` : `Created ${payload.slug}`);
      }
    });
  }

  if (deleteNsBtn) {
    deleteNsBtn.addEventListener("click", async () => {
      const editingSlug = nsEditingSlug.value.trim();
      if (!editingSlug) return;
      let resp;
      try {
        resp = await fetch(`/.api/namespaces/${editingSlug}`, {
          method: "DELETE",
          headers: { "X-TSLinks-Request": "1" },
        });
      } catch {
        if (refreshErrorEl) refreshErrorEl.hidden = false;
        showError("Could not reach the server. The removal may have completed; close this dialog and refresh the namespace list before retrying.");
        return;
      }
      if (!resp.ok) {
        const body = await resp.json().catch(() => ({}));
        showError(body.error || "Could not remove namespace.");
        return;
      }
      nsDialog.close();
      await refresh();
      showToast(`Removed ${editingSlug}`);
    });
  }

  render();
  void refreshAudit();
})();

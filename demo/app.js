(() => {
  "use strict";

  const bootEl = document.getElementById("tslinks-bootstrap");
  if (!bootEl) return;
  const state = JSON.parse(bootEl.textContent || "{}");
  state.links = Array.isArray(state.links) ? state.links : [];
  state.health = state.health || {};
  state.activeTag = "";
  state.query = "";

  const searchInput = document.getElementById("search-input");
  const tagChipsEl = document.getElementById("tag-chips");
  const linksEl = document.getElementById("links-container");
  const resultCountEl = document.getElementById("result-count");
  const resultLabelEl = document.getElementById("result-label");
  const toastEl = document.getElementById("toast");
  const refreshErrorEl = document.getElementById("refresh-error");
  const retryRefreshBtn = document.getElementById("btn-retry-refresh");

  const linkDialog = document.getElementById("link-dialog");
  const linkForm = document.getElementById("link-form");
  const linkDialogTitle = document.getElementById("link-dialog-title");
  const linkIdInput = document.getElementById("link-id");
  const linkShortInput = document.getElementById("link-short");
  const linkTargetInput = document.getElementById("link-target");
  const linkTitleInput = document.getElementById("link-title");
  const linkTagsInput = document.getElementById("link-tags");
  const linkDescInput = document.getElementById("link-desc");
  const linkAppendInput = document.getElementById("link-append");
  const linkErrorEl = document.getElementById("link-error");
  const deleteLinkBtn = document.getElementById("btn-delete-link");

  const ioDialog = document.getElementById("io-dialog");
  const importFileInput = document.getElementById("import-file");
  const importTextInput = document.getElementById("import-text");
  const importResultEl = document.getElementById("import-result");
  const runImportBtn = document.getElementById("btn-run-import");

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
    }, 2200);
  }

  function apiHeaders(extra) {
    return Object.assign({
      "X-TSLinks-Request": "1",
      "Content-Type": "application/json",
    }, extra || {});
  }

  function filteredLinks() {
    const q = state.query.trim().toLowerCase();
    const tag = state.activeTag.toLowerCase();
    return state.links.filter((l) => {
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

  function renderTags() {
    const counts = new Map();
    for (const l of state.links) {
      for (const t of l.tags || []) {
        const key = t.toLowerCase();
        counts.set(key, (counts.get(key) || 0) + 1);
      }
    }
    tagChipsEl.textContent = "";
    if (counts.size === 0) return;

    const sorted = Array.from(counts.keys()).sort();
    const mkChip = (label, value) => {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "tag-chip" + (state.activeTag === value ? " active" : "");
      btn.textContent = label;
      btn.setAttribute("aria-pressed", String(state.activeTag === value));
      btn.addEventListener("click", () => {
        state.activeTag = state.activeTag === value ? "" : value;
        renderTags();
        renderLinks();
      });
      return btn;
    };

    tagChipsEl.appendChild(mkChip("All", ""));
    for (const t of sorted) {
      tagChipsEl.appendChild(mkChip(t, t));
    }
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

  function renderLinks() {
    const items = filteredLinks();
    resultCountEl.textContent = String(items.length);
    resultLabelEl.textContent = items.length === 1 ? "link" : "links";
    linksEl.textContent = "";

    if (items.length === 0) {
      const empty = document.createElement("div");
      empty.className = "empty-state";
      const h2 = document.createElement("h2");
      const p = document.createElement("p");
      if (state.links.length === 0) {
        h2.textContent = "No short links yet";
        p.textContent = state.can_edit
          ? "Add your first link or import an existing tailscale/golink JSON export."
          : "This namespace does not have any links yet.";
      } else {
        h2.textContent = "No matching links";
        p.textContent = "Try a different search or tag filter.";
      }
      empty.appendChild(h2);
      empty.appendChild(p);
      linksEl.appendChild(empty);
      return;
    }

    const highlightTop = state.query.trim() !== "" && document.activeElement === searchInput;

    items.forEach((link, idx) => {
      const row = document.createElement("div");
      row.className = "link-row" + (highlightTop && idx === 0 ? " top-match" : "");

      // Slug column
      const slugCol = document.createElement("div");
      slugCol.className = "link-slug-col";

      if (state.namespace && state.namespace.show_health_dots) {
        const res = state.health[link.target_url];
        const status = res ? res.status : "unknown";
        const dot = document.createElement("span");
        dot.className = "health-dot " + status;
        dot.title = res
          ? (status === "up" ? `Reachable (${res.code}, ${res.latency_ms}ms)` : status === "down" ? `Unreachable (${res.code || res.error || "error"})` : "Not checked")
          : "Health pending";
        slugCol.appendChild(dot);
      }

      const a = document.createElement("a");
      a.className = "slug-link";
      a.href = "/" + link.short_path;
      a.textContent = link.short_path + (link.allow_path_append ? "/*" : "");
      a.title = `${state.base_url}/${link.short_path}`;
      slugCol.appendChild(a);

      // Destination column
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
      urlEl.textContent = link.description ? `${link.target_url} — ${link.description}` : link.target_url;
      urlEl.title = link.target_url;

      destCol.appendChild(titleLine);
      destCol.appendChild(urlEl);

      // Click counter
      const clicks = document.createElement("span");
      clicks.className = "link-clicks";
      clicks.textContent = String(link.click_count || 0);
      clicks.title = `${link.click_count || 0} clicks`;

      // Actions
      const actions = document.createElement("div");
      actions.className = "link-actions";

      const copyBtn = document.createElement("button");
      copyBtn.type = "button";
      copyBtn.className = "row-action";
      copyBtn.title = "Copy short URL";
      copyBtn.setAttribute("aria-label", `Copy short URL for ${link.short_path}`);
      copyBtn.appendChild(svgIcon([
        "M9 9h10a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H9a2 2 0 0 1-2-2V11a2 2 0 0 1 2-2Z",
        "M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1",
      ]));
      copyBtn.addEventListener("click", async () => {
        const full = `${window.location.origin}/${link.short_path}`;
        try {
          await navigator.clipboard.writeText(full);
          showToast(`Copied ${state.base_url}/${link.short_path}`);
        } catch {
          showToast(full);
        }
      });
      actions.appendChild(copyBtn);

      if (state.can_edit) {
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
      }

      row.appendChild(slugCol);
      row.appendChild(destCol);
      row.appendChild(clicks);
      row.appendChild(actions);
      linksEl.appendChild(row);
    });
  }

  function showFormError(el, msg) {
    el.textContent = msg;
    el.hidden = !msg;
  }

  function openLinkDialog(link) {
    if (!linkDialog) return;
    showFormError(linkErrorEl, "");
    if (link) {
      linkDialogTitle.textContent = "Edit link";
      linkIdInput.value = String(link.id);
      linkShortInput.value = link.short_path;
      linkTargetInput.value = link.target_url;
      linkTitleInput.value = link.title || "";
      linkTagsInput.value = (link.tags || []).join(", ");
      linkDescInput.value = link.description || "";
      linkAppendInput.checked = Boolean(link.allow_path_append);
      deleteLinkBtn.hidden = false;
    } else {
      linkDialogTitle.textContent = "Add link";
      linkIdInput.value = "";
      linkShortInput.value = state.query.trim().replace(/^\/+/, "");
      linkTargetInput.value = "";
      linkTitleInput.value = "";
      linkTagsInput.value = state.activeTag || "";
      linkDescInput.value = "";
      linkAppendInput.checked = false;
      deleteLinkBtn.hidden = true;
    }
    linkDialog.showModal();
    if (link) {
      linkTargetInput.focus();
    } else {
      linkShortInput.focus();
    }
  }

  async function refreshLinks() {
    try {
      const resp = await fetch("/.api/links", { headers: { "Accept": "application/json" } });
      if (!resp.ok) throw new Error("Refresh failed");
      const data = await resp.json();
      if (!Array.isArray(data.links)) throw new Error("Invalid link list");
      state.links = data.links;
      state.health = data.health || state.health;
      renderTags();
      renderLinks();
      refreshErrorEl.hidden = true;
      return true;
    } catch {
      refreshErrorEl.hidden = false;
      return false;
    }
  }

  // Event bindings
  if (retryRefreshBtn) retryRefreshBtn.addEventListener("click", refreshLinks);
  if (searchInput) {
    searchInput.addEventListener("input", () => {
      state.query = searchInput.value;
      renderLinks();
    });
    searchInput.addEventListener("focus", renderLinks);
    searchInput.addEventListener("blur", renderLinks);
    searchInput.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        const items = filteredLinks();
        if (items.length > 0) {
          e.preventDefault();
          window.location.href = "/" + items[0].short_path;
        }
      } else if (e.key === "Escape") {
        if (searchInput.value !== "") {
          e.preventDefault();
          searchInput.value = "";
          state.query = "";
          renderLinks();
        } else {
          searchInput.blur();
        }
      }
    });
  }

  document.addEventListener("keydown", (e) => {
    const tag = e.target && e.target.tagName;
    const inInput = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || (e.target && e.target.isContentEditable);
    const anyDialogOpen = (linkDialog && linkDialog.open) || (ioDialog && ioDialog.open);
    if (anyDialogOpen) return;

    if (e.key === "/" && !inInput && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      // Instant focus with zero animation
      searchInput.focus();
      searchInput.select();
    } else if (e.key === "n" && !inInput && !e.metaKey && !e.ctrlKey && !e.altKey && state.can_edit) {
      e.preventDefault();
      openLinkDialog(null);
    } else if (e.key === "Escape" && (state.query || state.activeTag)) {
      state.query = "";
      state.activeTag = "";
      searchInput.value = "";
      renderTags();
      renderLinks();
    }
  });

  const addBtn = document.getElementById("btn-add-link");
  if (addBtn) {
    addBtn.addEventListener("click", () => openLinkDialog(null));
  }

  const ioBtn = document.getElementById("btn-import-export");
  if (ioBtn && ioDialog) {
    ioBtn.addEventListener("click", () => {
      if (importResultEl) {
        importResultEl.hidden = true;
        importResultEl.textContent = "";
      }
      ioDialog.showModal();
    });
  }

  document.querySelectorAll("[data-close]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const dlg = document.getElementById(btn.getAttribute("data-close"));
      if (dlg) dlg.close();
    });
  });

  [linkDialog, ioDialog].forEach((dlg) => {
    if (!dlg) return;
    dlg.addEventListener("click", (e) => {
      if (e.target === dlg) dlg.close();
    });
  });

  if (linkForm) {
    linkForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      showFormError(linkErrorEl, "");
      const id = linkIdInput.value.trim();
      const payload = {
        short_path: linkShortInput.value.trim(),
        target_url: linkTargetInput.value.trim(),
        title: linkTitleInput.value.trim(),
        description: linkDescInput.value.trim(),
        tags: linkTagsInput.value.split(",").map((t) => t.trim()).filter(Boolean),
        allow_path_append: linkAppendInput.checked,
      };
      const url = id ? `/.api/links/${id}` : "/.api/links";
      const method = id ? "PUT" : "POST";

      let resp;
      try {
        resp = await fetch(url, {
          method,
          headers: apiHeaders(),
          body: JSON.stringify(payload),
        });
      } catch {
        refreshErrorEl.hidden = false;
        showFormError(linkErrorEl, "Could not reach the server. The save may have completed; close this dialog and refresh the list before you try again.");
        return;
      }
      const body = await resp.json().catch(() => ({}));
      if (!resp.ok) {
        showFormError(linkErrorEl, body.error || "Could not save link.");
        return;
      }
      linkDialog.close();
      await refreshLinks();
      showToast(id ? `Updated ${body.short_path}` : `Created ${body.short_path}`);
    });
  }

  if (deleteLinkBtn) {
    deleteLinkBtn.addEventListener("click", async () => {
      const id = linkIdInput.value.trim();
      if (!id) return;
      showFormError(linkErrorEl, "");
      let resp;
      try {
        resp = await fetch(`/.api/links/${id}`, {
          method: "DELETE",
          headers: { "X-TSLinks-Request": "1" },
        });
      } catch {
        refreshErrorEl.hidden = false;
        showFormError(linkErrorEl, "Could not reach the server. The deletion may have completed; close this dialog and refresh the list before you try again.");
        return;
      }
      if (!resp.ok) {
        const body = await resp.json().catch(() => ({}));
        showFormError(linkErrorEl, body.error || "Could not delete link.");
        return;
      }
      linkDialog.close();
      await refreshLinks();
      showToast("Link deleted");
    });
  }

  if (importFileInput && importTextInput) {
    importFileInput.addEventListener("change", async () => {
      const file = importFileInput.files && importFileInput.files[0];
      if (!file) return;
      importTextInput.value = await file.text();
    });
  }

  if (runImportBtn && importTextInput && importResultEl) {
    runImportBtn.addEventListener("click", async () => {
      const payload = importTextInput.value.trim();
      importResultEl.hidden = false;
      importResultEl.className = "notice";
      if (!payload) {
        importResultEl.className = "notice notice-error";
        importResultEl.textContent = "Paste JSON/JSONL or choose a file first.";
        return;
      }
      runImportBtn.disabled = true;
      try {
        const resp = await fetch("/.api/import", {
          method: "POST",
          headers: { "X-TSLinks-Request": "1", "Content-Type": "application/json" },
          body: payload,
        });
        const body = await resp.json().catch(() => ({}));
        if (!resp.ok) {
          importResultEl.className = "notice notice-error";
          importResultEl.textContent = body.error || "Import failed.";
          return;
        }
        const parts = [`Imported ${body.imported}`, `updated ${body.updated}`, `skipped ${body.skipped}`];
        if (Array.isArray(body.errors) && body.errors.length > 0) {
          const sample = body.errors.slice(0, 3).map((err) => `${err.short || "#" + err.index}: ${err.reason}`).join("; ");
          importResultEl.className = "notice notice-warning";
          importResultEl.textContent = `${parts.join(", ")}. Errors: ${sample}`;
        } else {
          importResultEl.className = "notice notice-ok";
          importResultEl.textContent = parts.join(", ") + ".";
        }
        if (!await refreshLinks()) {
          importResultEl.className = "notice notice-warning";
          importResultEl.textContent += " The list could not be refreshed. Close this dialog and retry refresh.";
        }
      } catch {
        refreshErrorEl.hidden = false;
        importResultEl.className = "notice notice-error";
        importResultEl.textContent = "Could not reach the server. The import may have completed; close this dialog and refresh the list before you try again.";
      } finally {
        runImportBtn.disabled = false;
      }
    });
  }

  renderTags();
  renderLinks();
})();

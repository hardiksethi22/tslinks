(() => {
  "use strict";

  const form = document.getElementById("create-missing-form");
  if (!form) return;
  const shortInput = document.getElementById("cm-short");
  const targetInput = document.getElementById("cm-target");
  const titleInput = document.getElementById("cm-title");
  const modeInput = document.getElementById("cm-mode");
  const appendInput = document.getElementById("cm-append");
  const warningEl = document.getElementById("cm-proxy-warning");
  const errorEl = document.getElementById("cm-error");
  const submitBtn = document.getElementById("cm-submit");

  function syncWarning() {
    if (warningEl) warningEl.hidden = modeInput.value !== "proxy";
  }
  modeInput.addEventListener("change", syncWarning);
  syncWarning();

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    errorEl.hidden = true;
    errorEl.textContent = "";
    submitBtn.disabled = true;
    try {
      const resp = await fetch("/.api/links", {
        method: "POST",
        headers: {
          "X-TSLinks-Request": "1",
          "Content-Type": "application/json",
        },
        body: JSON.stringify({
          short_path: shortInput.value.trim(),
          target_url: targetInput.value.trim(),
          title: titleInput.value.trim(),
          mode: modeInput.value,
          allow_path_append: appendInput.checked,
        }),
      });
      const body = await resp.json().catch(() => ({}));
      if (!resp.ok) {
        errorEl.textContent = body.error || "Could not create link.";
        errorEl.hidden = false;
        return;
      }
      window.location.href = "/";
    } finally {
      submitBtn.disabled = false;
    }
  });
})();

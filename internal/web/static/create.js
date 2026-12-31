(() => {
  "use strict";

  const form = document.getElementById("create-missing-form");
  if (!form) return;
  const shortInput = document.getElementById("cm-short");
  const targetInput = document.getElementById("cm-target");
  const titleInput = document.getElementById("cm-title");
  const appendInput = document.getElementById("cm-append");
  const errorEl = document.getElementById("cm-error");
  const submitBtn = document.getElementById("cm-submit");

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    errorEl.hidden = true;
    errorEl.textContent = "";
    submitBtn.disabled = true;
    try {
      let resp;
      try {
        resp = await fetch("/.api/links", {
          method: "POST",
          headers: {
            "X-TSLinks-Request": "1",
            "Content-Type": "application/json",
          },
          body: JSON.stringify({
            short_path: shortInput.value.trim(),
            target_url: targetInput.value.trim(),
            title: titleInput.value.trim(),
            allow_path_append: appendInput.checked,
          }),
        });
      } catch {
        errorEl.textContent = "Could not connect. The link may have been created; check the dashboard before trying again.";
        errorEl.hidden = false;
        return;
      }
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

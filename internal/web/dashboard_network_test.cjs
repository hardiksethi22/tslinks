const test = require("node:test");
const assert = require("node:assert/strict");
const vm = require("node:vm");
const fs = require("node:fs");
const path = require("node:path");

class Element {
  constructor() {
    this.listeners = {};
    this.children = [];
    this.value = "";
    this.textContent = "";
    this.hidden = true;
    this.classList = { add() {}, remove() {} };
  }
  addEventListener(type, fn) { this.listeners[type] = fn; }
  async fire(type) { return this.listeners[type]({ preventDefault() {}, target: this }); }
  appendChild(child) { this.children.push(child); }
  setAttribute() {}
  showModal() { this.open = true; }
  close() { this.open = false; }
  focus() {}
}

function dashboard(fetch, links = []) {
  const ids = [
    "tslinks-bootstrap", "search-input", "tag-chips", "links-container",
    "result-count", "result-label", "toast", "link-dialog", "link-form",
    "link-dialog-title", "link-id", "link-short", "link-target", "link-title",
    "link-tags", "link-desc", "link-append", "link-error", "btn-delete-link",
    "io-dialog", "import-file", "import-text", "import-result", "btn-run-import",
    "btn-add-link", "btn-import-export", "refresh-error", "btn-retry-refresh",
  ];
  const elements = Object.fromEntries(ids.map((id) => [id, new Element()]));
  elements["tslinks-bootstrap"].textContent = JSON.stringify({
    links, health: {}, can_edit: true, base_url: "go",
  });
  const document = {
    getElementById: (id) => elements[id] || null,
    createElement: () => new Element(),
    createElementNS: () => new Element(),
    addEventListener() {},
    querySelectorAll: () => [],
  };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, "static/app.js"), "utf8"), {
    document, fetch, window: { location: { origin: "https://go" } },
    navigator: {}, requestAnimationFrame() {}, setTimeout() {}, clearTimeout() {},
  });
  return elements;
}

const ok = (body) => ({ ok: true, json: async () => body });
const offline = async () => { throw new TypeError("network unavailable"); };

test("save network failure keeps the form and shows actionable feedback", async () => {
  const el = dashboard(offline);
  el["link-dialog"].showModal();
  el["link-short"].value = "docs";
  await el["link-form"].fire("submit");
  assert.equal(el["link-dialog"].open, true);
  assert.equal(el["link-error"].hidden, false);
  assert.match(el["link-error"].textContent, /try again|retry/i);
});

test("delete network failure keeps the dialog and shows actionable feedback", async () => {
  const el = dashboard(offline);
  el["link-dialog"].showModal();
  el["link-id"].value = "1";
  await el["btn-delete-link"].fire("click");
  assert.equal(el["link-dialog"].open, true);
  assert.equal(el["link-error"].hidden, false);
  assert.match(el["link-error"].textContent, /try again|retry/i);
});

test("import network failure preserves the payload and permits retry", async () => {
  const el = dashboard(offline);
  el["import-text"].value = "{}";
  await el["btn-run-import"].fire("click");
  assert.equal(el["import-text"].value, "{}");
  assert.equal(el["import-result"].hidden, false);
  assert.match(el["import-result"].textContent, /try again|retry/i);
  assert.equal(el["btn-run-import"].disabled, false);
});

test("failed refresh retains the list and retry updates it without repeating save", async () => {
  let requests = 0;
  const el = dashboard(async () => {
    requests++;
    if (requests === 1) return ok({ short_path: "docs" });
    if (requests === 2) return { ok: false };
    return ok({ links: [
      { short_path: "existing", target_url: "https://example.com" },
      { short_path: "docs", target_url: "https://example.com/docs" },
    ] });
  }, [{ short_path: "existing", target_url: "https://example.com" }]);
  await el["link-form"].fire("submit");
  assert.equal(el["refresh-error"].hidden, false);
  assert.equal(el["result-count"].textContent, "1");
  await el["btn-retry-refresh"].fire("click");
  assert.equal(el["refresh-error"].hidden, true);
  assert.equal(el["result-count"].textContent, "2");
  assert.equal(requests, 3);
});

test("import reports a failed refresh while its dialog remains open", async () => {
  let requests = 0;
  const el = dashboard(async () => {
    requests++;
    if (requests === 1) return ok({ imported: 1, updated: 0, skipped: 0, errors: [] });
    throw new TypeError("network unavailable");
  });
  el["io-dialog"].showModal();
  el["import-text"].value = "{}";
  await el["btn-run-import"].fire("click");
  assert.equal(el["io-dialog"].open, true);
  assert.match(el["import-result"].textContent, /imported 1/i);
  assert.match(el["import-result"].textContent, /refresh/i);
  assert.equal(el["refresh-error"].hidden, false);
});

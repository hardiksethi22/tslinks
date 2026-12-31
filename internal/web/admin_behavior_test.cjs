const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const script = fs.readFileSync(path.join(__dirname, "static", "admin.js"), "utf8");

class Element {
  constructor(id = "") {
    this.id = id;
    this.hidden = false;
    this.value = "";
    this.checked = false;
    this.disabled = false;
    this.listeners = {};
    this.children = [];
    this.classes = new Set();
    this.classList = {
      add: (name) => this.classes.add(name),
      remove: (name) => this.classes.delete(name),
    };
    this._textContent = "";
  }

  get textContent() { return this._textContent; }
  set textContent(value) {
    this._textContent = String(value);
    if (this._textContent === "") this.children = [];
  }

  addEventListener(name, callback) {
    this.listeners[name] = callback;
  }

  appendChild(child) {
    this.children.push(child);
    return child;
  }

  showModal() { this.open = true; }
  close() { this.open = false; }
  focus() {}
}

function loadAdmin({ fetch, namespaces = [] }) {
  const ids = [
    "tslinks-bootstrap", "namespaces-list", "audit-log-list", "oauth-note",
    "ns-dialog", "ns-form", "ns-dialog-title", "ns-editing-slug", "ns-slug",
    "ns-display-name", "ns-desc", "ns-read-policy", "ns-edit-policy",
    "ns-owner", "ns-allowlist", "ns-health-dots", "ns-error", "btn-delete-ns",
    "toast", "btn-new-ns", "refresh-error",
    "audit-log-error", "audit-log-error-message",
    "btn-retry-refresh", "btn-retry-audit",
  ];
  const elements = Object.fromEntries(ids.map((id) => [id, new Element(id)]));
  elements["refresh-error"].hidden = true;
  elements["audit-log-error"].hidden = true;
  elements["tslinks-bootstrap"].textContent = JSON.stringify({
    namespaces,
    is_global_admin: true,
    can_create_dynamic: true,
    current_namespace: "home",
    caller: { login: "admin@example.com" },
  });
  const document = {
    getElementById: (id) => elements[id] || null,
    querySelectorAll: () => [],
    createElement: () => new Element(),
    createTextNode: (text) => ({ textContent: text }),
  };
  vm.runInNewContext(script, {
    document,
    fetch,
    requestAnimationFrame: (callback) => callback(),
    setTimeout: () => 1,
    clearTimeout: () => {},
    window: { location: { assign() {} } },
    console,
  });
  return elements;
}

const ok = (data = {}) => ({ ok: true, json: async () => data });

test("namespace save network failure advises checking before retry and exposes refresh", async () => {
  let attempts = 0;
  const elements = loadAdmin({
    fetch: async () => {
      if (++attempts === 1) return ok({ entries: [] });
      if (attempts === 3) return ok({ namespaces: [] });
      if (attempts === 4) return ok({ entries: [] });
      throw new TypeError("offline");
    },
  });
  elements["ns-slug"].value = "team-ops";
  elements["ns-dialog"].open = true;

  await elements["ns-form"].listeners.submit({ preventDefault() {} });

  assert.equal(elements["ns-error"].hidden, false);
  assert.match(elements["ns-error"].textContent, /may have completed/i);
  assert.match(elements["ns-error"].textContent, /close.*refresh.*before.*retry/i);
  assert.equal(elements["ns-dialog"].open, true);
  assert.equal(elements["refresh-error"].hidden, false);
  assert.equal(typeof elements["btn-retry-refresh"].listeners.click, "function");

  await elements["btn-retry-refresh"].listeners.click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(elements["refresh-error"].hidden, true);
  assert.equal(attempts, 4);
});

test("namespace delete network failure advises checking before retry and exposes refresh", async () => {
  let attempts = 0;
  const elements = loadAdmin({
    fetch: async () => {
      if (++attempts === 1) return ok({ entries: [] });
      if (attempts === 3) return ok({ namespaces: [] });
      if (attempts === 4) return ok({ entries: [] });
      throw new TypeError("offline");
    },
    namespaces: [{ namespace: { slug: "team-ops" }, can_manage: true }],
  });
  elements["ns-editing-slug"].value = "team-ops";
  elements["ns-dialog"].open = true;

  await elements["btn-delete-ns"].listeners.click();

  assert.equal(elements["ns-error"].hidden, false);
  assert.match(elements["ns-error"].textContent, /may have completed/i);
  assert.match(elements["ns-error"].textContent, /close.*refresh.*before.*retry/i);
  assert.equal(elements["ns-dialog"].open, true);
  assert.equal(elements["refresh-error"].hidden, false);
  assert.equal(typeof elements["btn-retry-refresh"].listeners.click, "function");

  await elements["btn-retry-refresh"].listeners.click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(elements["refresh-error"].hidden, true);
  assert.equal(attempts, 4);
});

test("audit refresh failure is visible and its retry reloads events", async () => {
  let attempts = 0;
  const elements = loadAdmin({
    fetch: async () => ++attempts === 1
      ? { ok: false, status: 503 }
      : ok({ entries: [] }),
  });
  await new Promise((resolve) => setImmediate(resolve));

  assert.equal(elements["audit-log-error"].hidden, false);
  await elements["btn-retry-audit"].listeners.click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(elements["audit-log-error"].hidden, true);
  assert.equal(attempts, 2);
});

test("namespace refresh failure is visible and its retry reloads namespaces", async () => {
  let attempts = 0;
  const elements = loadAdmin({
    fetch: async (url, options) => {
      switch (++attempts) {
        case 1: return ok({ entries: [] });
        case 2: return ok({});
        case 3: throw new TypeError("offline");
        case 4: return ok({ entries: [] });
        case 5: return ok({ namespaces: [] });
        default: return ok({ entries: [] });
      }
    },
  });
  elements["ns-slug"].value = "team-ops";
  await elements["ns-form"].listeners.submit({ preventDefault() {} });

  assert.equal(elements["refresh-error"].hidden, false);
  await elements["btn-retry-refresh"].listeners.click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(elements["refresh-error"].hidden, true);
  assert.equal(attempts, 6);
});

test("malformed namespace refresh preserves the current list and exposes retry", async () => {
  let attempts = 0;
  const current = {
    namespace: {
      slug: "existing", read_policy: "tailnet", edit_policy: "owner_only",
      owner_login: "owner@example.com", allowlist: [], show_health_dots: false,
    },
    status: { state: "running" },
    can_manage: true,
  };
  const elements = loadAdmin({
    fetch: async () => {
      switch (++attempts) {
        case 1: return ok({ entries: [] });
        case 2: return ok({});
        case 3: return ok({});
        default: return ok({ entries: [] });
      }
    },
    namespaces: [current],
  });
  const currentCard = elements["namespaces-list"].children[0];
  elements["ns-slug"].value = "new";
  await elements["ns-form"].listeners.submit({ preventDefault() {} });

  assert.equal(elements["namespaces-list"].children[0], currentCard);
  assert.equal(elements["refresh-error"].hidden, false);
});

test("audit response without entries reports refresh failure instead of empty log", async () => {
  let attempts = 0;
  const elements = loadAdmin({
    fetch: async () => ++attempts === 1 ? ok({}) : ok({ entries: [] }),
  });
  await new Promise((resolve) => setImmediate(resolve));

  assert.equal(elements["audit-log-error"].hidden, false);
  assert.equal(elements["audit-log-list"].children.length, 0);
  await elements["btn-retry-audit"].listeners.click();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(elements["audit-log-error"].hidden, true);
  assert.equal(elements["audit-log-list"].children.length, 1);
});

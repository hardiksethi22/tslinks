const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

function renderDemo(search, savedState) {
  const nav = {
    children: [
      { textContent: "homelab", className: "ns-switch-link active", attributes: { "aria-current": "page" } },
      { textContent: "personal", className: "ns-switch-link", attributes: {} },
    ],
    replaceChildren(...children) { this.children = children; },
  };
  const bootstrap = { textContent: "" };
  const document = {
    body: { dataset: { demoPage: "dashboard" } },
    getElementById(id) { return id === "tslinks-bootstrap" ? bootstrap : null; },
    querySelector(selector) { return selector === ".ns-switcher" ? nav : null; },
    createElement() {
      return {
        attributes: {},
        setAttribute(name, value) { this.attributes[name] = value; },
      };
    },
    addEventListener() {},
  };
  const window = {
    location: { search, origin: "https://demo.test" },
    localStorage: {
      getItem() { return savedState ? JSON.stringify(savedState) : null; },
      setItem() {},
    },
    fetch() { throw new Error("unexpected real fetch"); },
  };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, "../../demo/mock-fetch.js"), "utf8"), {
    document, window, URLSearchParams, URL, Response,
  });
  return { nav, bootstrap: JSON.parse(bootstrap.textContent), fetch: window.fetch };
}

test("demo highlights the namespace selected in the URL", () => {
  const { nav, bootstrap } = renderDemo("?ns=personal");
  assert.equal(bootstrap.namespace.slug, "personal");
  assert.deepEqual(nav.children.filter(link => link.className.includes("active")).map(link => link.textContent), ["personal"]);
  assert.equal(nav.children[1].attributes["aria-current"], "page");
  assert.equal(nav.children[0].attributes["aria-current"], undefined);
});

test("demo selector reflects saved and renamed namespaces", () => {
  const state = {
    version: 2,
    activeNamespace: "work",
    namespaces: [
      { slug: "work", display_name: "Work", links: [] },
      { slug: "personal", display_name: "Personal", links: [] },
    ],
  };
  const { nav } = renderDemo("", state);
  assert.deepEqual(nav.children.map(link => link.textContent), ["work", "personal"]);
  assert.equal(nav.children[0].href, "./index.html?ns=work");
  assert.equal(nav.children[0].attributes["aria-current"], "page");
});

test("demo mocks the audit endpoint instead of throwing", async () => {
  const { fetch } = renderDemo("");
  const resp = await fetch("/.api/audit?limit=50");
  assert.equal(resp.status, 200);
  assert.deepEqual(await resp.json(), { entries: [] });
});

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

test("creating a missing link reports connection failures and permits retry", async () => {
  let submit;
  const elements = {
    "create-missing-form": { addEventListener: (_, handler) => { submit = handler; } },
    "cm-short": { value: "photos" },
    "cm-target": { value: "https://example.com" },
    "cm-title": { value: "" },
    "cm-append": { checked: false },
    "cm-error": { hidden: true, textContent: "" },
    "cm-submit": { disabled: false },
  };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, "static/create.js"), "utf8"), {
    document: { getElementById: (id) => elements[id] },
    fetch: async () => { throw new Error("offline"); },
    window: { location: {} },
  });

  await submit({ preventDefault() {} });
  assert.equal(elements["cm-error"].hidden, false);
  assert.match(elements["cm-error"].textContent, /connect|network/i);
  assert.equal(elements["cm-submit"].disabled, false);
});

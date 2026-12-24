const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { JSDOM } = require("jsdom");

test("production entry signs in and loads Fleet with separate terminal assets", async (t) => {
  const dir = path.resolve(__dirname, "../web/static");
  const html = fs
    .readFileSync(path.join(dir, "index.html"), "utf8")
    .replace("<script ", '<script nonce="fixture" ');
  const dom = new JSDOM(html, {
    url: "https://local.test",
    pretendToBeVisual: true,
  });
  const { window } = dom;
  t.after(() => window.close());
  for (const key of [
    "window",
    "Document",
    "document",
    "location",
    "SVGElement",
    "HTMLElement",
    "Element",
    "Node",
    "Option",
    "FormData",
    "MutationObserver",
    "localStorage",
    "self",
    "requestAnimationFrame",
    "cancelAnimationFrame",
  ])
    globalThis[key] = window[key];
  window.scrollTo = () => {};
  globalThis.matchMedia = window.matchMedia = () => ({
    addEventListener() {},
    removeEventListener() {},
    addListener() {},
    removeListener() {},
  });
  globalThis.ResizeObserver = class {
    observe() {}
    disconnect() {}
  };
  globalThis.setInterval = () => 0;
  const requests = [];
  globalThis.fetch = async (url, options) => {
    requests.push(url);
    const endpoint = url.replace("/api/v1/", "").split("?")[0];
    const data = {
      "auth/login": {},
      "auth/logout": {},
      servers: [{ id: "test", name: "Fixture", online: true }],
      "fleet/history": { reports: {} },
      "fleet/resources": {},
      audit: [],
      "servers/test/remote": { terminal: false },
    };
    return {
      status: endpoint === "auth/session" ? 401 : 200,
      ok: !!data[endpoint],
      json: async () => data[endpoint] || {},
    };
  };
  const wait = async (fn) => {
    for (let i = 0; i < 150; ++i) {
      if (fn()) return;
      await new Promise((r) => setTimeout(r, 10));
    }
    throw Error("Timed out: " + document.body.textContent.slice(-300));
  };
  const entry = html.match(/src="\/static\/([^"]+\.js)"/)[1];
  await import(path.join(dir, entry));
  await wait(() => document.querySelector("#loginform"));
  const form = document.querySelector("#loginform");
  form.elements.password.value = "mock";
  form.elements.otp.value = "123456";
  form.requestSubmit();
  await wait(() => document.querySelector(".resources tbody button"));
  assert(!document.querySelector('link[href*="Terminal-"]'));
  assert(!requests.some((u) => u.endsWith("remote")));
  assert.equal(document.querySelector(".phone-tabs [aria-current]").textContent.trim(), "Fleet");
  document.querySelector("#more").click();
  await wait(() => document.querySelector("#app.open"));
  document.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Escape" }));
  await wait(() => !document.querySelector("#app.open"));
  document.querySelector("#theme").click();
  assert.equal(localStorage.getItem("vermon.theme"), "light");
  window.HTMLCanvasElement.prototype.getContext = () => null;
  document.querySelectorAll(".phone-tabs button")[3].click();
  await wait(() => document.querySelector('link[href*="Terminal-"]'));
  document
    .querySelector('link[href*="Terminal-"]')
    .dispatchEvent(new window.Event("load"));
  await wait(
    () =>
      document.querySelector(".xterm") &&
      requests.some((u) => u.endsWith("/remote")),
  );
  assert(document.querySelector(".xterm style[nonce]")?.nonce === "fixture");
  document.querySelector("#logout").click();
  await wait(() => document.querySelector("#loginform"));
  assert(!document.querySelector("#app"));
});

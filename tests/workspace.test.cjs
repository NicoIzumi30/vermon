const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const { JSDOM } = require("jsdom");
const settle = async () => {
  await new Promise((resolve) => setImmediate(resolve));
};
async function waitFor(fn) {
  for (let i = 0; i < 150; i++) {
    if (fn()) return;
    await new Promise((r) => setTimeout(r, 10));
  }
  throw Error("Timed out: " + document.body.textContent.slice(-550));
}
test("navigate all dashboard views, service confirmation, file listing, SQL browsing, disconnect and expiry", async (t) => {
  const directory = fs.mkdtempSync(
    path.join(require("os").tmpdir(), "vermon-test-"),
  );
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  const { build } = await import("vite");
  await build({
    logLevel: "error",
    build: { outDir: directory, cssCodeSplit: false },
    plugins: [
      {
        name: "terminal-fixture",
        enforce: "pre",
        resolveId(id) {
          if (["@xterm/xterm", "@xterm/addon-fit"].includes(id))
            return "\0mock:" + id;
        },
        load(id) {
          if (id.startsWith("\0mock:"))
            return "export default globalThis.terminalFixture";
        },
      },
    ],
  });
  const html = fs.readFileSync(path.join(directory, "index.html"), "utf8");
  const dom = new JSDOM(html, {
    url: "https://local.test",
    pretendToBeVisual: true,
  });
  const { window } = dom,
    { document } = window;
  window.scrollTo = () => {};
  window.HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  window.HTMLDialogElement.prototype.close = function () {
    this.open = false;
    this.dispatchEvent(new window.Event("close"));
  };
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
  ])
    globalThis[key] = window[key];
  const ids = new Proxy({}, { get: (_, k) => document.getElementById(k) });
  const server = {
    id: "node-1",
    name: "West",
    online: true,
    last_seen: "2026-12-22T02:00:00Z",
  };
  const unit = {
    name: "nginx.service",
    description: "Web server",
    load: "loaded",
    active: "active",
    sub: "running",
    control: true,
  };
  const command = (output) => ({ ok: true, output });
  const responses = {
    "auth/session": { ok: true },
    servers: [server, { ...server, id: "node-2", name: "East" }],
    "fleet/resources": { "node-1": { cpu: { percent: 25, capacity: 2 } } },
    "fleet/history": { start: "2026-12-01", step: 75000, reports: {} },
    overview: {
      points: [
        { host: "node", ip: "100.64.0.1", cpu: { percent: 25, capacity: 2 } },
      ],
      events: [],
    },
    services: { ...server, ok: true, units: [unit] },
    "monitor/processes": {
      ...server,
      processes: command(
        " PID USER %CPU %MEM COMMAND\n 12 app 45.1 23.2 web worker",
      ),
    },
    "monitor/security": {
      ...server,
      listening_ports: command("tcp LISTEN 0 128 127.0.0.1:80 0.0.0.0:*"),
    },
    workspace: {
      sessions: 1,
      origin: "https://local.test",
      channels: { Telegram: false, FCM: false },
    },
    audit: [
      {
        server_id: server.id,
        message: "terminal.open",
        created_at: server.last_seen,
      },
    ],
    alerts: [],
    remote: {
      ssh_user: "test-user",
      start_dir: "/home/test-user",
      terminal: true,
      service_key: true,
    },
    control: true,
    "files/browse": {
      path: "/home/app",
      entries: [{ name: "folder", directory: true }],
    },
  };
  const longValue = "  original value · " + "abc".repeat(50) + "\nend  ";
  const requests = [];
  let failPage = false;
  let expired = false,
    closed = 0;
  async function fetch(url, options = {}) {
    const key = url
      .split("?")[0]
      .replace(/^\/api\/v1\/(servers\/node-[12]\/)?/, "");
    const body = options.body ? JSON.parse(options.body) : null;
    requests.push({ key, body, url });
    let data = responses[key];
    if (key === "database/query")
      data = {
        columns: ["name"],
        rows: [[body.sql === "SHOW DATABASES" ? "demo" : "example"]],
      };
    if (
      body?.sql?.startsWith("SELECT * FROM") &&
      body.sql.includes("LIMIT 26")
    ) {
      if (failPage) throw Error("Network interrupted");
      data.rows = Array.from({ length: 26 }, (_, i) => [
        i === 1 ? longValue : "entry-" + i,
      ]);
    }
    if (data === undefined) throw Error("Unexpected request " + url);
    return {
      ok: !expired,
      status: expired ? 401 : 200,
      json: async () =>
        structuredClone(expired ? { error: "unauthorized" } : data),
    };
  }
  const terms = [],
    sockets = [];
  class Terminal {
    constructor(options) {
      this.options = options;
      terms.push(this);
      this.output = [];
    }
    focus() {}
    write(data) {
      this.output.push(data);
    }

    loadAddon() {}
    open() {}
    onData(fn) {
      this.input = fn;
      return { dispose() {} };
    }
    dispose() {}
    reset() {}
  }
  const FitAddon = {
    FitAddon: class {
      fit() {}
    },
  };
  let tick;
  Object.assign(globalThis, {
    fetch,
    terminalFixture: { Terminal, ...FitAddon },
    matchMedia: (query) => ({ matches: query === "(max-width: 700px)", addEventListener() {}, removeEventListener() {} }),
    ResizeObserver: class {
      observe() {}
      disconnect() {}
    },
    TextEncoder,
    WebSocket: class {
      constructor(url) {
        this.url = url;
        this.sent = [];
        this.bufferedAmount = 0;
        sockets.push(this);
      }
      open() {
        this.readyState = 1;
        this.onopen();
      }
      send(value) {
        this.sent.push(value);
      }

      close() {
        closed++;
      }
    },
    cancelAnimationFrame() {},
    setInterval(fn) {
      tick = fn;
      return fn;
    },
    clearInterval() {
      tick = null;
    },
  });
  const entry = html.match(/src="\/static\/([^"]+\.js)"/)[1];
  await import(path.join(directory, entry));
  const nodes = () => [...ids.content.querySelectorAll("*")];
  const find = (text) =>
    nodes().find(
      (n) => n.localName === "button" && n.textContent.trim() === text,
    ) || nodes().find((n) => n.textContent.trim() === text);
  const goto = async (i) => {
    const old = ids.content;
    ids.nav.querySelectorAll("button")[i].click();
    await waitFor(
      () => ids.content && ids.content !== old && ids.content.children.length,
    );
    await settle();
    assert.equal(ids.result.textContent, "", ids.title.textContent);
  };
  await waitFor(() => ids.content && find("25%"));
  assert(find("25%"));
  await goto(1);
  assert(find("100.64.0.1"));
  await goto(2);
  find("Stop").click();
  assert(!requests.some((x) => x.key === "control"));
  ids.content
    .querySelector("form")
    .dispatchEvent(new window.Event("submit", { cancelable: true }));
  await settle();
  assert.deepEqual(requests.at(-1).body, {
    unit: "nginx.service",
    action: "stop",
  });
  await goto(3);
  assert(find("web worker"));
  await goto(4);
  ids.content
    .querySelector("form")
    .dispatchEvent(new window.Event("submit", { cancelable: true }));
  await settle();
  await goto(5);
  assert.equal(closed, 1);
  assert.equal(sockets.length, 2);
  const first = sockets[1];
  assert(first.url.endsWith("/servers/node-1/terminal"));
  first.open();
  find("+ New tab").click();
  await settle();
  await settle();
  const second = sockets[2];
  second.open();
  first.onmessage({ data: "background" });
  second.onmessage({ data: "foreground" });
  assert.equal(terms[0].options.fontSize, 12);
  assert.deepEqual(terms[0].output, ["background"]);
  assert.deepEqual(terms[1].output, ["foreground"]);
  const before = first.sent.length;
  terms[0].input("inactive");
  assert.equal(first.sent.length, before);
  terms[1].input("active");
  assert.equal(new TextDecoder().decode(second.sent.at(-1)), "active");
  find("node-1 · 1").click();
  await settle();
  assert.equal(closed, 1);
  ids.server.value = "node-2";
  ids.server.dispatchEvent(new window.Event("change"));
  await settle();
  assert(sockets[3].url.endsWith("/servers/node-2/terminal"));
  find("node-1 · 1").click();
  await settle();
  assert.equal(ids.server.value, "node-1");
  find("Disconnect").click();
  await settle();
  assert.equal(closed, 2);
  find("Reconnect").click();
  await settle();
  await settle();
  assert.equal(sockets.length, 5);
  find("+ New tab").click();
  await settle();
  assert.equal(find("+ New tab").disabled, true);
  await settle();
  find("×").click();
  await settle();
  assert.equal(closed, 3);
  find("+ New tab").click();
  await Promise.resolve();
  const pending = find("node-1 · 5");
  pending.parentElement.children[1].click();
  await settle();
  await settle();
  assert.equal(sockets.length, 6);
  await goto(6);
  assert.equal(closed, 6);

  await find("Refresh databases").click();
  await settle();
  assert(
    nodes().some((n) => String(n.textContent).startsWith("1 tables / views")),
  );
  await find("example").click();
  await settle();
  assert.equal(
    requests.at(-1).body.sql,
    "SELECT * FROM `example` LIMIT 26 OFFSET 0",
  );
  assert.equal(ids.content.querySelector(".db-toggle").getAttribute("aria-expanded"), "false");
  find("Show explorer").click();
  await settle();
  assert(ids.content.querySelector(".db-browser:not(.db-collapsed)"));
  const firstRow = ids.content.querySelector('[aria-label="Inspect row 1"]');
  let copied;
  Object.defineProperty(window.navigator, "clipboard", {
    value: {
      writeText: async (text) => {
        copied = text;
      },
    },
  });
  const clipped = ids.content.querySelectorAll(".db-value span")[1];
  Object.defineProperties(clipped, {
    scrollWidth: { value: 900 },
    clientWidth: { value: 230 },
  });
  clipped.click();
  await settle();
  assert.equal(copied, longValue);
  assert.equal(
    ids.content.querySelector(".db-copy-note").textContent,
    "Copied",
  );
  assert(!ids.content.querySelector(".db-detail"));
  firstRow.click();
  await settle();
  assert.equal(
    ids.content.querySelector(".db-detail dd").textContent,
    "entry-0",
  );
  const local = ids.content.querySelector('[aria-label="Filter loaded rows"]');
  const count = requests.length;
  local.value = "entry-22";
  local.dispatchEvent(new window.Event("input"));
  await settle();
  assert.equal(ids.content.querySelectorAll(".db-data tbody tr").length, 1);
  assert.equal(requests.length, count);
  local.value = "";
  local.dispatchEvent(new window.Event("input"));
  await settle();
  failPage = true;
  find("Next").click();
  await settle();
  assert.match(requests.at(-1).body.sql, /OFFSET 25/);
  assert.equal(
    ids.content.querySelector(".db-error span").textContent,
    "Network interrupted",
  );
  assert(ids.content.querySelector('[aria-label="Inspect row 1"]'));
  failPage = false;
  find("Next").click();
  await settle();
  assert(ids.content.querySelector('[aria-label="Inspect row 26"]'));
  await find("name ↕").click();
  await settle();
  assert.match(requests.at(-1).body.sql, /ORDER BY `name` ASC/);
  await find("Search").click();
  await settle();
  nodes().find((n) => n.placeholder === "Search value").value = "O'Neil";
  nodes()
    .find((n) => n.placeholder === "Search value")
    .dispatchEvent(new window.Event("input"));
  find("+ Add condition").click();
  await settle();
  const rows = ids.content.querySelectorAll(".db-condition");
  assert.equal(rows.length, 2);
  const operator = rows[1].querySelectorAll("select")[1];
  operator.value = "IS NOT NULL";
  operator.dispatchEvent(new window.Event("change"));
  await settle();
  assert(rows[1].querySelector("input").disabled);
  await find("Go").click();
  await settle();
  assert.match(requests.at(-1).body.sql, /LOCATE\(\?, `name`\)/);
  assert.match(requests.at(-1).body.sql, /AND `name` IS NOT NULL/);
  assert.deepEqual(requests.at(-1).body.args, ["O'Neil"]);
  await find("Structure").click();
  await settle();
  assert.equal(requests.at(-1).body.sql, "SHOW FULL COLUMNS FROM `example`");
  await find("Indexes").click();
  await settle();
  assert.equal(requests.at(-1).body.sql, "SHOW INDEX FROM `example`");
  await find("SQL").click();
  await settle();
  assert(find("Run SQL"));
  const editor = ids.content.querySelector(".sql-editor");
  editor.value = "SELECT 123; SELECT 456";
  editor.dispatchEvent(new window.Event("input"));
  editor.setSelectionRange(0, 10);
  const beforeRun = requests.length;
  const runSQL = find("Run SQL");
  runSQL.click();
  runSQL.click();
  await settle();
  assert.equal(requests.length, beforeRun + 1);
  assert.equal(requests.at(-1).body.sql, "SELECT 123");
  assert.equal(requests.at(-1).body.database, "demo");
  assert(ids.content.querySelector(".db-data"));
  editor.setSelectionRange(12, 22);
  editor.dispatchEvent(
    new window.KeyboardEvent("keydown", { key: "Enter", ctrlKey: true }),
  );
  await settle();
  assert.equal(requests.at(-1).body.sql, "SELECT 456");

  await goto(7);
  assert(
    requests.some(
      (r) =>
        r.key === "files/browse" && r.url.includes("path=%2Fhome%2Ftest-user"),
    ),
  );
  ids.content
    .querySelector("form")
    .dispatchEvent(new window.Event("submit", { cancelable: true }));
  await settle();
  await settle();
  assert(find("folder"));
  responses["files/browse"] = {
    path: "/home/app/folder",
    entries: [
      {
        name: "archive.bin",
        size: 2 ** 32,
        directory: false,
        mode: "-rw-------",
      },
    ],
  };
  find("folder").click();
  await settle();
  assert.match(requests.at(-1).url, /path=%2Fhome%2Fapp%2Ffolder/);
  const transfers = [];
  globalThis.XMLHttpRequest = class {
    upload = {};
    open(method, url) {
      this.method = method;
      this.url = url;
    }
    send(file) {
      transfers.push([this.method, this.url, file.name]);
      this.upload.onprogress({ loaded: file.size });
      this.status = 200;
      queueMicrotask(() => this.onload());
    }
  };
  assert(!ids.content.querySelector(".sf-local"));
  const actions = ids.content.querySelector('[aria-label="Actions for archive.bin"]');
  actions.click();
  await settle();
  assert.equal(actions.getAttribute("aria-expanded"), "true");
  actions.click();
  find("Show local").click();
  await settle();
  assert.equal(actions.getAttribute("aria-expanded"), "false");
  const localPicker = ids.content.querySelector(".sf-local input[type=file]");
  const files = [
    new window.File(["abc"], "one file.txt"),
    new window.File(["def"], "two.txt"),
  ];
  Object.defineProperty(files[0], "size", { value: 2 ** 32 });
  Object.defineProperty(localPicker, "files", { value: files });
  localPicker.dispatchEvent(new window.Event("change"));
  await settle();
  find("Upload →").click();
  await settle();
  assert.equal(transfers.length, 2);
  assert.deepEqual(transfers[0], [
    "PUT",
    "/api/v1/servers/node-1/files/upload?path=%2Fhome%2Fapp%2Ffolder%2Fone+file.txt",
    "one file.txt",
  ]);
  assert.equal(ids.content.querySelectorAll(".sf-job").length, 2);
  let download;
  window.HTMLAnchorElement.prototype.click = function () {
    download = this.href;
  };
  find("Download").click();
  await settle();
  assert.match(
    download,
    /files\/download\?path=%2Fhome%2Fapp%2Ffolder%2Farchive.bin/,
  );
  assert(find("Sent to browser"));
  find("Delete").click();
  await settle();
  assert(!requests.some((r) => r.key === "files/delete"));
  find("Cancel").click();
  await settle();
  ids.content.querySelector('[aria-label="Back"]').click();
  await settle();
  assert.match(requests.at(-1).url, /path=%2Fhome%2Fapp$/);

  await goto(8);
  assert(find("127.0.0.1:80"));
  await goto(9);
  assert(find("Active sessions"));
  await goto(10);
  assert(find("terminal.open"));
  await goto(11);
  assert(find("Telegram"));
  await goto(12);
  assert(find("Save connection"));
  responses["installer"] = { command: "curl fixture", code: "private-fixture" };
  ids.content.querySelector('.installer input[type="checkbox"]').click();
  find("Get GitHub install command").click();
  await settle();
  assert.equal(requests.at(-1).key, "installer");
  assert.match(requests.at(-1).url, /installer\?format=github/);
  assert.equal(requests.at(-1).body.token, "");
  assert.equal(requests.at(-1).body.root, true);
  assert(find("Copy setup code"));
  assert.equal(
    ids.content.querySelector(".installer textarea").value,
    "curl fixture",
  );
  assert(nodes().some((n) => n.value === "test-user"));
  assert(nodes().some((n) => n.value === "/home/test-user"));
  ids.content
    .querySelector("form")
    .dispatchEvent(new window.Event("submit", { cancelable: true }));
  await settle();
  await waitFor(() => find("Save connection"));
  const saved = requests.find((x) => x.key === "remote" && x.body)?.body;
  assert.equal(saved.ssh_user, "test-user");
  assert.equal(saved.start_dir, "/home/test-user");
  assert.equal(saved.workspace_key, "");
  assert.equal(saved.db_auth, "password");
  const mode = nodes().find(
    (n) => n.localName === "select" && n.value === "password",
  );
  const secret = nodes().find((n) => n.type === "password");
  secret.value = "old";
  secret.dispatchEvent(new window.Event("input"));
  mode.value = "socket";
  mode.dispatchEvent(new window.Event("change"));
  await settle();
  assert.equal(secret.value, "");
  assert.equal(secret.parentElement.hidden, true);
  const key = nodes().find((n) => n.localName === "textarea" && n.required);
  key.value = "simulated-db-key";
  key.dispatchEvent(new window.Event("input"));
  ids.content
    .querySelector("form")
    .dispatchEvent(new window.Event("submit", { cancelable: true }));
  await settle();
  const socketSettings = requests
    .filter((r) => r.key === "remote" && r.body)
    .at(-1).body;
  assert.equal(socketSettings.database_key, "simulated-db-key");
  assert.equal(socketSettings.db_auth, "socket");
  assert.equal(socketSettings.db_password, "");
  responses.remote.db_auth = "socket";
  responses.remote.database = true;
  const beforeAuto = requests.filter(
    (r) => r.body?.sql === "SHOW DATABASES",
  ).length;
  await goto(6);
  assert.equal(
    requests.filter((r) => r.body?.sql === "SHOW DATABASES").length,
    beforeAuto + 1,
  );
  assert(
    nodes().some((n) => String(n.textContent).startsWith("1 tables / views")),
  );

  await goto(0);
  expired = true;
  await tick();
  await settle();
  assert.equal(ids.app, null);
  assert(ids.login);
  assert.equal(tick, null);
});

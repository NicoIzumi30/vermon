<script setup>
import {
  shallowReactive,
  shallowRef,
  onMounted,
  onBeforeUnmount,
  nextTick,
  watch,
} from "vue";
import { api, state } from "../state";
import { usePage } from "../page";
import ConnectionNote from "../ConnectionNote.vue";
import xterm from "@xterm/xterm";
import fit from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
const { Terminal } = xterm,
  { FitAddon } = fit;

const { show } = usePage();
const phone = matchMedia("(max-width: 700px)");
const tabs = shallowReactive([]),
  active = shallowRef();
let serial = 0;
function setTabState(tab, status, kind = "idle") {
  Object.assign(tab, { status, kind });
}
function activate(tab) {
  active.value = tab;
  if (!tab) return;
  state.server = tab.id;
  nextTick(() => {
    if (tab.dead || active.value !== tab) return;
    tab.label?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    tab.resize?.();
    tab.term.focus();
  });
}
function destroy(tab) {
  tab.dead = true;
  disconnect(tab);
  tab.observer?.disconnect();
  tab.input?.dispose();
  tab.term.dispose();
}
function close(tab) {
  const i = tabs.indexOf(tab);
  if (i < 0) return;
  tabs.splice(i, 1);
  destroy(tab);
  if (active.value === tab) activate(tabs[i] || tabs.at(-1));
}
function clear() {
  active.value.term.clear();
  active.value.term.focus();
}
const phoneKeys = [
  ["Esc", "\x1b", "Escape"], ["Tab", "\t", "Tab"],
  ["←", "\x1b[D", "Left"], ["↑", "\x1b[A", "Up"],
  ["↓", "\x1b[B", "Down"], ["→", "\x1b[C", "Right"],
];
function sendKey(sequence) {
  const t = active.value;
  if (t?.ws?.readyState === 1 && t.ws.bufferedAmount < 262144) {
    t.ws.send(new TextEncoder().encode(sequence));
    t.term.focus();
  }
}
function disconnect(tab) {
  tab.attempt++;
  tab.loading = false;
  const ws = tab.ws;
  tab.ws = null;
  ws?.close();
  setTabState(tab, "Disconnected");
}
async function connect(tab) {
  if (tab.dead || tab.loading || tab.ws) return;
  tab.loading = true;
  const attempt = ++tab.attempt;
  const current = () => !tab.dead && attempt === tab.attempt;
  setTabState(tab, "Connecting…", "pending");
  try {
    const profile = await api(tab.base + "remote");
    if (!current()) return;
    tab.identity =
      (profile.ssh_user || "vermon-remote") +
      "@" +
      (profile.host || tab.id) +
      " · " +
      (profile.start_dir || "Home directory");
    tab.loading = false;
    if (!profile.terminal) {
      setTabState(
        tab,
        "Save an SSH key in Connection settings first.",
        "failed",
      );
      return;
    }
    tab.term.reset();
    const conn = new WebSocket(
      "wss://" + location.host + "/api/v1/" + tab.base + "terminal",
    );
    tab.ws = conn;
    conn.binaryType = "arraybuffer";

    let failed = false;
    conn.onopen = () => {
      if (!current()) return;
      setTabState(tab, "Connected", "connected");
      if (active.value === tab) {
        tab.resize();
        tab.term.focus();
      }
    };
    conn.onmessage = (e) => {
      if (current())
        tab.term.write(
          typeof e.data === "string" ? e.data : new Uint8Array(e.data),
        );
    };
    conn.onclose = () => {
      if (!current()) return;
      tab.ws = null;
      if (!failed) setTabState(tab, "Disconnected");
    };
    conn.onerror = async () => {
      if (!current()) return;
      failed = true;
      setTabState(tab, "Connection failed. Checking SSH…", "failed");
      try {
        await api(tab.base + "remote/check?mode=terminal", "POST", {});
        if (current())
          setTabState(
            tab,
            "SSH available. Check WebSocket forwarding and the four-session limit.",
            "failed",
          );
      } catch (e) {
        if (current()) setTabState(tab, e.message, "failed");
      }
    };
  } catch (e) {
    if (current()) {
      tab.loading = false;
      setTabState(tab, e.message, "failed");
    }
  }
}

function open(id) {
  if (!id) return;
  if (tabs.length >= 4) {
    state.server = active.value.id;
    show("Four tabs are open. Close a tab to switch servers.");
    return;
  }
  show("");
  const term = new Terminal({
    fontSize: phone.matches ? 12 : 15,
    cursorBlink: true,
    scrollback: 3000,
    theme: { background: "#101010", foreground: "#ededed" },
  });
  const tab = shallowReactive({
    id,
    title: id + " · " + ++serial,
    base: "servers/" + encodeURIComponent(id) + "/",
    term,
    attempt: 0,
    identity: id,
    status: "Connecting…",
    loading: true,
  });
  tabs.push(tab);
  active.value = tab;
}
function attach(tab, host) {
  if (!host || tab.host || tab.dead) return;
  tab.host = host;
  const term = tab.term,
    fit = new FitAddon();
  term.loadAddon(fit);
  term.open(host);
  tab.resize = () => {
    if (tab.dead || active.value !== tab || host.hidden) return;
    const size = phone.matches ? 12 : 15;
    if (term.options.fontSize !== size) term.options.fontSize = size;
    fit.fit();
    if (tab.ws?.readyState === 1)
      tab.ws.send(JSON.stringify({ rows: term.rows, cols: term.cols }));
  };
  tab.observer = new ResizeObserver(tab.resize);
  tab.observer.observe(host);
  tab.input = term.onData((data) => {
    if (
      active.value === tab &&
      tab.ws?.readyState === 1 &&
      tab.ws.bufferedAmount < 262144
    )
      tab.ws.send(new TextEncoder().encode(data));
  });

  tab.loading = false;
  if (active.value === tab) activate(tab);
  connect(tab);
}
watch(
  () => state.server,
  (id) => {
    if (active.value?.id === id) return;
    const tab = tabs.find((t) => t.id === id);
    if (tab) activate(tab);
    else open(id);
  },
);
onMounted(() => open(state.server));
onBeforeUnmount(() => tabs.forEach(destroy));
</script>
<template>
  <section id="content">
    <div class="panel ssh-workspace">
      <div class="ssh-strip">
        <div class="ssh-tabs">
          <div
            v-for="tab in tabs"
            :key="tab.title"
            :class="['ssh-tab', tab.kind, { selected: active === tab }]"
          >
            <button
              :ref="(el) => (tab.label = el)"
              :title="tab.status"
              :aria-pressed="active === tab"
              @click="activate(tab)"
            >
              {{ tab.title }}</button><button
              :aria-label="'Close ' + tab.title"
              @click="close(tab)"
            >
              ×
            </button>
          </div>
        </div>
        <button :disabled="tabs.length >= 4" @click="open(state.server)">
          + New tab
        </button>
      </div>
      <div v-if="active" class="terminal-controls">
        <span role="status">{{ active.status }}</span
        ><button
          :disabled="active.loading"
          @click="active.ws ? disconnect(active) : connect(active)"
        >
          {{ active.ws ? "Disconnect" : "Reconnect" }}</button
        ><button @click="clear">Clear</button
        ><button :disabled="active.ws?.readyState !== 1" @click="sendKey('\x03')">
          Ctrl+C
        </button>
      </div>
      <p v-else>No open sessions. Choose New tab to connect.</p>
      <div
        v-for="tab in tabs"
        :key="tab.title"
        :ref="(node) => attach(tab, node)"
        :hidden="active !== tab"
        class="terminal-host"
      />
      <div v-if="active" class="phone-keys" role="group" aria-label="Terminal keys">
        <button v-for="[title, code, label] in phoneKeys" :key="label"
          :aria-label="label" :disabled="active.ws?.readyState !== 1"
          @pointerdown.prevent @click="sendKey(code)">{{ title }}</button>
      </div>
    </div>
    <ConnectionNote :text="active?.identity || 'SSH terminal'" />
  </section>
</template>

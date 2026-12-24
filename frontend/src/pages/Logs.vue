<script setup>
import { ref, watch, nextTick, onBeforeUnmount } from "vue";
import { usePage } from "../page";
import { exportBlob } from "../widgets";
import ConnectionNote from "../ConnectionNote.vue";
const { base } = usePage();
const type = ref("unit"),
  source = ref(""),
  query = ref(""),
  level = ref(""),
  status = ref("Disconnected"),
  output = ref(),
  text = ref(""),
  busy = ref(false),
  paused = ref(false);
let buffer = "",
  frame = 0,
  socket = null;
function disconnect() {
  const old = socket;
  socket = null;
  old?.close();
  busy.value = false;
  status.value = "Disconnected";
}
onBeforeUnmount(() => {
  cancelAnimationFrame(frame);
  disconnect();
});
function draw() {
  if (!output.value) return;
  const node = output.value;
  const follow = node.scrollTop + node.clientHeight >= node.scrollHeight - 40;
  const filter = new RegExp(level.value, "i"),
    needle = query.value.toLowerCase();
  text.value = buffer
    .split("\n")
    .filter((line) => filter.test(line) && line.toLowerCase().includes(needle))
    .join("\n");
  if (follow) nextTick(() => (node.scrollTop = node.scrollHeight));
}
function clear() {
  text.value = buffer = "";
}
function save() {
  exportBlob(new Blob([text.value], { type: "text/plain" }), "vermon-logs.txt");
}
watch([query, level], draw);
watch(paused, (p) => {
  if (!p) draw();
});
function connect() {
  if (socket) return;
  const value = source.value.trim();
  if (
    type.value === "unit" &&
    value &&
    !/^[a-zA-Z0-9][a-zA-Z0-9_.@-]*\.service$/.test(value)
  ) {
    status.value = "Enter a full .service name.";
    return;
  }
  if (type.value === "file" && !value.startsWith("/")) {
    status.value = "Enter an absolute path.";
    return;
  }
  const ws = new WebSocket(
    "wss://" +
      location.host +
      "/api/v1/" +
      base +
      "logs?" +
      new URLSearchParams({ [type.value]: value }),
  );
  ws.binaryType = "arraybuffer";
  socket = ws;
  const decoder = new TextDecoder();
  busy.value = true;

  status.value = "Connecting…";
  buffer = "";
  paused.value = false;

  draw();
  ws.onopen = () => {
    if (socket === ws) status.value = "Connected";
  };
  ws.onmessage = (e) => {
    if (socket !== ws) return;
    buffer = (
      buffer +
      (typeof e.data === "string"
        ? e.data
        : decoder.decode(e.data, { stream: true }))
    ).slice(-200000);
    if (!paused.value && !frame)
      frame = requestAnimationFrame(() => {
        frame = 0;
        if (!paused.value) draw();
      });
  };
  let failed = false;
  ws.onerror = () => {
    failed = true;
  };
  ws.onclose = () => {
    if (socket === ws) {
      socket = null;
      status.value = failed
        ? "Connection failed. Check SSH access and source."
        : "Disconnected";
      busy.value = false;
    }
  };
}
</script>
<template>
  <section id="content">
    <section class="panel fleet-panel">
      <div class="fleet-head">
        <h2>Log stream</h2>
        <span role="status">{{ status }}</span>
      </div>
      <form class="log-controls" @submit.prevent="connect">
        <select
          v-model="type"
          :disabled="busy"
          aria-label="Source"
          @change="source = ''"
        >
          <option value="unit">Systemd unit</option>
          <option value="file">Log file</option>
        </select>
        <input
          v-model="source"
          :disabled="busy"
          aria-label="Unit name or file path"
          :required="type === 'file'"
          :placeholder="
            type === 'file' ? '/var/log/syslog' : 'All units or nginx.service'
          "
        />
        <button :disabled="busy">Connect</button
        ><button type="button" :disabled="!busy" @click="disconnect">
          Disconnect
        </button>
      </form>
      <div class="log-controls">
        <input
          type="search"
          v-model="query"
          placeholder="Search output"
          aria-label="Search output"
        />
        <select v-model="level" aria-label="Level">
          <option value="">All levels</option>
          <option value="error|fatal|fail|critical">Errors</option>
          <option value="warn">Warnings</option>
          <option value="info">Info</option>
        </select>
        <button @click="paused = !paused">
          {{ paused ? "Resume" : "Pause" }}</button><button @click="clear">
          Clear</button
        ><button @click="save">Export</button>
      </div>
      <pre ref="output" class="log-output" tabindex="0">{{ text }}</pre>
    </section>
    <ConnectionNote text="Live logs use the vermon-remote account." />
  </section>
</template>

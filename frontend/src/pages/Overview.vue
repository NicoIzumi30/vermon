<script setup>
import { ref, computed, shallowRef } from "vue";
import {
  api,
  state,
  routeTo,
  updateServerOptions,
  pages,
  paths,
} from "../state";
import { formatTime } from "../widgets";
import { pct, measures } from "../metrics.mjs";
import { usePage } from "../page";

const { id, base, read, active, poll, refreshing, live, ok, refresh } =
  usePage();
function uptimeLabel(seconds) {
  if (!seconds) return "—";
  const days = Math.floor(seconds / 86400),
    hours = Math.floor(seconds / 3600) % 24,
    minutes = Math.floor(seconds / 60) % 60;
  return (days ? days + "d " : "") + hours + "h " + minutes + "m";
}

const dialog = ref(),
  remove = ref(false),
  value = ref(""),
  saving = ref(false),
  error = ref("");
function serverDialog(host, deleting) {
  remove.value = deleting;
  value.value = deleting ? "" : host.name;
  error.value = "";
  dialog.value.showModal();
}
async function save() {
  if (saving.value || !active()) return;
  if (remove.value ? value.value !== id : !value.value.trim()) {
    error.value = remove.value
      ? "Enter the exact agent ID."
      : "Enter a server name.";
    return;
  }
  saving.value = true;
  try {
    const endpoint = base.slice(0, -1);
    if (remove.value) await api(endpoint + "?confirm=true", "DELETE");
    else await api(endpoint, "PATCH", { name: value.value.trim() });
    if (active()) {
      dialog.value.close();
      routeTo(remove.value ? 0 : 1);
    }
  } catch (e) {
    error.value = e.message;
  } finally {
    saving.value = false;
  }
}
const current = shallowRef({}),
  details = shallowRef();
const info = computed(() => {
  const host = current.value,
    data = details.value;
  const rate = host.online && data?.network;
  return [
    ["Operating system", data?.os],
    ["Hostname", data?.points?.at(-1)?.host],
    ["Tailscale IP", data?.points?.at(-1)?.ip],
    ["Agent ID", host.id],
    ["Agent version", data?.version],
    ["Uptime", host.online ? uptimeLabel(data?.uptime) : null],
    [
      "Network",
      rate
        ? "↓ " + rate[0].toFixed(2) + " / ↑ " + rate[1].toFixed(2) + " Mbps"
        : null,
    ],
    [
      "Last report",
      host.last_seen ? new Date(host.last_seen).toLocaleString() : "Never",
    ],
  ];
});
const cards = computed(() =>
  measures.map(([key, label, path]) => {
    const points = details.value?.points || [],
      online = current.value.online,
      x = points.at(-1)?.[key];
    let hint = online ? "Awaiting samples" : "Server offline";
    if (online && x)
      hint =
        key === "cpu"
          ? x.capacity + " vCPU"
          : ((x.capacity * x.percent) / 100 / 2 ** 30).toFixed(1) +
            " / " +
            (x.capacity / 2 ** 30).toFixed(1) +
            " GiB";

    const dots = [],
      parts = [];
    let joined = false;
    points.forEach((p, i) => {
      const v = p[key]?.percent;
      if (!Number.isFinite(v)) {
        joined = false;
        return;
      }
      const cx = 2 + (236 * i) / Math.max(1, points.length - 1),
        cy = 46 - v * 0.44;
      dots.push({ cx, cy, v });
      parts.push((joined ? "L" : "M") + cx + " " + cy);
      joined = true;
    });
    return {
      key,
      path,
      label:
        key === "cpu" ? "CPU usage" : label[0].toUpperCase() + label.slice(1),
      value: online && x ? pct(x.percent) : "—",
      hint,
      dots,
      line: parts.join(" "),
    };
  }),
);
poll(async ({ passive, resources }) => {
  const servers = await read("servers", passive);
  if (!active()) return;
  const host = servers.find((s) => s.id === id);
  updateServerOptions(servers);
  if (!host) return routeTo(0);
  const changed = current.value.online !== host.online;
  current.value = host;
  state.title = host.name;
  state.subtitle =
    (host.online ? "Online" : "Offline") + " · " + id + " · Last 24 samples";
  if (!details.value || resources || changed) {
    try {
      details.value = await read(base + "overview", passive);
    } catch (e) {
      details.value = null;
      throw e;
    }
  }
  if (active()) {
    state.result = "";
    ok.value = true;
    live.value = "Live · " + new Date().toLocaleTimeString();
  }
});
</script>
<template>
  <section id="content">
    <Teleport to="#actions"
      ><span class="fleet-live" :class="{ current: ok }">{{ live }}</span
      ><button class="refresh" :disabled="refreshing" @click="refresh">
        Refresh</button
      ><button :disabled="!current.id" @click="serverDialog(current, false)">
        Edit server</button
      ><button
        class="remove-server"
        :disabled="!current.id"
        @click="serverDialog(current, true)"
      >
        Remove
      </button></Teleport
    >
    <dialog
      ref="dialog"
      aria-labelledby="server-dialog"
      @cancel="saving && $event.preventDefault()"
    >
      <form @submit.prevent="save">
        <h2 id="server-dialog">
          {{ remove ? "Remove server" : "Edit server" }}
        </h2>
        <p v-if="remove">
          Removing {{ current.name }} permanently deletes its registration,
          telemetry and remote configuration. The machine itself stays running.
        </p>
        <label
          >{{ remove ? "Type " + id + " to confirm" : "Server name"
          }}<input v-model="value" maxlength="255" required
        /></label>
        <p role="alert">{{ error }}</p>
        <button :class="{ danger: remove }" :disabled="saving">
          {{ remove ? "Remove server" : "Save changes" }}</button
        ><button type="button" :disabled="saving" @click="dialog.close()">
          Cancel
        </button>
      </form>
    </dialog>
    <div class="metrics server-metrics">
      <article v-for="c in cards" :key="c.key">
        <svg viewBox="0 0 24 24"><path :d="c.path" /></svg
        ><span>{{ c.label }}</span
        ><strong>{{ c.value }}</strong>
        <p>{{ c.hint }}</p>
        <svg
          v-if="c.dots.length"
          viewBox="0 0 240 48"
          preserveAspectRatio="none"
          :class="['trend', c.key]"
          role="img"
          :aria-label="c.label"
        >
          <circle v-for="d in c.dots" :key="d.cx" :cx="d.cx" :cy="d.cy" r="1.7">
            <title>{{ pct(d.v) }}</title>
          </circle>
          <path :d="c.line" />
        </svg>
      </article>
    </div>
    <div class="server-columns">
      <section class="panel">
        <h2>System information</h2>
        <dl>
          <div v-for="[label, value] in info" :key="label">
            <dt>{{ label }}</dt>
            <dd>{{ value || "—" }}</dd>
          </div>
        </dl>
      </section>
      <section class="panel">
        <h2>Quick actions</h2>
        <div class="shortcuts">
          <button v-for="i in [5, 4, 2, 7, 6, 8]" :key="i" @click="routeTo(i)">
            <svg viewBox="0 0 24 24"><path :d="paths[i]" /></svg>{{ pages[i] }}
          </button>
        </div>
      </section>
    </div>
    <section class="panel">
      <h2>Recent events</h2>
      <div class="activity">
        <p v-if="!details?.events?.length">
          {{
            details?.events
              ? "No events recorded."
              : refreshing
                ? "Loading events…"
                : "Events unavailable."
          }}
        </p>
        <div v-for="(e, i) in details?.events" :key="i" class="event">
          <b>{{ e.kind }}</b
          ><span>{{ e.message }}</span
          ><time>{{ formatTime(e.at * 1000) }}</time>
        </div>
      </div>
    </section>
  </section>
</template>

<script setup>
import Installer from "../Installer.vue";
import { ref, computed, shallowRef } from "vue";
import { api, state, routeTo, updateServerOptions, paths } from "../state";
import { formatTime } from "../widgets";
import { pct, weighted, measures } from "../metrics.mjs";
import { usePage } from "../page";

const { read, active, poll, refreshing, live, ok, refresh } = usePage();

const hosts = shallowRef([]),
  failed = ref(false),
  filter = ref(""),
  status = ref("All"),
  range = ref("24h"),
  history = shallowRef(),
  events = shallowRef(),
  dialog = ref(),
  registered = ref(),
  saving = ref(false),
  error = ref(""),
  copy = ref("Copy token"),
  token = ref();
const origin = location.origin;
const online = computed(() => hosts.value.filter((s) => s.online).length);
const cards = computed(() =>
  measures.map(([key, label, path]) => {
    const x = weighted(hosts.value, key),
      amount =
        x &&
        (key === "cpu"
          ? x.capacity + " vCPU"
          : Number((x.capacity / 2 ** 30).toFixed(1)) + " GiB");
    return {
      key,
      label,
      path,
      x,
      hint: x
        ? amount +
          (x.count === online.value
            ? " online"
            : " · " + x.count + "/" + online.value + " reporting")
        : online.value
          ? "Awaiting samples"
          : "No online servers",
    };
  }),
);
const rows = computed(() =>
  hosts.value.filter(
    (s) =>
      (status.value === "All" || s.online === (status.value === "Online")) &&
      [s.name, s.id, s.stats?.host, s.stats?.ip]
        .join(" ")
        .toLowerCase()
        .includes(filter.value.trim().toLowerCase()),
  ),
);
async function register(e) {
  if (saving.value) return;
  error.value = "";
  saving.value = true;
  try {
    registered.value = await api(
      "servers",
      "POST",
      Object.fromEntries(new FormData(e.target)),
    );
  } catch (e) {
    error.value = e.message;
  } finally {
    saving.value = false;
  }
}
async function copyToken() {
  try {
    await navigator.clipboard.writeText(registered.value.token);
    copy.value = "Copied";
  } catch {
    token.value.select();
    copy.value = "Select and copy manually";
  }
}
let revision = 0;
async function loadHistory(value, passive = false) {
  const seq = ++revision;
  if (value !== range.value) history.value = undefined;
  range.value = value;
  try {
    const h = await read("fleet/history?range=" + value, passive);
    if (seq === revision) history.value = h;
  } catch {
    if (seq === revision) history.value = null;
  }
}
const bars = computed(() => {
  const h = history.value;
  if (!h) return [];
  const start = Date.parse(h.start),
    date = (i) => new Date(start + i * h.step).toLocaleString();
  const times = Array.from(
    { length: 48 },
    (_, i) => date(i) + " – " + date(i + 1),
  );
  return hosts.value.map((s) => ({
    id: s.id,
    name: s.name,
    items: times.map((t, i) => {
      const n = h.reports[s.id]?.[i] || 0;
      return { n, title: t + " · " + n + " reports" };
    }),
  }));
});
poll(async ({ passive, resources, history: due }) => {
  const next = await read("servers", passive);
  if (!active()) return;
  const old = new Map(hosts.value.map((s) => [s.id, s]));
  const changed =
    old.size !== next.length ||
    next.some(
      (s) =>
        old.get(s.id)?.name !== s.name || old.get(s.id)?.online !== s.online,
    );
  if (changed) updateServerOptions(next);
  if (!next.some((h) => h.online)) failed.value = false;
  else if (resources || changed || failed.value) {
    try {
      const samples = await read("fleet/resources", passive);
      for (const s of next) if (s.online) s.stats = samples[s.id];
      failed.value = false;
    } catch {
      failed.value = true;
    }
  } else for (const s of next) if (s.online) s.stats = old.get(s.id)?.stats;
  if (!active()) return;
  hosts.value = next;
  state.result = "";
  ok.value = !failed.value;
  live.value =
    (ok.value ? "Live" : "Partial") + " · " + new Date().toLocaleTimeString();
  await Promise.all([
    next.length && (due || changed) ? loadHistory(range.value, passive) : null,
    resources || changed
      ? read("audit", passive)
          .then((a) => (events.value = a.slice(0, 8)))
          .catch(() => (events.value = null))
      : null,
  ]);
});
</script>
<template>
  <section id="content">
    <Teleport to="#actions"
      ><span class="fleet-live" :class="{ current: ok }">{{ live }}</span
      ><button class="refresh" :disabled="refreshing" @click="refresh">
        Refresh</button
      ><button @click="dialog.showModal()">+ Add server</button></Teleport
    >
    <dialog
      ref="dialog"
      aria-label="Add server"
      @close="registered && routeTo(0)"
      @cancel="saving && $event.preventDefault()"
    >
      <form v-if="!registered" @submit.prevent="register">
        <h2>Add server</h2>
        <label
          >Agent ID · optional<input
            name="agent_id"
            pattern="[a-zA-Z0-9_\-]{1,64}"
            placeholder="Generate automatically" /></label
        ><label>Name<input name="name" required /></label
        ><button :disabled="saving">Add server</button
        ><button type="button" :disabled="saving" @click="dialog.close()">
          Cancel
        </button>
        <p role="alert">{{ error }}</p>
      </form>
      <template v-else
        ><h2>Server registered</h2>
        <Installer :id="registered.agent_id" :token="registered.token" />
        <details>
          <summary>Manual registration details</summary>
          <pre
            >{{ origin }}/api/v1/agent/telemetry
Agent ID: {{ registered.agent_id }}</pre>
          <textarea
            ref="token"
            readonly
            aria-label="Agent token"
            :value="registered.token"
          /><button @click="copyToken">{{ copy }}</button>
        </details>
        <button @click="dialog.close()">Done</button></template
      >
    </dialog>
    <div class="metrics">
      <article>
        <svg viewBox="0 0 24 24"><path :d="paths[1]" /></svg
        ><span>Servers online</span
        ><strong>{{ online }} / {{ hosts.length }}</strong>
        <p>{{ hosts.length - online }} offline</p>
        <progress
          v-if="hosts.length"
          class="connected"
          aria-label="Online"
          :value="online"
          :max="hosts.length"
        />
      </article>
      <article v-for="c in cards" :key="c.key">
        <svg viewBox="0 0 24 24"><path :d="c.path" /></svg
        ><span>Fleet {{ c.label }}</span
        ><strong>{{ c.x ? pct(c.x.percent) : "—" }}</strong>
        <p>{{ c.hint }}</p>
        <progress
          v-if="c.x"
          :class="c.key"
          :aria-label="c.key"
          :value="c.x.percent"
          max="100"
        />
      </article>
    </div>
    <section class="panel fleet-panel">
      <div class="fleet-head">
        <h2>Server resources</h2>
        <div>
          <input
            type="search"
            v-model="filter"
            placeholder="Find a server"
            aria-label="Find a server"
          /><select v-model="status" aria-label="Filter by status">
            <option value="All">All statuses</option>
            <option>Online</option>
            <option>Offline</option>
          </select>
        </div>
      </div>
      <p v-if="failed">
        Resource readings unavailable. Retrying automatically.
      </p>
      <div class="scroll">
        <table class="resources">
          <thead>
            <tr>
              <th
                v-for="name in [
                  'Server',
                  'Status',
                  'CPU',
                  'RAM',
                  'Disk',
                  'Last seen',
                ]"
                :key="name"
              >
                {{ name }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in rows" :key="s.id">
              <td>
                <button @click="routeTo(1, s.id)">{{ s.name }}</button>
                <p :title="s.id">{{ s.stats?.ip || s.stats?.host || s.id }}</p>
              </td>
              <td>
                <span :class="s.online ? 'online' : 'offline'">{{
                  s.online ? "Online" : "Offline"
                }}</span>
              </td>
              <td v-for="[key] in measures" :key="key" :data-metric="key">
                <template v-if="s.online && s.stats?.[key]"
                  >{{ pct(s.stats[key].percent)
                  }}<progress
                    :aria-label="key"
                    :class="key"
                    :value="s.stats[key].percent"
                    max="100" /></template
                ><template v-else>—</template>
              </td>
              <td>{{ formatTime(s.last_seen) }}</td>
            </tr>
            <tr v-if="!rows.length">
              <td colspan="6">
                {{
                  hosts.length
                    ? "No matching servers."
                    : refreshing
                      ? "Loading servers…"
                      : "Add your first server to start monitoring."
                }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <section v-if="hosts.length" class="panel fleet-panel">
      <div class="fleet-head">
        <h2>Server availability</h2>
        <div>
          <button
            v-for="r in ['1h', '24h', '7d']"
            :key="r"
            :aria-pressed="range === r"
            @click="loadHistory(r)"
          >
            {{ r }}
          </button>
        </div>
      </div>
      <div class="history">
        <p v-if="!history">
          {{
            history === null
              ? "History unavailable. Select a range to retry."
              : "Loading reports…"
          }}
        </p>
        <div v-for="s in bars" :key="s.id" class="history-line">
          <span :title="s.name">{{ s.name }}</span>
          <div
            role="img"
            :aria-label="
              s.items.reduce((n, b) => n + b.n, 0) + ' reports over ' + range
            "
          >
            <i
              v-for="(b, i) in s.items"
              :key="i"
              :title="b.title"
              :class="{ reported: b.n }"
            />
          </div>
        </div>
        <div class="legend">
          <span>{{ range }} ago</span><span>● Report received</span
          ><span>○ No report</span><span>Now</span>
        </div>
      </div>
    </section>
    <section class="panel fleet-panel">
      <h2>Recent activity</h2>
      <div class="activity">
        <p v-if="!events?.length">
          {{
            events === null
              ? "Activity unavailable."
              : events
                ? "No activity recorded."
                : "Loading activity…"
          }}
        </p>
        <div v-for="(e, i) in events" :key="i" class="event">
          <b>{{
            hosts.find((h) => h.id === e.server_id)?.name ||
            e.server_id ||
            "Workspace"
          }}</b><span>{{ e.message }}</span
          ><time>{{ formatTime(e.created_at) }}</time>
        </div>
      </div>
    </section>
  </section>
</template>

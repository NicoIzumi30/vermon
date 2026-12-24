<script setup>
import { ref, computed, watch } from "vue";
import { api } from "../state";
import { formatTime } from "../widgets";
import { useReport } from "../page";

const { alerts } = defineProps({ alerts: Boolean });

const { data, refreshing, live, ok, refresh, show, mount } = useReport(
  alerts ? "alerts" : "audit",
  true,
);
const search = ref("");

const channels = ref({}),
  sending = ref(false),
  filter = ref("");
const stats = computed(() =>
  Object.entries(channels.value).map(([k, v]) => [
    k,
    v ? "Configured" : "Not configured",
    "Delivery channel",
  ]),
);
if (alerts)
  mount(async () => {
    channels.value = (await api("workspace")).channels;
  });
const servers = computed(() =>
  [...new Set(data.value?.map((r) => r.server_id).filter(Boolean))].sort(),
);
watch(servers, (ids) => {
  if (!ids.includes(filter.value)) filter.value = "";
});
const rows = computed(() =>
  (data.value || []).filter(
    (r) =>
      (!filter.value || r.server_id === filter.value) &&
      [r.message, r.server_id]
        .join(" ")
        .toLowerCase()
        .includes(search.value.trim().toLowerCase()),
  ),
);
async function test() {
  if (!confirm("Send a test notification to all configured channels?")) return;
  sending.value = true;
  try {
    const result = await api("notifications/test", "POST", {});
    show(
      Object.entries(result)
        .map(
          ([k, v]) =>
            k + " · " + (v ? "Accepted by provider" : "Request failed"),
        )
        .join("\n") || "No channels configured.",
    );
  } catch (e) {
    show(e.message);
  } finally {
    sending.value = false;
  }
}
</script>
<template>
  <section id="content">
    <Teleport to="#actions"
      ><span class="fleet-live" :class="{ current: ok }">{{ live }}</span
      ><button class="refresh" :disabled="refreshing" @click="refresh">
        Refresh</button
      ><button
        v-if="alerts"
        :disabled="sending || !Object.values(channels).some(Boolean)"
        @click="test"
      >
        Send test
      </button></Teleport
    ><template v-if="alerts"
      ><div class="stat-strip">
        <article v-for="[label, value, detail] in stats" :key="label">
          <span>{{ label }}</span
          ><strong>{{ value ?? "—" }}</strong>
          <p v-if="detail">{{ detail }}</p>
        </article>
      </div></template
    >
    <section class="panel fleet-panel">
      <div class="fleet-head">
        <h2>{{ alerts ? "Alert history" : "Administrative activity" }}</h2>
        <div>
          <input
            v-model="search"
            type="search"
            placeholder="Search history"
            aria-label="Search history"
          /><select v-model="filter" aria-label="Filter by server">
            <option value="">All servers</option>
            <option v-for="s in servers" :key="s">{{ s }}</option>
          </select>
        </div>
      </div>
      <div class="scroll records">
        <table>
          <thead>
            <tr>
              <th>Time</th>
              <th>Server</th>
              <th>{{ alerts ? "Alert" : "Action" }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(r, i) in rows" :key="i">
              <td>{{ formatTime(r.created_at) }}</td>
              <td>{{ r.server_id || "Workspace" }}</td>
              <td>{{ r.message }}</td>
            </tr>
            <tr v-if="!rows.length">
              <td colspan="3">No matching events.</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </section>
</template>

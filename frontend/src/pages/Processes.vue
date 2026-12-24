<script setup>
import { ref, computed } from "vue";
import { api } from "../state";

import { pct } from "../metrics.mjs";
import { useReport } from "../page";

function processRows(text) {
  const rows = [];
  for (const line of text.split("\n")) {
    const m = line
      .trim()
      .match(/^(\d+)\s+(\S+)\s+([\d.,]+)\s+([\d.,]+)\s+(.+)$/);
    if (m)
      rows.push({
        pid: Number(m[1]),
        user: m[2],
        cpu: parseFloat(m[3].replace(",", ".")),
        ram: parseFloat(m[4].replace(",", ".")),
        name: m[5],
      });
  }
  return rows;
}

const { data, refreshing, live, ok, refresh, id, base, show, failed } =
  useReport("monitor/processes");
const search = ref("");

const order = ref("cpu"),
  pending = ref(false);
const available = computed(
  () => !failed.value && data.value?.online && data.value.processes?.ok,
);
const rows = computed(() =>
  data.value?.processes?.ok
    ? processRows(data.value.processes.output || "")
    : [],
);
const filtered = computed(() =>
  rows.value
    .filter((r) =>
      [r.name, r.user, r.pid]
        .join(" ")
        .toLowerCase()
        .includes(search.value.trim().toLowerCase()),
    )
    .sort((a, b) =>
      order.value === "pid" ? a.pid - b.pid : b[order.value] - a[order.value],
    ),
);
const stats = computed(() => {
  const items = rows.value,
    p = data.value?.processes || {};
  const top = (key) =>
    items.reduce(
      (best, row) => (!best || row[key] > best[key] ? row : best),
      null,
    );
  const cpu = top("cpu"),
    ram = top("ram");
  return [
    [
      "Reported processes",
      items.length,
      p?.truncated ? "Report truncated" : "Agent snapshot",
    ],
    ["Highest CPU", cpu ? pct(cpu.cpu) : null, cpu?.name],
    ["Highest memory", ram ? pct(ram.ram) : null, ram?.name],
    ["Load average", data.value?.load?.split(" ")[0], "Last minute"],
  ];
});
async function terminate(r) {
  if (
    !available.value ||
    pending.value ||
    r.pid <= 1 ||
    !confirm(
      "Send SIGTERM to " +
        r.name +
        " (PID " +
        r.pid +
        ") on " +
        id +
        "? Unsaved work may be lost.",
    )
  )
    return;
  pending.value = true;
  try {
    await api(base + "control", "POST", { action: "terminate", pid: r.pid });
    show("Signal sent to PID " + r.pid + ". Check the next agent report.");
  } catch (e) {
    show(e.message);
  } finally {
    pending.value = false;
  }
}
</script>
<template>
  <section id="content">
    <Teleport to="#actions"
      ><span class="fleet-live" :class="{ current: ok }">{{ live }}</span
      ><button class="refresh" :disabled="refreshing" @click="refresh">
        Refresh
      </button></Teleport
    >
    <div class="stat-strip">
      <article v-for="[label, value, detail] in stats" :key="label">
        <span>{{ label }}</span
        ><strong>{{ value ?? "—" }}</strong>
        <p v-if="detail">{{ detail }}</p>
      </article>
    </div>
    <section class="panel fleet-panel">
      <div class="fleet-head">
        <h2>Processes</h2>
        <div>
          <input
            v-model="search"
            type="search"
            placeholder="Name, user or PID"
            aria-label="Name, user or PID"
          /><select v-model="order" aria-label="Sort processes">
            <option value="cpu">Highest CPU</option>
            <option value="ram">Highest memory</option>
            <option value="pid">PID</option>
          </select>
        </div>
      </div>
      <p>
        {{
          available
            ? "CPU is the process lifetime average. Termination requires permission on the server."
            : !data
              ? "Waiting for a process report…"
              : !data.processes?.ok
                ? "Check ps on the agent."
                : "Last known processes are read only."
        }}
      </p>
      <div class="scroll records">
        <table>
          <thead>
            <tr>
              <th
                v-for="h in [
                  'Process',
                  'PID',
                  'User',
                  'CPU',
                  'Memory',
                  'Action',
                ]"
                :key="h"
              >
                {{ h }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in filtered" :key="r.pid">
              <td>{{ r.name }}</td>
              <td>{{ r.pid }}</td>
              <td>{{ r.user }}</td>
              <td>{{ pct(r.cpu) }}</td>
              <td>{{ pct(r.ram) }}</td>
              <td>
                <button
                  class="destructive"
                  :disabled="!available || pending || r.pid <= 1"
                  @click="terminate(r)"
                >
                  Terminate
                </button>
              </td>
            </tr>
            <tr v-if="!filtered.length">
              <td colspan="6">No matching processes.</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </section>
</template>

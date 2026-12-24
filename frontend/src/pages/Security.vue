<script setup>
import { ref, computed } from "vue";

import { useReport } from "../page";

function commandState(command) {
  const states = (command?.output || "").split(/\s+/);
  if (states.includes("active")) return "Active";
  if (states.includes("failed")) return "Failed";
  if (states.includes("inactive")) return "Inactive";
  return "Unknown";
}
function portsFrom(report) {
  if (!report?.ok) return [];
  return report.output
    .trim()
    .split("\n")
    .map((l) => l.trim().split(/\s+/))
    .filter((r) => /^(tcp|udp)/.test(r[0]) && r.length >= 6)
    .map((r) => [r[0].toUpperCase(), r[4], r[1], r[5]]);
}

const { data, refreshing, live, ok, refresh } = useReport("monitor/security");
const search = ref("");

const rows = computed(() => portsFrom(data.value?.listening_ports));
const filtered = computed(() =>
  rows.value.filter((r) =>
    r.join(" ").toLowerCase().includes(search.value.toLowerCase()),
  ),
);
const snapshot = data;
const stats = computed(() => {
  const data = snapshot.value || {};
  const events = data.ssh_events;
  const valid =
    events?.ok &&
    !/insufficient permissions|not seeing messages|no journal files/i.test(
      events.output,
    );
  const failures = valid
    ? (
        events.output.match(
          /Failed (password|publickey|keyboard-interactive)/gi,
        ) || []
      ).length
    : null;
  return [
    ["Failed SSH logins", failures, "Visible events · 5 min"],
    [
      "Firewall service",
      commandState(data.firewall_service),
      "UFW, firewalld or nftables",
    ],
    ["Fail2ban", commandState(data.fail2ban_service), "Service state"],
    [
      "Listening sockets",
      data.listening_ports?.ok ? rows.value.length : null,
      "TCP and UDP",
    ],
  ];
});
const logs = computed(() =>
  [
    data.value?.ssh_events,
    data.value?.login_history,
    data.value?.connections,
  ].map((cmd, i) =>
    !data.value
      ? "Loading…"
      : !cmd && i === 0
        ? "Optional. Enable VERMON_AUTH_LOGS=1 on the agent with journal read access."
        : !cmd?.ok
          ? "Report unavailable. Check permissions on the agent."
          : cmd.output.trim() || "No records.",
  ),
);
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
        <h2>Listening ports</h2>
        <input
          v-model="search"
          type="search"
          placeholder="Filter addresses"
          aria-label="Filter addresses"
        />
      </div>
      <div class="scroll records">
        <table>
          <thead>
            <tr>
              <th
                v-for="h in ['Protocol', 'Local address', 'State', 'Peer']"
                :key="h"
              >
                {{ h }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(r, i) in filtered" :key="i">
              <td v-for="(v, j) in r" :key="j">{{ v }}</td>
            </tr>
            <tr v-if="!filtered.length">
              <td colspan="4">
                {{
                  data?.listening_ports?.ok
                    ? "No matching addresses."
                    : "Port report unavailable. Check ss on the agent."
                }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <details
      class="panel output"
      v-for="(name, i) in [
        'SSH events · last 5 minutes',
        'Recent logins',
        'Network connections',
      ]"
      :key="name"
    >
      <summary>{{ name }}</summary>
      <pre>{{ logs[i] }}</pre>
    </details>
  </section>
</template>

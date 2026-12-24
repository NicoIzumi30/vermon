<script setup>
import { ref, computed, shallowRef } from "vue";
import { api } from "../state";

import { serviceState, serviceActions } from "../metrics.mjs";
import { usePage } from "../page";

const { id, base, read, active, poll, report, refreshing, live, ok, refresh } =
  usePage();

const snapshot = shallowRef(),
  stale = ref(true),
  pending = ref(false),
  message = ref(""),
  search = ref(""),
  status = ref("All");
let waitingFor = null;
const canControl = computed(
  () => snapshot.value?.online && !pending.value && !stale.value,
);
const units = computed(() => snapshot.value?.units || []);
const rows = computed(() =>
  units.value.filter(
    (u) =>
      (status.value === "All" || status.value === serviceState(u)) &&
      (u.name + " " + u.description)
        .toLowerCase()
        .includes(search.value.trim().toLowerCase()),
  ),
);
const counts = computed(() =>
  ["Running", "Stopped", "Failed"].map((s) => [
    s.toLowerCase(),
    units.value.filter((u) => serviceState(u) === s).length,
  ]),
);
poll(async ({ passive }) => {
  try {
    const data = await read(base + "services", passive);
    if (!active()) return;
    report(data);
    snapshot.value = data;
    stale.value = false;
    if (!data.ok || !data.online) {
      ok.value = false;
      live.value = data.online ? "Waiting" : "Offline";
    }
    if (waitingFor !== null && waitingFor !== data.last_seen && data.ok) {
      waitingFor = null;
      message.value = "";
    }
  } catch {
    stale.value = true;
    ok.value = false;
    live.value = "Retrying";
  }
});

const dialog = ref(),
  name = ref(""),
  command = ref("Start"),
  fixed = ref(false),
  checking = ref(false),
  feedback = ref(""),
  error = ref("");
const disruptive = computed(() => ["Stop", "Restart"].includes(command.value));
function clearCheck() {
  error.value = feedback.value = "";
}
function confirmAction(unit, verb) {
  if (!canControl.value) return;
  clearCheck();
  fixed.value = !!unit;
  name.value = unit?.name || "";
  command.value = verb || "Start";
  dialog.value.showModal();
}
async function submit(check) {
  if (checking.value || pending.value || !active()) return;
  clearCheck();
  if (!canControl.value) {
    error.value = "The server is unavailable. Refresh and try again.";
    return;
  }
  const body = { unit: name.value, action: command.value.toLowerCase() };
  if (check) {
    checking.value = true;
    feedback.value = "Checking access…";
    try {
      await api(
        base +
          "remote/check?" +
          new URLSearchParams({ mode: "service", ...body }),
        "POST",
        {},
      );
      feedback.value = "SSH and sudo check passed. No change made.";
    } catch (e) {
      feedback.value = "";
      error.value = e.message;
    } finally {
      checking.value = false;
    }
    return;
  }
  const unit = units.value.find((u) => u.name === name.value);
  if (
    fixed.value &&
    (!unit ||
      !snapshot.value.ok ||
      !serviceActions(unit).includes(command.value))
  ) {
    error.value = "Service status changed. Close and review the latest report.";
    return;
  }
  pending.value = true;
  try {
    await api(base + "control", "POST", body);
    if (!active()) return;
    waitingFor = snapshot.value.last_seen;
    message.value =
      command.value +
      " completed for " +
      name.value +
      ". Waiting for the next agent report.";
    dialog.value.close();
  } catch (e) {
    error.value = e.message;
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
        Refresh</button
      ><button :disabled="!canControl" @click="confirmAction()">
        Control unit
      </button></Teleport
    >
    <dialog
      ref="dialog"
      aria-labelledby="control-title"
      @cancel="(pending || checking) && $event.preventDefault()"
    >
      <form @submit.prevent="submit($event.submitter?.value === 'test')">
        <h2 id="control-title">
          {{ fixed ? command + " service" : "Control unit" }}
        </h2>
        <p>{{ snapshot?.name }} · {{ id }}</p>
        <label
          >Unit<input
            required
            v-model="name"
            :readonly="fixed"
            :disabled="checking || pending"
            @input="clearCheck"
            placeholder="nginx.service"
            pattern="[a-zA-Z0-9][a-zA-Z0-9_.@\-]*\.service"
        /></label>
        <label
          >Action<select
            v-model="command"
            @change="clearCheck"
            :disabled="fixed || pending || checking"
          >
            <option
              v-for="verb in ['Start', 'Stop', 'Restart', 'Reload']"
              :key="verb"
            >
              {{ verb }}
            </option>
          </select></label
        >
        <p>
          {{
            disruptive
              ? "This may interrupt active connections and dependent services."
              : "The command will run on the selected server."
          }}
        </p>
        <button value="test" :disabled="checking || pending">
          Check permission only
        </button>
        <p role="status">{{ feedback }}</p>
        <button
          :class="{ danger: disruptive }"
          :disabled="checking || !canControl"
        >
          {{ pending ? "Applying…" : "Confirm " + command.toLowerCase() }}
        </button>
        <button
          type="button"
          :disabled="pending || checking"
          @click="dialog.close()"
        >
          Cancel
        </button>
        <p role="alert">{{ error }}</p>
      </form>
    </dialog>
    <section class="panel fleet-panel services">
      <div class="fleet-head">
        <h2>System services</h2>
        <div>
          <input
            type="search"
            v-model="search"
            placeholder="Find a service"
            aria-label="Find a service"
          /><select v-model="status" aria-label="Filter service status">
            <option value="All">All statuses</option>
            <option
              v-for="s in [
                'Running',
                'Active',
                'Stopped',
                'Failed',
                'Changing',
                'Unavailable',
              ]"
              :key="s"
            >
              {{ s }}
            </option>
          </select>
        </div>
      </div>
      <div class="service-summary">
        <span>{{ rows.length }} of {{ units.length }} units</span
        ><span
          v-for="[name, count] in counts"
          :key="name"
          :class="count ? name : ''"
          >{{ count }} {{ name }}</span
        >
      </div>
      <p role="status">
        {{
          stale
            ? refreshing
              ? "Loading services…"
              : "Update failed. Controls disabled until next refresh."
            : snapshot.online
              ? ""
              : "Server offline. Showing the last reported state."
        }}
        {{ snapshot?.warning }}
      </p>
      <p role="status">{{ message }}</p>
      <div class="scroll">
        <table>
          <thead>
            <tr>
              <th>Unit</th>
              <th>Status</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="u in rows" :key="u.name">
              <td>
                <b>{{ u.name }}</b>
                <p :title="u.description">{{ u.description }}</p>
              </td>
              <td>
                <span
                  :class="['service-badge', serviceState(u).toLowerCase()]"
                  >{{ serviceState(u) }}</span
                >
                <p>{{ u.load === "loaded" ? u.sub : u.load }}</p>
              </td>
              <td>
                <div class="service-actions">
                  <p v-if="!serviceActions(u).length">
                    {{ u.control ? "In progress" : "Read only" }}
                  </p>
                  <button
                    v-for="verb in serviceActions(u)"
                    :key="verb"
                    :aria-label="verb + ' ' + u.name"
                    :disabled="!canControl || !snapshot.ok"
                    @click="confirmAction(u, verb)"
                  >
                    {{ verb }}
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="!rows.length">
              <td colspan="3">
                {{
                  units.length
                    ? "No matching services."
                    : "No services to display."
                }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <section class="panel fleet-panel">
      <h2>Permissions</h2>
      <p>
        Service control requires SSH and permission for the selected unit on the
        remote server.
      </p>
    </section>
  </section>
</template>

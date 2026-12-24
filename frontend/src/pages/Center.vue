<script setup>
import { ref, computed } from "vue";
import { api } from "../state";
import { usePage } from "../page";

const { show, mount } = usePage();

const config = ref();
mount(async () => {
  config.value = await api("workspace");
});
const stats = computed(() => [
  ["Active sessions", config.value?.sessions],
  ["Idle timeout", "None"],
  ["Session lifetime", config.value ? config.value.session_hours + " hours" : "…"],
  ["Authenticator", "Required"],
]);
const rows = computed(() => [
  ["Allowed origin", config.value?.origin],
  ["Sign-in", "Password and authenticator code"],
  ["Remote access", "SSH host fingerprint and destination allowlist"],
  ["Stored credentials", "Encrypted on the central server"],
]);
async function revoke() {
  if (confirm("Sign out every session including this browser?"))
    try {
      await api("auth/revoke-all", "POST", {});
      location.reload();
    } catch (e) {
      show(e.message);
    }
}
</script>
<template>
  <section id="content">
    <div class="stat-strip">
      <article v-for="[label, value, detail] in stats" :key="label">
        <span>{{ label }}</span
        ><strong>{{ value ?? "—" }}</strong>
        <p v-if="detail">{{ detail }}</p>
      </article>
    </div>
    <section class="panel fleet-panel">
      <div class="fleet-head">
        <h2>Workspace access</h2>
        <button class="destructive" @click="revoke">
          Sign out all sessions
        </button>
      </div>
      <div class="scroll records">
        <table>
          <thead>
            <tr>
              <th>Control</th>
              <th>Configuration</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="[label, value] in rows" :key="label">
              <td>{{ label }}</td>
              <td>{{ value }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </section>
</template>

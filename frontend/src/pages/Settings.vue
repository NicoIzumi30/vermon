<script setup>
import Installer from "../Installer.vue";
import { ref, reactive, computed } from "vue";
import { api, state, routeTo } from "../state";
import { usePage } from "../page";
const { base, mount, active } = usePage();
const status = ref(),
  busy = ref(false),
  message = ref(""),
  picker = ref();
const draft = reactive({
  host: "",
  port: 22,
  fingerprint: "",
  host_key_type: "ssh-ed25519",
  ssh_user: "vermon-remote",
  start_dir: "",
  workspace_key: "",
  terminal_key: "",
  database_key: "",
  db_auth: "password",
  db_user: "",
  db_password: "",
});
mount(async () => {
  const s = await api(base + "remote");
  status.value = s;
  for (const k of [
    "host",
    "fingerprint",
    "ssh_user",
    "start_dir",
    "db_auth",
    "db_user",
  ])
    if (s[k]) draft[k] = s[k];
  if (s.host) draft.host_key_type = s.host_key_type || "";
});
const stats = computed(() => {
  const s = status.value;
  return [
    [
      "SSH destination",
      s.host ? (s.allowed ? "Allowed" : "Not allowed") : "Not set",
    ],
    [
      "Service account",
      (s.service_key ?? s.terminal) ? "Key saved" : "Not set",
    ],
    ["Terminal and files", s.terminal ? "Key saved" : "Not set"],
    ["Database tunnel", s.database ? "Key saved" : "Not set"],
  ];
});
const socket = computed(() => draft.db_auth === "socket"),
  custom = computed(() => draft.ssh_user.trim() !== "vermon-remote"),
  saved = computed(
    () =>
      draft.ssh_user.trim() === status.value.ssh_user && status.value.terminal,
  );
const hint = (s) =>
  s
    ? "Key saved · leave blank to keep it"
    : "Paste an unencrypted OpenSSH private key";
function resetKey() {
  draft.workspace_key = "";
  picker.value.value = "";
}
async function load(e, key) {
  const input = e.target,
    file = input.files[0];
  if (!file) return;
  if (file.size > 32768) {
    input.value = "";
    message.value = "Choose a private key up to 32 KiB.";
    return;
  }
  busy.value = true;
  try {
    const text = await file.text();
    if (input.files[0] === file) {
      draft[key] = text;
      message.value = "Key loaded locally. Save to apply.";
    }
  } catch {
    message.value = "Cannot read this file.";
  } finally {
    busy.value = false;
  }
}
async function submit(mode) {
  if (busy.value) return;
  busy.value = true;
  try {
    if (mode) {
      message.value = "Connecting to saved destination…";
      const r = await api(base + "remote/check?mode=" + mode, "POST", {});
      message.value =
        mode === "terminal"
          ? "SSH authentication succeeded."
          : "MySQL connected as " + r.account;
      return;
    }
    message.value = "Saving…";
    const body = { ...draft };
    for (const k of Object.keys(body))
      if (typeof body[k] === "string" && k !== "db_password")
        body[k] = body[k].trim();
    if (socket.value) body.db_password = body.db_user = "";
    if (!custom.value) body.workspace_key = "";
    await api(base + "remote", "PUT", body);
    if (active()) {
      routeTo(12);
      state.result = "Connection saved. Open Terminal or Databases to connect.";
    }
  } catch (e) {
    message.value = e.message;
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <section id="content">
    <details class="panel">
      <summary>VPS installer</summary>
      <Installer :id="state.server" />
    </details>
    <template v-if="status">
      <div class="stat-strip">
        <article v-for="[k, v] in stats" :key="k">
          <span>{{ k }}</span><strong>{{ v }}</strong>
        </article>
      </div>
      <form
        class="connection-form"
        autocomplete="off"
        @submit.prevent="submit()"
      >
        <h2>Remote connection</h2>
        <p>
          Use the Tailscale IPv4 allowed on Central. Verify the SSH host
          fingerprint on the managed server.
        </p>
        <label
          >Tailscale IPv4<input
            v-model="draft.host"
            placeholder="100.x.x.x"
            required
        /></label>
        <label
          >Host key type<select v-model="draft.host_key_type">
            <option value="ssh-ed25519">Ed25519 · agent installer</option>
            <option value="">SSH default · legacy</option>
          </select></label
        >
        <label
          >SSH host fingerprint<input
            v-model="draft.fingerprint"
            placeholder="SHA256:…"
            required
        /></label>
        <p>
          Port 22 · Leave saved secrets blank to retain them for this
          destination.
        </p>
        <h2>Terminal and File Manager</h2>
        <p v-if="draft.ssh_user === 'root'" role="alert">
          Root access uses the installer key. Leave the key blank to keep it.
        </p>
        <label
          >SSH username<input
            v-model="draft.ssh_user"
            required
            maxlength="64"
            @input="resetKey"
        /></label>
        <label
          >Starting directory · optional<input
            v-model="draft.start_dir"
            placeholder="Leave blank for the account’s home directory"
        /></label>
        <label :hidden="!custom"
          >Private key for this SSH username<textarea
            v-model="draft.workspace_key"
            :required="custom && !saved"
            :placeholder="hint(saved)"
            spellcheck="false"
          />
        </label>
        <label :hidden="!custom"
          >Or select a local private key<input
            ref="picker"
            type="file"
            :disabled="busy"
            @change="load($event, 'workspace_key')"
        /></label>
        <h2>Service account</h2>
        <p>
          Services, process controls and live logs use vermon-remote. Its key
          also opens Terminal and File Manager when that username is selected.
        </p>
        <label
          >Private key · vermon-remote<textarea
            v-model="draft.terminal_key"
            :placeholder="hint(status.service_key ?? status.terminal)"
            spellcheck="false"
          />
        </label>
        <h2>MySQL tunnel · optional</h2>
        <label
          >Database authentication<select
            v-model="draft.db_auth"
            @change="draft.db_password = ''"
          >
            <option value="password">SSH tunnel + MySQL password</option>
            <option value="socket">SSH key only · Unix socket</option>
          </select></label
        >
        <p>
          {{
            socket
              ? "Run setup-database-socket.sh on the database host first. Saving removes the stored MySQL password."
              : "Uses vermon-db-tunnel to reach MySQL on port 3306. Leave all database fields blank to skip setup."
          }}
        </p>
        <label
          >Dedicated database private key<textarea
            v-model="draft.database_key"
            spellcheck="false"
            :placeholder="hint(status.database)"
            :required="socket && !status.database"
          />
        </label>
        <label
          >Or select a database private key<input
            type="file"
            :disabled="busy"
            @change="load($event, 'database_key')"
        /></label>
        <label :hidden="socket"
          >MySQL username<input v-model="draft.db_user" :disabled="socket"
        /></label>
        <label :hidden="socket"
          >MySQL password<input
            type="password"
            v-model="draft.db_password"
            autocomplete="new-password"
            :disabled="socket"
            :placeholder="status.database ? 'Password saved' : ''"
        /></label>
        <button :disabled="busy">Save connection</button>
        <p role="status">{{ message }}</p>
        <button
          v-if="status.terminal"
          type="button"
          :disabled="busy"
          @click="submit('terminal')"
        >
          Test saved SSH connection
        </button>
        <button
          v-if="status.database"
          type="button"
          :disabled="busy"
          @click="submit('database')"
        >
          Test saved database tunnel
        </button>
      </form></template
    >
    <p v-else-if="!state.result">Loading connection…</p>
  </section>
</template>

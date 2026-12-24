<script setup lang="ts">
import { computed, ref } from "vue";
import { expireSession } from "./state";
import { exportBlob } from "./widgets";
const props = defineProps<{ id: string; token?: string }>();
const root = ref(false);
const downloading = ref(false),
  message = ref("");
const filename = computed(() => "install-vermon-" + props.id + ".sh");
const setup = ref<{ command: string; code: string }>();
async function copy(text: string, what: string) {
  try {
    await navigator.clipboard.writeText(text);
    message.value = what + " copied.";
  } catch {
    message.value = "Clipboard unavailable. Select the text and copy manually.";
  }
}
async function download(github = false) {
  if (downloading.value) return;
  downloading.value = true;
  message.value = "";
  try {
    const response = await fetch(
      "/api/v1/servers/" +
        encodeURIComponent(props.id) +
        "/installer" +
        (github ? "?format=github" : ""),
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token: props.token || "", root: root.value }),
      },
    );
    if (response.status === 401) return expireSession();
    if (!response.ok)
      throw Error((await response.json()).error || "Download failed");
    if (github) {
      setup.value = await response.json();
      return;
    }
    exportBlob(await response.blob(), filename.value);
    message.value =
      "Download started. Transfer the installer privately and run it within 24 hours.";
  } catch (e) {
    message.value = (e as Error).message;
  } finally {
    downloading.value = false;
  }
}
</script>
<template>
  <div class="installer">
    <strong>{{ token ? "Set up this VPS" : "Update an installed VPS" }}</strong>
    <p>
      {{
        token
          ? "This file contains the agent token. Keep it private and delete it after setup."
          : "Uses the existing token from /etc/vermon/agent.env on this VPS."
      }}
    </p>
    <p>
      Requires Tailscale. Sets up SSH, SFTP, journal access, service controls
      and FULL access to all current application databases, including DROP.
    </p>
    <label>
      <input type="checkbox" v-model="root" :disabled="downloading" @change="setup = undefined; message = ''" />
      Root Terminal &amp; SFTP
    </label>
    <p v-if="root" role="alert">
      Grants dashboard users full control of this server. Replaces the saved
      workspace login after verification. Requires root SSH key login and a
      direct Tailscale connection. Unchecking this option does not revoke access.
    </p>
    <button
      type="button"
      v-if="!setup"
      :disabled="downloading"
      @click="download(true)"
    >
      Get GitHub install command
    </button>
    <template v-else>
      <label
        >1. Run on the VPS<textarea
          readonly
          :value="setup.command"
          @focus="($event.target as HTMLTextAreaElement).select()"
        />
      </label>
      <button type="button" @click="copy(setup.command, 'Command')">
        Copy command
      </button>
      <p>
        2. Paste the private setup code at the hidden prompt. Valid for 24
        hours. Never share this code.
      </p>
      <div class="install-actions">
        <button type="button" @click="copy(setup.code, 'Setup code')">
          Copy setup code
        </button>
      </div>
      <details>
        <summary>Reveal setup code</summary>
        <textarea
          readonly
          :value="setup.code"
          aria-label="Private setup code"
        />
      </details>
    </template>
    <details>
      <summary>Install without GitHub</summary>
      <pre>sudo bash {{ filename }}</pre>
      <div class="install-actions">
        <button type="button" :disabled="downloading" @click="download()">
          {{ downloading ? "Preparing…" : "Download VPS installer" }}
        </button>
      </div>
    </details>
    <p role="status">{{ message }}</p>
  </div>
</template>

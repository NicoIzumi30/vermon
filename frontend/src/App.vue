<script setup lang="ts">
import {
  defineAsyncComponent,
  computed,
  onMounted,
  onUnmounted,
  nextTick,
  ref,
  onErrorCaptured,
} from "vue";
import {
  api,
  state,
  pages,
  paths,
  scope,
  label,
  routeTo,
  expireSession,
} from "./state";
const views = import.meta.glob("./pages/*.vue", { import: "default" });
const routes = [
  "Fleet",
  "Overview",
  "Services",
  "Processes",
  "Logs",
  "Terminal",
  "Databases",
  "Files",
  "Security",
  "Center",
  "Activity",
  "Activity",
  "Settings",
].map((name) =>
  defineAsyncComponent({
    loader: async () =>
      (await views["./pages/" + name + ".vue"]()) as import("vue").Component,
    loadingComponent: { render: () => "Loading…" },
    delay: 120,
  }),
);
const groups: Record<number, string> = {
  0: "Workspace",
  1: "Monitoring",
  5: "Remote access",
  8: "Administration",
};
const shortcuts = [
  { index: 0, title: "Fleet" },
  { index: 1, title: "Server" },
  { index: 2, title: "Services" },
  { index: 5, title: "Terminal" },
];
const current = computed(() => routes[state.page]);
const ready = ref(false),
  busy = ref(false);
const media = matchMedia("(max-width: 900px)");
function drawer(open = false) {
  state.open = open;
  nextTick(() => {
    const target = open ? "close" : window.innerWidth <= 700 ? "more" : "menu";
    document.getElementById(target)?.focus({ preventScroll: true });
    if (open) document.getElementById("sidebar")!.scrollTop = 0;
  });
}
function escape(e: KeyboardEvent) {
  if (e.key === "Escape" && state.open) drawer();
}
function resize() {
  if (state.open) drawer();
}
function select(e: Event) {
  const id = (e.target as HTMLSelectElement).value;
  state.open = false;
  if (state.page === 5) state.server = id;
  else routeTo(state.page || 1, id);
}
async function login(e: Event) {
  if (busy.value) return;
  busy.value = true;
  const form = e.target as HTMLFormElement;
  try {
    await api("auth/login", "POST", Object.fromEntries(new FormData(form)));
    form.reset();
    state.error = "";
    state.signed = true;
  } catch (e) {
    state.error = (e as Error).message;
  } finally {
    busy.value = false;
  }
}
async function logout() {
  try {
    await api("auth/logout", "POST", {});
    expireSession();
    state.error = "";
  } catch (e) {
    state.result = (e as Error).message;
  }
}
function theme() {
  const light = document.body.classList.toggle("light");
  try {
    localStorage.setItem("vermon.theme", light ? "light" : "dark");
  } catch {}
}
try {
  if (localStorage.getItem("vermon.theme") === "light")
    document.body.classList.add("light");
} catch {}
onMounted(async () => {
  document.addEventListener("keydown", escape);
  media.addEventListener("change", resize);
  try {
    await api("auth/session");
    state.signed = true;
  } catch {
  } finally {
    ready.value = true;
  }
});
onUnmounted(() => {
  document.removeEventListener("keydown", escape);
  media.removeEventListener("change", resize);
});
onErrorCaptured((error) => {
  state.result = error.message;
  return false;
});
</script>
<template>
  <section id="login" v-if="ready && !state.signed">
    <div class="brand">
      <i aria-hidden="true"><b></b><b></b><b></b></i>VERMON
    </div>
    <div class="panel">
      <h1>Sign in to VERMON</h1>
      <p>Access your server infrastructure.</p>
      <form id="loginform" @submit.prevent="login">
        <label
          >Password<input
            name="password"
            type="password"
            required
            autocomplete="current-password" /></label
        ><label
          >Authenticator code<input
            name="otp"
            required
            inputmode="numeric"
            autocomplete="one-time-code"
            maxlength="6"
            pattern="[0-9]{6}" /></label
        ><button :disabled="busy">Sign in &nbsp; →</button>
      </form>
      <p id="error" role="alert">{{ state.error }}</p>
    </div>
    <p>Personal workspace</p>
  </section>
  <div id="app" v-if="state.signed" :class="{ open: state.open }">
    <header :inert="state.open">
      <button
        id="menu"
        aria-label="Open navigation"
        aria-controls="sidebar"
        :aria-expanded="state.open"
        @click="drawer(true)"
      >
        ☰
      </button>
      <div class="brand">
        <i aria-hidden="true"><b></b><b></b><b></b></i>VERMON
      </div>
      <span id="scope">{{ scope }}</span>
      <select
        class="phone-server"
        aria-label="Switch server"
        :value="state.page === 0 ? '' : state.server"
        :disabled="!state.hosts.length"
        @change="select"
      >
        <option value="" disabled>All servers</option>
        <option v-for="h in state.hosts" :key="h.id" :value="h.id">
          {{ label(h) }}
        </option>
      </select>
      <button class="phone-alerts" aria-label="Notifications" @click="routeTo(11)">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="paths[11]" /></svg>
      </button>
    </header>
    <nav class="phone-tabs" aria-label="Quick access" :inert="state.open">
      <button
        v-for="tab in shortcuts"
        :key="tab.index"
        :aria-current="state.page === tab.index ? 'page' : undefined"
        @click="state.page !== tab.index && routeTo(tab.index)"
      >
        <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="paths[tab.index]" /></svg>
        {{ tab.title }}
      </button>
      <button id="more" aria-controls="sidebar" :aria-expanded="state.open"
        :class="{ selected: !shortcuts.some(t => t.index === state.page) }"
        @click="drawer(true)">
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <circle v-for="x in [5,12,19]" :key="x" :cx="x" cy="12" r="1.25" fill="currentColor" />
        </svg>
        More
      </button>
    </nav>
    <div id="shade" :hidden="!state.open" @click="drawer()"></div>
    <aside id="sidebar" aria-label="Navigation">
      <h2 class="phone-title">Workspace</h2>
      <button id="close" aria-label="Close navigation" @click="drawer()">
        ×
      </button>
      <nav id="nav">
        <template v-for="(name, i) in pages" :key="name">
          <label v-if="i === 1" id="context"
            >Server context<select
              id="server"
              :value="state.server"
              :disabled="!state.hosts.length"
              @change="select"
            >
              <option v-if="!state.hosts.length" value="">No server</option>
              <option v-for="h in state.hosts" :key="h.id" :value="h.id">
                {{ label(h) }}
              </option>
            </select></label
          >
          <small v-if="groups[i]">{{ groups[i] }}</small>
          <button :class="{ active: i === state.page }" @click="routeTo(i)">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path :d="paths[i]" /></svg
            >{{ name }}
          </button>
        </template>
      </nav>
      <footer>
        <button id="theme" @click="theme">
          <svg viewBox="0 0 24 24">
            <path d="M3 12a9 9 0 1 0 18 0 9 9 0 1 0-18 0M12 3v18" /></svg
          >Appearance
        </button>
        <button id="logout" @click="logout">
          <svg viewBox="0 0 24 24">
            <path d="M10 3H4v18h6M10 12h11m-5-5 5 5-5 5" /></svg
          >Sign out
        </button>
      </footer>
    </aside>
    <main :inert="state.open">
      <div class="heading">
        <div>
          <h1 id="title">{{ state.title || pages[state.page] }}</h1>
          <p id="subtitle">
            {{
              state.subtitle ||
              (state.page === 0
                ? "Resource monitoring across all registered servers."
                : scope === "All servers"
                  ? "Private workspace"
                  : scope)
            }}
          </p>
        </div>
        <div id="actions" :key="state.revision"></div>
      </div>
      <section
        id="content"
        v-if="!state.server && ![0, 9, 10, 11].includes(state.page)"
      >
        <div class="panel">
          <h2>Select a server</h2>
          <button @click="routeTo(0)">Fleet Overview</button>
        </div>
      </section>
      <component
        v-else
        :is="current"
        v-bind="state.page === 11 ? { alerts: true } : {}"
        :key="state.revision"
      />
      <pre id="result" aria-live="polite">{{ state.result }}</pre>
    </main>
  </div>
</template>

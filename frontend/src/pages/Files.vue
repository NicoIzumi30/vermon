<script setup>
import {
  ref,
  shallowRef,
  computed,
  reactive,
  onBeforeUnmount,
  nextTick,
} from "vue";
import { api, paths, expireSession, routeTo } from "../state";
import { formatTime } from "../widgets";
import { usePage } from "../page";
import "./files.css";
const { base, id, active, signal, mount } = usePage();
const profile = ref(),
  dir = ref(""),
  path = ref("."),
  entries = shallowRef([]),
  busy = ref(true),
  error = ref(""),
  search = ref(""),
  showHidden = ref(true),
  sort = ref("name"),
  desc = ref(false);
const history = ref([]),
  cursor = ref(-1),
  selected = ref(),
  edit = ref(""),
  value = ref(""),
  input = ref(),
  remoteGrid = ref();
const localFiles = shallowRef([]),
  localDir = ref(""),
  chosen = ref(new Set()),
  picker = ref(),
  folderPicker = ref(),
  dragging = ref(false),
  wide = ref(matchMedia("(max-width: 700px)").matches),
  expandedPath = ref("");
const jobs = reactive([]),
  running = ref(false);
let serial = 0,
  request;
const transfers = computed(() =>
  [...jobs].sort(
    (a, b) =>
      Number(["Uploading", "Finishing"].includes(b.status)) -
        Number(["Uploading", "Finishing"].includes(a.status)) || b.key - a.key,
  ),
);
const disabled = computed(() => busy.value || !dir.value || running.value);
const join = (parent, name) => parent.replace(/\/+$/, "") + "/" + name;
const parent = (p) => p.slice(0, p.lastIndexOf("/")) || "/";
const url = (op, p, extra = {}) =>
  base + "files/" + op + "?" + new URLSearchParams({ path: p, ...extra });
const collator = new Intl.Collator(undefined, {
  numeric: true,
  sensitivity: "base",
});
const byName = (a, b) =>
  Number(b.directory) - Number(a.directory) || collator.compare(a.name, b.name);
function size(n) {
  const unit =
    n > 0 ? Math.min(5, Math.floor(Math.log(n) / Math.log(1024))) : 0;
  return (
    (n / 1024 ** unit).toFixed(unit ? 1 : 0) +
    " " +
    ["B", "KiB", "MiB", "GiB", "TiB", "PiB"][unit]
  );
}
mount(async () => {
  try {
    const p = await api(base + "remote", "GET", undefined, { signal });
    if (!active()) return;
    profile.value = p;
    path.value = p.start_dir || ".";
    if (p.terminal) await load(path.value);
  } catch (e) {
    error.value = e.message;
  } finally {
    busy.value = false;
  }
});
const crumbs = computed(() =>
  dir.value
    .split("/")
    .filter(Boolean)
    .map((name, i, parts) => ({
      name,
      path: "/" + parts.slice(0, i + 1).join("/"),
    })),
);
const visible = computed(() =>
  entries.value
    .filter(
      (x) =>
        (showHidden.value || !x.name.startsWith(".")) &&
        x.name.toLowerCase().includes(search.value.trim().toLowerCase()),
    )
    .sort((a, b) => {
      const k = sort.value;
      return (
        Number(b.directory) - Number(a.directory) ||
        (desc.value ? -1 : 1) *
          (k === "size"
            ? a.size - b.size
            : collator.compare(a[k] || "", b[k] || ""))
      );
    }),
);
function order(k) {
  desc.value = sort.value === k && !desc.value;
  sort.value = k;
}
async function load(target, position) {
  if (!active()) return;
  error.value = "";
  busy.value = true;
  try {
    const data = await api(url("browse", target || "."), "GET", undefined, {
      signal,
    });
    if (!active()) return;
    if (position !== undefined) cursor.value = position;
    else if (dir.value !== data.path) {
      history.value.splice(cursor.value + 1, Infinity, data.path);
      cursor.value++;
    }
    if (dir.value !== data.path) {
      search.value = "";
      if (remoteGrid.value) remoteGrid.value.scrollTop = 0;
    }
    dir.value = path.value = data.path;
    entries.value = data.entries.map((x) => ({
      ...x,
      path: join(data.path, x.name),
    }));
    expandedPath.value = "";
    selected.value = null;
    edit.value = "";
  } catch (e) {
    error.value = e.message;
    path.value = dir.value || target;
  } finally {
    busy.value = false;
  }
}
async function begin(op, x) {
  edit.value = op;
  selected.value = x;
  value.value = op === "rename" ? x.path : "";
  error.value = "";
  await nextTick();
  input.value?.focus();
  if (x && input.value)
    input.value.setSelectionRange(x.path.lastIndexOf("/") + 1, x.path.length);
}
async function submit() {
  if (disabled.value) return;
  const op = edit.value,
    v = value.value,
    x = selected.value;
  if (
    op === "mkdir" &&
    (!v.trim() || [".", ".."].includes(v) || v.includes("/"))
  ) {
    error.value = "Enter a folder name without slashes.";
    return;
  }
  if (op === "rename" && (!v.startsWith("/") || v === x.path)) {
    error.value = "Enter a different absolute path.";
    return;
  }
  busy.value = true;
  error.value = "";
  try {
    const extra =
      op === "rename"
        ? { destination: v }
        : op === "delete"
          ? { confirm: "true" }
          : {};
    await api(
      url(op, op === "mkdir" ? join(dir.value, v) : x.path, extra),
      "POST",
      {},
      { signal },
    );
    edit.value = "";
    await load(dir.value);
  } catch (e) {
    error.value = e.message;
  } finally {
    busy.value = false;
  }
}
function download(x) {
  const link = document.createElement("a");
  link.download = x.name;
  link.href = "/api/v1/" + url("download", x.path);
  link.click();
  jobs.push({
    key: ++serial,
    name: x.name,
    path: x.path,
    size: x.size,
    status: "Sent to browser",
    download: true,
  });
}
const localRows = computed(() => {
  const rows = new Map(),
    prefix = localDir.value ? localDir.value + "/" : "";
  for (const file of localFiles.value) {
    const full = file.webkitRelativePath || file.name;
    if (!full.startsWith(prefix)) continue;
    const rest = full.slice(prefix.length),
      [name] = rest.split("/");
    if (name)
      rows.set(name, {
        name,
        directory: rest.includes("/"),
        file,
        path: prefix + name,
      });
  }
  return [...rows.values()].sort(byName);
});
const candidates = computed(() => localRows.value.filter((x) => !x.directory));
const picked = computed(() =>
  candidates.value.filter((x) => chosen.value.has(x.path)),
);
function selectAll(yes) {
  chosen.value = new Set(yes ? candidates.value.map((x) => x.path) : []);
}
function openLocal(next) {
  localDir.value = next;
  selectAll(false);
}
function choose(files) {
  if (!files.length) return;
  localFiles.value = Array.from(files);
  localDir.value = files[0].webkitRelativePath?.split("/")[0] || "";
  selectAll(true);
  error.value = "";
}
function drop(e) {
  dragging.value = false;
  wide.value = false;
  if (
    [...(e.dataTransfer.items || [])].some(
      (item) => item.webkitGetAsEntry?.()?.isDirectory,
    )
  ) {
    error.value = "Use Choose folder to browse a local directory.";
    return;
  }
  choose(e.dataTransfer.files);
}
function send(job) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    request = xhr;
    xhr.open("PUT", "/api/v1/" + url("upload", job.path));
    xhr.responseType = "json";
    xhr.upload.onprogress = (e) => {
      job.sent = e.loaded;
      if (e.loaded >= job.size) job.status = "Finishing";
    };
    xhr.onerror = () => reject(Error("Connection lost"));
    xhr.onabort = () => reject(Error("Cancelled"));
    xhr.onload = () => {
      if (xhr.status === 401) expireSession();
      if (xhr.status >= 200 && xhr.status < 300) resolve();
      else reject(Error(xhr.response?.error || "Upload failed"));
    };
    xhr.send(job.file);
  });
}
function enqueue() {
  if (disabled.value || !picked.value.length) return;
  for (const x of picked.value)
    jobs.push({
      key: ++serial,
      name: x.name,
      path: join(dir.value, x.name),
      file: x.file,
      size: x.file.size,
      sent: 0,
      status: "Queued",
    });
  selectAll(false);
  drain();
}
async function drain() {
  if (running.value) return;
  running.value = true;
  try {
    for (const job of jobs) {
      if (!active()) break;
      if (job.status !== "Queued") continue;
      job.status = "Uploading";
      job.sent = 0;
      try {
        await send(job);
        job.status = "Uploaded";
        job.sent = job.size;
        job.file = null;
      } catch (e) {
        job.status = e.message;
        job.failed = true;
        job.file = null;
      } finally {
        request = null;
      }
    }
    if (active()) await load(dir.value);
  } finally {
    running.value = false;
  }
}
function cancel() {
  for (const j of jobs)
    if (j.status === "Queued") {
      j.status = "Cancelled";
      j.file = null;
    }
  request?.abort();
}
onBeforeUnmount(cancel);
</script>
<template>
  <section id="content">
    <div
      class="sftp"
      @dragover.prevent="dragging = true"
      @dragleave.self="dragging = false"
      @drop.prevent="drop"
    >
      <div class="sf-head">
        <div class="sf-line">
          <span class="sf-badge">SFTP</span
          ><strong
            >{{ profile?.ssh_user || "vermon-remote" }}@{{
              profile?.host || id
            }}</strong
          ><span>{{
            dir ? "Directory loaded" : busy ? "Connecting…" : "Not connected"
          }}</span>
        </div>
        <div class="sf-line">
          <button :aria-expanded="!wide" @click="wide = !wide">
            {{ wide ? "Show local" : "Remote only" }}</button
          ><button @click="routeTo(12)" :disabled="running">
            Connection settings
          </button>
        </div>
      </div>
      <div v-if="dragging" class="sf-drop" @dragleave="dragging = false">
        Drop files to select them for upload
      </div>
      <div v-if="error" class="sf-error" role="alert">
        {{ error }}<button @click="error = ''">Dismiss</button>
      </div>
      <div class="sf-panes" :class="{ 'sf-wide': wide }">
        <section class="sf-local" v-if="!wide">
          <div class="sf-bar">
            <h2>Local files</h2>
            <button @click="picker.click()">Choose files</button
            ><button @click="folderPicker.click()">Choose folder</button>
            <input
              ref="picker"
              type="file"
              hidden
              multiple
              @change="
                choose($event.target.files);
                $event.target.value = '';
              "
            />
            <input
              ref="folderPicker"
              type="file"
              hidden
              webkitdirectory
              multiple
              @change="
                choose($event.target.files);
                $event.target.value = '';
              "
            />
          </div>
          <div class="sf-line sf-location">
            <button
              v-if="localDir.includes('/')"
              @click="openLocal(parent(localDir))"
            >
              Up</button
            ><span>{{ localDir || "This device" }}</span>
          </div>
          <div class="sf-grid">
            <table v-if="localRows.length">
              <thead>
                <tr>
                  <th>
                    <input
                      type="checkbox"
                      aria-label="Select all local files"
                      :disabled="!candidates.length"
                      :checked="
                        !!picked.length && picked.length === candidates.length
                      "
                      @change="selectAll($event.target.checked)"
                    />
                  </th>
                  <th>Name</th>
                  <th>Size</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="x in localRows"
                  :key="x.path"
                  :class="{ marked: chosen.has(x.path) }"
                >
                  <td>
                    <input
                      v-if="!x.directory"
                      type="checkbox"
                      v-model="chosen"
                      :value="x.path"
                      :aria-label="'Select ' + x.name"
                    />
                  </td>
                  <td>
                    <button v-if="x.directory" @click="openLocal(x.path)">
                      <svg viewBox="0 0 24 24"><path :d="paths[7]" /></svg
                      >{{ x.name }}</button
                    ><span v-else :title="x.name">{{ x.name }}</span>
                  </td>
                  <td>{{ x.directory ? "—" : size(x.file.size) }}</td>
                </tr>
              </tbody>
            </table>
            <div v-else class="sf-empty">
              <svg viewBox="0 0 24 24">
                <path d="M12 16V3m-5 5 5-5 5 5M4 14v6h16v-6" /></svg
              ><strong>Drop files here</strong
              ><span
                >Choose files or open a folder on your device. Only selected
                files are uploaded.</span
              >
            </div>
          </div>
          <div class="sf-foot">
            <span
              >{{ picked.length }} selected ·
              {{ size(picked.reduce((n, x) => n + x.file.size, 0)) }}</span
            ><button
              class="sf-primary"
              :disabled="disabled || !picked.length || !!edit"
              :title="'Upload to ' + dir"
              @click="enqueue"
            >
              Upload →
            </button>
          </div>
        </section>
        <section class="sf-remote">
          <div class="sf-bar">
            <h2>Remote server</h2>
            <input
              v-model="search"
              type="search"
              aria-label="Find a file"
              placeholder="Find a file…"
            />
            <button :disabled="disabled" @click="begin('mkdir')">
              New folder
            </button>
            <button :disabled="busy || running" @click="load(dir || path)">
              Refresh
            </button>
          </div>
          <form class="sf-line sf-location" @submit.prevent="load(path)">
            <button
              type="button"
              :disabled="disabled || cursor <= 0"
              aria-label="Back"
              title="Back"
              @click="load(history[cursor - 1], cursor - 1)"
            >
              ←
            </button>
            <button
              type="button"
              :disabled="disabled || cursor >= history.length - 1"
              aria-label="Forward"
              title="Forward"
              @click="load(history[cursor + 1], cursor + 1)"
            >
              →
            </button>
            <button
              type="button"
              :disabled="disabled || dir === '/'"
              title="Parent directory"
              aria-label="Parent directory"
              @click="load(parent(dir))"
            >
              ↑
            </button>
            <button
              type="button"
              :disabled="busy || running"
              @click="load('.')"
            >
              Home
            </button>
            <input
              v-model="path"
              :disabled="busy || running"
              aria-label="Remote directory"
              required
            /><button :disabled="busy || running">Open</button>
          </form>
          <div class="sf-line sf-crumbs">
            <button v-if="dir" :disabled="disabled" @click="load('/')">
              /
            </button>
            <template v-for="c in crumbs" :key="c.path"
              ><button :disabled="disabled" @click="load(c.path)">
                {{ c.name }}</button
              ><span>/</span></template
            >
            <label
              ><input type="checkbox" v-model="showHidden" /> Hidden
              files</label
            >
          </div>
          <form v-if="edit" class="sf-line sf-edit" @submit.prevent="submit">
            <label v-if="edit !== 'delete'"
              >{{ edit === "mkdir" ? "Folder name" : "New path"
              }}<input
                ref="input"
                v-model="value"
                required
                @keydown.esc.prevent="edit = ''"
            /></label>
            <span v-else
              >Permanently delete {{ selected.path }} on {{ id }}?</span
            >
            <button type="button" :disabled="busy" @click="edit = ''">
              Cancel</button
            ><button :disabled="busy" :class="{ danger: edit === 'delete' }">
              {{
                edit === "mkdir"
                  ? "Create"
                  : edit === "delete"
                    ? "Delete file"
                    : "Save"
              }}
            </button>
          </form>
          <div class="sf-stage" :aria-busy="busy">
            <div v-if="busy" class="sf-busy" role="status">
              <span>Loading directory…</span>
            </div>
            <div class="sf-grid" ref="remoteGrid">
              <table v-if="dir">
                <thead>
                  <tr>
                    <th
                      v-for="[k, text] in [
                        ['name', 'Name'],
                        ['size', 'Size'],
                        ['modified', 'Modified'],
                        ['mode', 'Permissions'],
                      ]"
                      :key="k"
                    >
                      <button @click="order(k)">
                        {{ text }}{{ sort === k ? (desc ? " ↓" : " ↑") : "" }}
                      </button>
                    </th>
                    <th>Actions</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="x in visible"
                    :key="x.path"
                    :class="{ marked: selected?.path === x.path, expanded: expandedPath === x.path }"
                  >
                    <td>
                      <button
                        :disabled="disabled"
                        :title="x.name"
                        @click="x.directory ? load(x.path) : download(x)"
                      >
                        <svg
                          viewBox="0 0 24 24"
                          :class="{ folder: x.directory }"
                        >
                          <path
                            :d="
                              x.directory
                                ? paths[7]
                                : 'M5 3h9l5 5v13H5zM14 3v6h5'
                            "
                          /></svg
                        ><span>{{ x.name }}</span>
                      </button>
                    </td>
                    <td>{{ x.directory ? "—" : size(x.size) }}</td>
                    <td>{{ formatTime(x.modified) }}</td>
                    <td>
                      <code>{{ x.mode }}</code>
                    </td>
                    <td>
                      <button
                        class="sf-more"
                        :aria-label="'Actions for ' + x.name"
                        :aria-expanded="expandedPath === x.path"
                        @click="expandedPath = expandedPath === x.path ? '' : x.path"
                      >⋯</button>
                      <div class="sf-line">
                        <button
                          v-if="!x.directory"
                          :disabled="disabled"
                          @click="download(x)"
                        >
                          Download</button
                        ><button
                          :disabled="disabled"
                          @click="begin('rename', x)"
                        >
                          Rename</button
                        ><button
                          v-if="!x.directory"
                          class="destructive"
                          :disabled="disabled"
                          @click="begin('delete', x)"
                        >
                          Delete
                        </button>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
              <div v-if="!busy && !visible.length" class="sf-empty">
                {{
                  !dir
                    ? "Open a directory or review your SSH settings."
                    : entries.length
                      ? "No matching files"
                      : "This folder is empty."
                }}
              </div>
            </div>
          </div>
          <div class="sf-foot">
            <span>{{ visible.length }} of {{ entries.length }} items</span
            ><span>Downloads use your browser</span>
          </div>
        </section>
      </div>
      <section class="sf-queue">
        <div class="sf-bar">
          <h2>Transfers</h2>
          <span v-if="running">Keep this page open during uploads</span>
          <button v-if="running" @click="cancel">Cancel uploads</button
          ><button v-else :disabled="!jobs.length" @click="jobs = []">
            Clear history
          </button>
        </div>
        <div v-if="!jobs.length" class="sf-hint">
          Upload selected files to the current remote folder. Existing files are
          never overwritten.
        </div>
        <div v-else class="sf-log" aria-live="polite">
          <div class="sf-job" v-for="job in transfers" :key="job.key">
            <span>{{ job.download ? "↓ Download" : "↑ Upload" }}</span><strong
              :title="job.path"
              >{{ job.path }}</strong
            ><span>{{ size(job.size) }}</span>
            <progress
              v-if="!job.download"
              :value="job.sent"
              :max="job.size || 1"
              :aria-label="job.name"
            /><span v-else></span>
            <span :class="{ 'sf-fail': job.failed }">{{ job.status }}</span>
          </div>
        </div>
      </section>
    </div>
  </section>
</template>

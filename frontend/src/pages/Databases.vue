<script setup>
import {
  ref,
  computed,
  shallowRef,
  onMounted,
  onBeforeUnmount,
  reactive,
} from "vue";
import { usePage } from "../page";
import { api } from "../state";
import { exportBlob } from "../widgets";
import ConnectionNote from "../ConnectionNote.vue";
const { base, id, active, signal } = usePage();
const profile = ref(),
  schemas = ref([]),
  tables = shallowRef([]),
  db = ref(""),
  table = ref(""),
  tab = ref("Structure"),
  filter = ref(""),
  status = ref(""),
  busy = ref(false),
  failed = ref(false),
  result = shallowRef(),
  editor = ref();
const offset = ref(0),
  limit = ref(25),
  sort = ref(""),
  desc = ref(false),
  more = ref(false),
  where = ref(),
  columns = ref([]),
  conditions = ref([]);
let sequence = 0;
function addCondition() {
  conditions.value.push({
    id: ++sequence,
    column: columns.value[0] || "",
    op: "contains",
    value: "",
  });
}

const tabs = computed(() =>
  table.value
    ? ["Browse", "Structure", "SQL", "Search", "Indexes"]
    : ["Structure", "SQL"],
);

const matchingTables = computed(() =>
  tables.value.filter(([name]) =>
    name.toLowerCase().includes(filter.value.trim().toLowerCase()),
  ),
);
const local = ref(""),
  selected = ref(null),
  expanded = ref(false),
  grid = ref(),
  elapsed = ref(null),
  collapsed = ref(false);
const visible = computed(() => {
  const term = local.value.trim().toLowerCase();
  return (result.value?.rows || [])
    .map((row, index) => ({ row, index }))
    .filter(
      ({ row }) =>
        !term ||
        row.some((v) =>
          String(v ?? "NULL")
            .toLowerCase()
            .includes(term),
        ),
    );
});
const first = computed(() => (tab.value === "Browse" ? offset.value + 1 : 1));
const copyNotice = ref(null);
let copyTimer,
  copyAttempt = 0;
function resetCopy() {
  clearTimeout(copyTimer);
  copyAttempt++;
  copyNotice.value = null;
}
onBeforeUnmount(resetCopy);
async function copyClipped(event, value, index, column) {
  const text = event.currentTarget.firstElementChild;
  if (value === null || text.scrollWidth <= text.clientWidth) return;
  event.stopPropagation();
  resetCopy();
  const attempt = copyAttempt;
  try {
    await window.navigator.clipboard.writeText(String(value));
    if (attempt !== copyAttempt) return;
    copyNotice.value = { index, column, message: "Copied" };
  } catch {
    if (attempt !== copyAttempt) return;
    selected.value = index;
    copyNotice.value = { index, column, message: "Copy failed" };
  }
  copyTimer = setTimeout(resetCopy, 1800);
}
function setResult(data) {
  resetCopy();
  result.value = data;
  selected.value = null;
  local.value = "";
  if (grid.value) grid.value.scrollTop = 0;
}
function clearSQL() {
  draft.value = "";
  setResult(null);
  status.value = "SQL editor";
  elapsed.value = null;
  failed.value = false;
}
const quote = (s) => "`" + s.replaceAll("`", "``") + "`";
const drafts = reactive(new Map()),
  key = computed(() => JSON.stringify([db.value, table.value]));
const draft = computed({
  get: () =>
    drafts.get(key.value) ??
    (table.value ? "SELECT * FROM " + quote(table.value) + " LIMIT 100" : ""),
  set: (s) => drafts.set(key.value, s),
});
async function query(sql, args = [], database = db.value) {
  if (!active()) throw Error("Closed");
  return api(
    base + "database/query",
    "POST",
    { sql, args, database, confirm: true },
    { signal },
  );
}
async function task(fn, label = "Loading data…") {
  if (busy.value || !active()) return;
  const start = performance.now();
  busy.value = true;
  failed.value = false;
  elapsed.value = null;
  status.value = label;
  try {
    await fn();
    if (status.value !== label)
      elapsed.value = Math.round(performance.now() - start);
  } catch (e) {
    failed.value = true;
    status.value = e.message;
  } finally {
    busy.value = false;
  }
}
async function refresh() {
  status.value = "Loading databases…";
  const names = (await query("SHOW DATABASES", [], "")).rows.map((r) => r[0]);
  const name = names.includes(db.value)
    ? db.value
    : names.find(
        (n) => !/^(mysql|sys|information_schema|performance_schema)$/i.test(n),
      ) ||
      names[0] ||
      "";
  await selectDB(name, true, names);
}
async function changeSchema(event) {
  const input = event.target;
  const value = input.value;
  await task(() => selectDB(value));
  input.value = db.value;
}
async function selectDB(name, keep = false, names = schemas.value) {
  status.value = "Loading tables…";
  const rows = name ? (await query("SHOW FULL TABLES", [], name)).rows : [];
  const retain =
    keep && name === db.value && rows.some(([t]) => t === table.value);
  if (db.value !== name) filter.value = "";
  schemas.value = names;
  db.value = name;
  tables.value = rows;
  if (retain && tab.value === "SQL") {
    status.value = "Databases refreshed";
    return;
  }
  if (retain) return show(tab.value);
  return openTable("", "Structure");
}
function openTable(name, next = "Browse") {
  if (name && matchMedia("(max-width: 700px)").matches) collapsed.value = true;
  setResult(null);
  table.value = name;
  columns.value = [];
  sort.value = "";
  desc.value = false;
  where.value = null;
  offset.value = 0;
  conditions.value = [];
  return show(next);
}
async function show(next) {
  if (tab.value !== next) setResult(null);
  tab.value = next;
  if (next === "SQL") {
    status.value = "SQL editor";
    return;
  }
  if (!table.value) {
    status.value = db.value
      ? tables.value.length + " tables / views"
      : "No databases available";
    return;
  }
  status.value =
    next === "Browse"
      ? "Loading rows…"
      : next === "Indexes"
        ? "Loading indexes…"
        : "Loading columns…";
  const name = quote(table.value);
  if (next === "Search") {
    if (!columns.value.length)
      columns.value = (await query("SHOW FULL COLUMNS FROM " + name)).rows.map(
        (r) => r[0],
      );
    if (!conditions.value.length) addCondition();
    for (const row of conditions.value)
      if (!columns.value.includes(row.column)) row.column = columns.value[0];
    status.value = "Search all rows in " + table.value;
    return;
  }
  if (next === "Browse") return browse(offset.value);
  const r = await query(
    (next === "Structure" ? "SHOW FULL COLUMNS FROM " : "SHOW INDEX FROM ") +
      name,
  );
  setResult(r);
  status.value =
    r.rows.length +
    (next === "Structure" ? " columns" : " index entries") +
    (r.truncated ? " · truncated" : "");
}
async function changeLimit(event) {
  const input = event.target;
  const value = Number(input.value);
  await task(() => browse(0, { limit: value }));
  input.value = String(limit.value);
}
async function browse(start = 0, changes = {}) {
  const next = {
    limit: limit.value,
    sort: sort.value,
    desc: desc.value,
    where: where.value,
    ...changes,
  };
  start = Math.max(0, start);
  status.value = "Loading rows…";
  const sql =
    "SELECT * FROM " +
    quote(table.value) +
    (next.where ? " WHERE " + next.where.sql : "") +
    (next.sort
      ? " ORDER BY " + quote(next.sort) + (next.desc ? " DESC" : " ASC")
      : "") +
    " LIMIT " +
    (next.limit + 1) +
    " OFFSET " +
    start;
  const r = await query(sql, next.where?.args);
  offset.value = start;
  limit.value = next.limit;
  sort.value = next.sort;
  desc.value = next.desc;
  where.value = next.where;
  tab.value = "Browse";
  columns.value = r.columns;
  more.value = !!r.rows.length && (r.truncated || r.rows.length > next.limit);
  r.rows = r.rows.slice(0, next.limit);
  setResult(r);
  status.value =
    (r.rows.length
      ? "Rows " + (start + 1) + "–" + (start + r.rows.length)
      : "0 rows") + (r.truncated ? " · Response size limit reached" : "");
}
function order(c) {
  return browse(0, { sort: c, desc: sort.value === c && !desc.value });
}
function apply() {
  const args = [],
    labels = [];
  const clauses = conditions.value.map(({ column, op, value }) => {
    const field = quote(column),
      unary = op.endsWith("NULL");
    if (!unary) args.push(value);
    labels.push([column, op, ...(unary ? [] : [value])].join(" "));
    return op === "contains"
      ? "LOCATE(?, " + field + ") > 0"
      : field + " " + op + (unary ? "" : " ?");
  });
  return browse(0, {
    where: { sql: clauses.join(" AND "), args, label: labels.join(" AND ") },
  });
}
function reset() {
  return browse(0, { where: null });
}
function run(event) {
  if (busy.value || event?.repeat || event?.detail > 1) return;
  const input = editor.value,
    sql =
      input.value.slice(input.selectionStart, input.selectionEnd) ||
      input.value;
  if (!sql.trim()) {
    failed.value = true;
    elapsed.value = null;
    status.value = "Enter a query first";
    return;
  }
  task(async () => {
    setResult(null);
    const r = await query(sql);
    if (!r.columns) {
      status.value =
        r.affected_rows + " rows affected · Last insert ID " + r.last_insert_id;
      return;
    }
    setResult(r);
    status.value =
      r.rows.length + " rows" + (r.truncated ? " · truncated" : "");
  }, "Executing SQL…");
}
onMounted(() =>
  task(async () => {
    status.value = "Checking connection…";
    profile.value = await api(base + "remote", "GET", undefined, { signal });
    if (profile.value.database) await refresh();
    else
      status.value =
        "Refresh databases to connect or review connection settings below.";
  }),
);
function save() {
  const r = result.value;
  const cell = (v) => {
    let s = String(v ?? "");
    if (/^\s*[=+@-]|^[\t\r\n]/.test(s)) s = "'" + s;
    return '"' + s.replaceAll('"', '""') + '"';
  };
  exportBlob(
    new Blob(
      [
        [r.columns, ...r.rows]
          .map((row) => row.map(cell).join(","))
          .join("\r\n"),
      ],
      { type: "text/csv;charset=utf-8" },
    ),
    "vermon-query.csv",
  );
}
</script>
<template>
  <section id="content">
    <div
      class="db-browser"
      :class="{ 'db-collapsed': collapsed }"
      :aria-busy="busy"
    >
      <div class="db-side">
        <div class="db-bar">
          <strong>Explorer</strong
          ><button :disabled="busy" @click="task(refresh)">
            Refresh databases
          </button>
        </div>
        <label class="db-caption"
          >Database<select
            :value="db"
            :disabled="busy || !schemas.length"
            @change="changeSchema"
          >
            <option v-if="!schemas.length" value="">Select database</option>
            <option v-for="name in schemas" :key="name" :value="name">
              {{ name }}
            </option>
          </select></label
        >
        <input
          v-model="filter"
          type="search"
          placeholder="Find a table…"
          aria-label="Find a table"
        />
        <div class="db-count">
          <strong>Tables &amp; views</strong
          ><span>{{ matchingTables.length }} / {{ tables.length }}</span>
        </div>
        <div class="db-tree">
          <button
            v-for="[t, type] in matchingTables"
            :key="t"
            class="db-leaf"
            :aria-current="table === t"
            :disabled="busy"
            @click="task(() => openTable(t))"
          >
            {{ t }}<small v-if="type === 'VIEW'">View</small>
          </button>
          <p v-if="!matchingTables.length && !busy">
            {{ filter ? "No matching tables" : "No tables loaded" }}
          </p>
        </div>
      </div>
      <div class="db-main">
        <div class="db-bar db-path">
          <button
            class="db-toggle"
            :aria-expanded="!collapsed"
            @click="collapsed = !collapsed"
          >
            {{ collapsed ? "Show explorer" : "Hide explorer" }}
          </button>
          <span>{{ id }}</span><template v-if="db"
            ><span>/</span
            ><button
              :disabled="busy"
              @click="task(() => openTable('', 'Structure'))"
            >
              {{ db }}
            </button></template
          >
          <template v-if="table"
            ><span>/</span><strong>{{ table }}</strong></template
          >
        </div>
        <div class="db-tabs">
          <button
            v-for="name in tabs"
            :key="name"
            :disabled="busy"
            :aria-current="tab === name"
            @click="task(() => show(name))"
          >
            {{ !table && name === "Structure" ? "Tables" : name }}
          </button>
        </div>
        <div class="db-status" role="status" :class="{ 'db-error': failed }">
          <span v-if="!busy">{{ status }}</span><small
            v-if="elapsed !== null && elapsed > 0"
            >{{ elapsed }} ms</small
          >
          <button
            v-if="table && tab !== 'SQL'"
            :disabled="busy"
            @click="task(() => show(tab))"
          >
            {{ failed ? "Retry" : "Refresh" }}
          </button>
          <button v-else-if="failed && tab !== 'SQL'" @click="task(refresh)">
            Retry
          </button>
        </div>
        <div class="db-panel">
          <div v-if="busy" class="db-loading" role="status">
            <div>{{ status }}</div>
          </div>
          <template v-if="tab === 'SQL'">
            <textarea
              v-model="draft"
              ref="editor"
              class="sql-editor"
              aria-label="SQL editor"
              spellcheck="false"
              placeholder="Write a query or select a statement to run…"
              @keydown.ctrl.enter.prevent="run"
              @keydown.meta.enter.prevent="run"
            />
            <div class="db-bar db-actions">
              <span
                >Ctrl / ⌘ + Enter · Runs the selection or full query
                immediately</span
              >
              <button :disabled="busy" @click="clearSQL">Clear</button>
              <button class="db-primary" :disabled="busy" @click="run">
                {{ busy ? "Running…" : "Run SQL" }}
              </button>
            </div>
          </template>
          <div
            v-else-if="!table && tables.length"
            class="query-output"
            :inert="busy"
          >
            <table>
              <thead>
                <tr>
                  <th>Table</th>
                  <th>Type</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="[name, type] in matchingTables" :key="name">
                  <td>
                    <button
                      class="db-name"
                      @click="task(() => openTable(name))"
                    >
                      {{ name }}
                    </button>
                  </td>
                  <td>{{ type === "VIEW" ? "View" : "Table" }}</td>
                  <td>
                    <div class="db-bar">
                      <button
                        v-for="n in ['Browse', 'Structure', 'Search']"
                        :key="n"
                        @click="task(() => openTable(name, n))"
                      >
                        {{ n }}
                      </button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
            <p v-if="!matchingTables.length" class="db-empty">
              No matching tables
            </p>
          </div>
          <form
            v-else-if="tab === 'Search'"
            class="db-search"
            :inert="busy"
            @submit.prevent="task(apply)"
          >
            <div
              v-for="(row, i) in conditions"
              :key="row.id"
              class="db-condition"
            >
              <label
                >Column<select v-model="row.column" required>
                  <option v-for="c in columns" :key="c" :value="c">
                    {{ c }}
                  </option>
                </select></label
              >
              <label
                >Operator<select v-model="row.op">
                  <option
                    v-for="op in [
                      'contains',
                      '=',
                      '<>',
                      '>',
                      '<',
                      '>=',
                      '<=',
                      'IS NULL',
                      'IS NOT NULL',
                    ]"
                    :key="op"
                    :value="op"
                  >
                    {{ op }}
                  </option>
                </select></label
              >
              <label
                >Value<input
                  v-model="row.value"
                  :placeholder="
                    row.op.endsWith('NULL') ? 'Not required' : 'Search value'
                  "
                  :disabled="row.op.endsWith('NULL')"
              /></label>
              <button
                v-if="conditions.length > 1"
                type="button"
                :aria-label="'Remove condition ' + (i + 1)"
                @click="conditions.splice(i, 1)"
              >
                Remove
              </button>
            </div>
            <div class="db-bar db-actions">
              <span v-if="conditions.length > 1">Match all conditions</span>
              <button type="button" @click="addCondition">
                + Add condition
              </button>
              <button
                class="db-primary"
                :disabled="
                  !conditions.length || conditions.some((r) => !r.column)
                "
              >
                Go
              </button>
            </div>
          </form>
          <div
            v-if="
              !table &&
              db &&
              !tables.length &&
              !busy &&
              tab !== 'SQL' &&
              !failed
            "
            class="db-empty"
          >
            This database has no visible tables or views.
          </div>
          <template v-if="result">
            <div class="db-bar db-tools">
              <input
                type="search"
                v-model="local"
                placeholder="Filter loaded rows…"
                aria-label="Filter loaded rows"
                @input="selected = null"
              />
              <span>{{
                local
                  ? visible.length + " of " + result.rows.length + " rows"
                  : result.columns.length + " columns"
              }}</span>
              <button :aria-pressed="expanded" @click="expanded = !expanded">
                {{ expanded ? "Compact" : "Wrap text" }}
              </button>
              <button
                v-if="result.rows.length"
                title="Download all loaded rows"
                @click="save"
              >
                Export CSV
              </button>
            </div>
            <div v-if="tab === 'Browse'" class="db-bar db-pager" :inert="busy">
              <button class="db-chip" v-if="where" @click="task(reset)">
                {{ where.label }} ×
              </button>
              <select
                :value="limit"
                aria-label="Rows per page"
                @change="changeLimit"
              >
                <option v-for="n in [25, 50, 100, 250]" :key="n" :value="n">
                  {{ n }} rows
                </option>
              </select>
              <button
                :disabled="!offset"
                @click="task(() => browse(offset - limit))"
              >
                Previous
              </button>
              <span>{{
                result.rows.length
                  ? first + "–" + (offset + result.rows.length)
                  : "0 rows"
              }}</span>
              <button
                :disabled="!more"
                @click="task(() => browse(offset + result.rows.length))"
              >
                Next
              </button>
            </div>
            <div
              ref="grid"
              class="query-output db-data"
              :class="{ 'db-wrap': expanded }"
            >
              <table>
                <thead>
                  <tr>
                    <th scope="col">#</th>
                    <th
                      v-for="(c, i) in result.columns"
                      :key="i"
                      scope="col"
                      :aria-sort="
                        tab === 'Browse' && sort === c
                          ? desc
                            ? 'descending'
                            : 'ascending'
                          : undefined
                      "
                    >
                      <button
                        v-if="tab === 'Browse'"
                        :disabled="busy"
                        @click="task(() => order(c))"
                      >
                        {{ c
                        }}{{ sort === c ? (desc ? " ↓" : " ↑") : " ↕" }}</button
                      ><template v-else>{{ c }}</template>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="{ row, index } in visible"
                    :key="index"
                    :class="{ 'db-picked': selected === index }"
                    @click="selected = selected === index ? null : index"
                  >
                    <td>
                      <button
                        :aria-label="'Inspect row ' + (first + index)"
                        :aria-expanded="selected === index"
                      >
                        {{ first + index }}
                      </button>
                    </td>
                    <td
                      v-for="(v, j) in row"
                      :key="j"
                      class="db-value"
                      @click="copyClipped($event, v, index, j)"
                    >
                      <span
                        :class="{
                          'db-null': v === null,
                          'db-number': typeof v === 'number',
                        }"
                        >{{ v === null ? "NULL" : String(v) }}</span
                      >
                      <small
                        v-if="
                          copyNotice?.index === index && copyNotice.column === j
                        "
                        class="db-copy-note"
                        role="status"
                        >{{ copyNotice.message }}</small
                      >
                    </td>
                  </tr>
                </tbody>
              </table>
              <div v-if="!visible.length" class="db-empty">
                {{
                  result.rows.length
                    ? "No matches on this page"
                    : "No matching rows"
                }}
                <button v-if="local" @click="local = ''">Clear filter</button>
              </div>
            </div>
            <div v-if="selected !== null" class="db-detail">
              <div class="db-bar">
                <strong>Row {{ first + selected }}</strong
                ><button @click="selected = null">Close details</button>
              </div>
              <dl>
                <div v-for="(c, j) in result.columns" :key="j">
                  <dt>{{ c }}</dt>
                  <dd :class="{ 'db-null': result.rows[selected][j] === null }">
                    {{ result.rows[selected][j] ?? "NULL" }}
                  </dd>
                </div>
              </dl>
            </div>
            <small v-else-if="visible.length"
              >Click a truncated value to copy it. Select a row number to
              inspect the full row.</small
            >
          </template>
        </div>
      </div>
    </div>
    <ConnectionNote
      v-if="profile"
      :text="
        profile.db_auth === 'socket'
          ? 'SSH key only · vermon-db-socket · Local MySQL socket'
          : 'MySQL password · vermon-db-tunnel · Port 3306'
      "
    />
  </section>
</template>

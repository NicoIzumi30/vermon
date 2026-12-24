export const pages = [
  "Fleet Overview",
  "Server Overview",
  "Services",
  "Processes",
  "Live Logs",
  "Terminal",
  "Databases",
  "File Manager",
  "Server Security",
  "Security Center",
  "Audit Logs",
  "Notifications",
  "Settings",
];

export const paths = [
  "M3 3h7v9H3zM14 3h7v5h-7zM3 16h7v5H3zM14 12h7v9h-7z",
  "M3 3h18v7H3zM3 14h18v7H3zM7 6h1M7 17h1",
  "M3 7h5m5 0h8M3 17h9m5 0h4M8 5h5v4H8zM12 15h5v4h-5z",
  "M2 12h5l3-9 4 18 3-9h5",
  "M5 3h14v18H5zM9 8h6M9 12h6M9 16h4",
  "M4 5l7 7-7 7M13 19h7",
  "M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0",
  "M2 19V5h8l2 3h10v11z",
  "M12 2l9 4v6q0 5-9 10-9-5-9-10V6zM8 12l3 3 5-6",
  "M5 10h14v11H5zM8 10V7a4 4 0 1 1 8 0v3M12 14v3",
  "M8 5H4v16h16V5h-4M8 3h8v4H8zM8 12h8M8 16h5",
  "M4 17h16l-2-4V9a6 6 0 0 0-12 0v4zM10 21h4",
  "M12 3v2m0 14v2M3 12h2m14 0h2M5 5l2 2m10 10 2 2M5 19l2-2M17 7l2-2M5 12a7 7 0 1 0 14 0 7 7 0 1 0-14 0M9 12a3 3 0 1 0 6 0 3 3 0 1 0-6 0",
];
import { reactive, computed } from "vue";
type Host = { id: string; name: string; online: boolean };
export const state = reactive({
  signed: false,
  error: "",
  page: 0,
  revision: 0,
  hosts: [] as Host[],
  server: "",
  result: "",
  title: "",
  subtitle: "",
  open: false,
});
export const label = (h: Host) =>
  h.name + " · " + (h.online ? "Online" : "Offline");
export const scope = computed(() => {
  if ([0, 9, 10, 11].includes(state.page)) return "All servers";
  const h = state.hosts.find((s) => s.id === state.server);
  return h ? label(h) : "No server";
});
export function updateServerOptions(hosts: Host[]) {
  state.hosts = hosts.map(({ id, name, online }) => ({ id, name, online }));
  if (!hosts.some((s) => s.id === state.server))
    state.server = hosts[0]?.id || "";
}
export function routeTo(index: number, id = state.server) {
  state.open = false;
  if (index === 5 && state.page === 5 && id === state.server) return;
  Object.assign(state, {
    server: id,
    page: index,
    result: "",
    title: "",
    subtitle: "",
    revision: state.revision + 1,
  });
  window.scrollTo(0, 0);
}
export function expireSession() {
  Object.assign(state, {
    signed: false,
    server: "",
    hosts: [],
    error: "Session expired. Sign in again.",
  });
  routeTo(0);
}
export async function api(
  path: string,
  method = "GET",
  data?: unknown,
  options: RequestInit = {},
) {
  const r = await fetch("/api/v1/" + path, {
    ...options,
    method,
    headers:
      data === undefined
        ? options.headers
        : { "Content-Type": "application/json" },
    body: data === undefined ? undefined : JSON.stringify(data),
  });
  if (r.status === 401 && state.signed && path !== "auth/login")
    expireSession();
  if (!r.ok)
    throw Object.assign(
      Error((await r.json().catch(() => ({}))).error || r.status),
      { status: r.status },
    );
  return r.json();
}

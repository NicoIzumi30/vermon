import { ref, shallowRef, onMounted, onBeforeUnmount } from "vue";
import { api, state } from "./state";
import { fleetClock } from "./metrics.mjs";

type Tick = { passive: boolean; resources: boolean; history: boolean };
type Report = { name?: string; online?: boolean; last_seen?: string };

export function usePage() {
  const run = state.revision,
    id = state.server,
    base = "servers/" + encodeURIComponent(id) + "/";
  const controller = new AbortController();
  const active = () =>
    run === state.revision && state.signed && !controller.signal.aborted;
  const show = (msg: string) => {
    if (active()) state.result = msg;
  };
  const read = (path: string, passive = false) =>
    api(path, "GET", undefined, {
      signal: AbortSignal.any([controller.signal, AbortSignal.timeout(15000)]),
      headers: passive ? { "X-Vermon-Poll": "1" } : {},
    });
  const refreshing = ref(false),
    live = ref("Updating…"),
    ok = ref(false);
  let clock: ReturnType<typeof fleetClock> | undefined;
  function poll(fn: (tick: Tick) => Promise<void>) {
    onMounted(() => {
      clock = fleetClock(async (opts: Tick) => {
        refreshing.value = true;
        try {
          await fn(opts);
        } catch (e) {
          if (active()) {
            ok.value = false;
            live.value = "Update failed · retrying";
            show((e as Error).message);
          }
        } finally {
          refreshing.value = false;
        }
      });
      clock.manual();
    });
  }
  function report(data: Report) {
    if (!active()) return;
    const host = state.hosts.find((h) => h.id === id);
    if (host && data.name) {
      Object.assign(host, { name: data.name, online: data.online });
      state.subtitle =
        data.name +
        " · " +
        (data.online ? "Online" : "Offline") +
        " · Last report " +
        (data.last_seen ? new Date(data.last_seen).toLocaleString() : "Never");
    }
    ok.value = data.online !== false;
    live.value =
      (ok.value ? "Live" : "Last known data") +
      " · " +
      new Date().toLocaleTimeString();
  }
  function mount(fn: () => Promise<void>) {
    onMounted(async () => {
      try {
        await fn();
      } catch (e) {
        show((e as Error).message);
      }
    });
  }
  onBeforeUnmount(() => {
    controller.abort();
    clock?.stop();
  });
  return {
    id,
    base,
    read,
    show,
    active,
    poll,
    report,
    refreshing,
    live,
    ok,
    refresh: () => clock?.manual(),
    mount,
    signal: controller.signal,
  };
}

export function useReport(endpoint: string, global = false) {
  const page = usePage();
  const data = shallowRef(),
    failed = ref(false);
  page.poll(async ({ resources, passive }) => {
    if (!resources && !failed.value) return;
    try {
      const result = await page.read(
        (global ? "" : page.base) + endpoint,
        passive,
      );
      if (!page.active()) return;
      data.value = result;
      failed.value = false;
      page.report(result ?? {});
    } catch {
      failed.value = true;
      page.ok.value = false;
      page.live.value = "Update failed · retrying";
    }
  });
  return { ...page, data, failed };
}

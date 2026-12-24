export const measures = [
  [
    "cpu",
    "CPU",
    "M5 5h14v14H5zM9 9h6v6H9zM9 2v3m6-3v3M9 19v3m6-3v3M2 9h3m-3 6h3M19 9h3m-3 6h3",
  ],
  [
    "ram",
    "memory",
    "M2 6h20v11H2zM6 10v3m4-3v3m4-3v3m4-3v3M5 17v3m5-3v3m4-3v3m5-3v3",
  ],
  ["disk", "disk", "M2 13l4-9h12l4 9v7H2zM2 13h20M6 16h1m3 0h1"],
];
export function weighted(hosts, key) {
  const samples = hosts
    .filter((s) => s.online && s.stats?.[key])
    .map((s) => s.stats[key]);
  const capacity = samples.reduce((n, x) => n + x.capacity, 0);
  if (!capacity) return null;
  return {
    capacity,
    count: samples.length,
    percent: samples.reduce((n, x) => n + x.percent * x.capacity, 0) / capacity,
  };
}
export const pct = (n) => Number(n.toFixed(1)) + "%";
// One clock per mounted fleet view. Never queue a backlog after a hidden tab.
export function fleetClock(update) {
  let timer,
    busy = false,
    stopped = false,
    tick = 0,
    resume = false;
  async function refresh(manual = false) {
    if (stopped || document.hidden || busy) return;
    busy = true;
    try {
      await update({
        passive: !manual,
        resources: tick % 3 === 0,
        history: tick % 6 === 0,
      });
      tick = (tick + 1) % 6;
    } finally {
      busy = false;
      if (resume && !stopped && !document.hidden) {
        resume = false;
        tick = 0;
        refresh();
      }
    }
  }
  function visibility() {
    clearInterval(timer);
    if (stopped || document.hidden) return;
    tick = 0;
    timer = setInterval(() => refresh(), 10000);
    if (busy) resume = true;
    else refresh();
  }
  document.addEventListener("visibilitychange", visibility);
  if (!document.hidden) timer = setInterval(() => refresh(), 10000);
  return {
    manual() {
      if (!busy) {
        tick = 0;
        return refresh(true);
      }
    },
    stop() {
      stopped = true;
      clearInterval(timer);
      document.removeEventListener("visibilitychange", visibility);
    },
  };
}

export function serviceState(unit) {
  if (unit.active === "failed" || unit.sub === "failed") return "Failed";
  if (unit.load !== "loaded") return "Unavailable";
  if (unit.active === "inactive") return "Stopped";
  if (unit.active === "active")
    return unit.sub === "running" ? "Running" : "Active";
  return "Changing";
}

export function serviceActions(unit) {
  if (!unit.control) return [];
  switch (serviceState(unit)) {
    case "Active":
    case "Running":
      return ["Stop", "Restart", "Reload"];
    case "Stopped":
    case "Failed":
      return ["Start", "Restart"];
    default:
      return [];
  }
}

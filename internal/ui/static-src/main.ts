import "./main.css";
import {
  createIcons,
  ClipboardCheck,
  Database,
  ExternalLink,
  GitBranch,
  History,
  LayoutGrid,
  Link2,
  ListChecks,
  Menu,
  Network,
  Radar,
  Sparkles,
  ShieldCheck,
  Workflow,
  X,
} from "lucide";
import { AppState, createState } from "./state";
import {
  fetchJSON,
  setSync,
  setText,
  escapeHtml,
  escapeAttr,
  formatDateTime,
  fromDateTimeLocalValue,
  humanize,
  clone,
  nextName,
  toast,
  toDateTimeLocalValue,
  truncate,
} from "./utils";
import { renderTopology, renderTopologyLegend } from "./topology";
import { initScanPanel, renderScanPanel } from "./scan";
import { initRegistryPanel, renderRegistryPanel } from "./registry";
import { initUnmanagedPanel, renderUnmanagedPanel } from "./unmanaged";
import { initTrafficPanel, renderTrafficPanel } from "./traffic";
import { initBuilderPanel } from "./builder";
import { initRunbooksPanel, renderRunbooksPanel } from "./runbooks";
import { initSupplyChainPanel, renderSupplyChainPanel } from "./supplychain";
import { initSetsPanel, renderSets, selectedSetName } from "./sets";
import { initDisplaySwitcher } from "./display";

// ── Bootstrap ────────────────────────────────────────
const state: AppState = createState();
void initDisplaySwitcher();

// Monotonic request tokens discard responses from a partition the user has
// already navigated away from (out-of-order fetch completion).
let partitionRequestSeq = 0;
let historyRequestSeq = 0;
let rolloutsRequestSeq = 0;
let flagsRequestSeq = 0;
const builder = initBuilderPanel({
  getSelectedPartition: () => state.selectedPartition,
  onOpenPartition: (name: string) => { selectPartition(name).catch(handleError); },
  onOpenConnections: () => activatePanel("registryPanel"),
  onToast: toast,
  onError: handleError,
});

// Restore persisted refresh interval from localStorage.
const SAVED_INTERVAL_KEY = "guardian.refreshIntervalMs";
try {
  const saved = localStorage.getItem(SAVED_INTERVAL_KEY);
  if (saved !== null) {
    const n = Number(saved);
    if (Number.isFinite(n) && n >= 1_000 && n <= 120_000) {
      state.refreshIntervalMs = n;
    }
  }
} catch { /* localStorage unavailable */ }

const REFRESH_MIN_MS = 1_000;
const REFRESH_MAX_MS = 120_000;

function baseRefreshMs(): number {
  return state.refreshIntervalMs;
}

function fastRefreshMs(): number {
  return Math.max(2_000, Math.floor(baseRefreshMs() / 5));
}

function hiddenRefreshMs(): number {
  return Math.min(REFRESH_MAX_MS, baseRefreshMs() * 3);
}

function rolloutsRefreshMs(): number {
  return Math.min(REFRESH_MAX_MS, baseRefreshMs() * 3);
}

const FAST_REFRESH_BURST_MS = 60_000;
const STALE_SNAPSHOT_AFTER_MS = 60_000;

const THEME_KEY = "strata.theme";
const LEGACY_THEME_KEY = "guardian.theme";
const THEMES = ["system", "midnight", "daylight", "graphite", "ocean", "forest"];

function resolveTheme(theme: string): string {
  if (theme !== "system") return THEMES.includes(theme) ? theme : "midnight";
  try {
    return window.matchMedia("(prefers-color-scheme: light)").matches ? "daylight" : "midnight";
  } catch {
    return "midnight";
  }
}

function initThemePicker(): void {
  const select = document.getElementById("themeSelect") as HTMLSelectElement | null;
  let saved = "system";
  try {
    const stored = localStorage.getItem(THEME_KEY) || localStorage.getItem(LEGACY_THEME_KEY);
    if (stored && THEMES.includes(stored)) saved = stored;
  } catch { /* localStorage unavailable */ }
  applyTheme(saved);
  watchSystemTheme();
  if (!select) return;
  select.value = saved;
  select.addEventListener("change", () => applyTheme(select.value));
}

function applyTheme(theme: string): void {
  const next = THEMES.includes(theme) ? theme : "system";
  const resolved = resolveTheme(next);
  document.documentElement.setAttribute("data-theme", resolved);
  document.documentElement.dataset.themePreference = next;
  try { localStorage.setItem(THEME_KEY, next); } catch { /* ignore */ }
  const select = document.getElementById("themeSelect") as HTMLSelectElement | null;
  if (select && select.value !== next) select.value = next;
  window.dispatchEvent(new CustomEvent("strata:themechange", {
    detail: { preference: next, resolved },
  }));
}

function watchSystemTheme(): void {
  try {
    const media = window.matchMedia("(prefers-color-scheme: light)");
    media.addEventListener?.("change", () => {
      let preference = "system";
      try { preference = localStorage.getItem(THEME_KEY) || "system"; } catch { /* ignore */ }
      if (preference === "system") applyTheme("system");
    });
  } catch { /* matchMedia unavailable */ }
}

// ── Mobile navigation ────────────────────────────────
function initMobileSidebar(): void {
  const toggle = document.getElementById("sidebarToggle");
  const sidebar = document.getElementById("sidebar");
  const backdrop = document.getElementById("sidebarBackdrop");
  if (!toggle || !sidebar || !backdrop) return;
  const setOpen = (open: boolean) => {
    sidebar.classList.toggle("is-open", open);
    backdrop.hidden = !open;
    toggle.setAttribute("aria-expanded", String(open));
  };
  toggle.addEventListener("click", () => setOpen(!sidebar.classList.contains("is-open")));
  backdrop.addEventListener("click", () => setOpen(false));
  sidebar.addEventListener("click", (event) => {
    const target = event.target as HTMLElement;
    if (target.closest(".nav-item")) setOpen(false);
  });
  window.addEventListener("resize", () => {
    if (window.innerWidth > 900) setOpen(false);
  });
}

// ── Ask Strata drawer ────────────────────────────────
function defaultAgentBaseUrl(): string {
  const host = window.location.hostname || "localhost";
  const proto = window.location.protocol === "https:" ? "https:" : "http:";
  const isLoopback =
    host === "localhost" ||
    host === "127.0.0.1" ||
    host === "::1" ||
    host === "[::1]";
  const isIP = /^\d{1,3}(?:\.\d{1,3}){3}$/.test(host) || host.includes(":");
  if (!isLoopback && !isIP) {
    const dot = host.indexOf(".");
    if (dot > 0) return `${proto}//agent.${host.slice(dot + 1)}`;
  }
  const urlHost = host.includes(":") && !host.startsWith("[") ? `[${host}]` : host;
  return `${proto}//${urlHost}:9191`;
}

function agentBaseUrl(): string {
  const configured = (window as unknown as { STRATA_AGENT_URL?: string }).STRATA_AGENT_URL;
  return (configured || defaultAgentBaseUrl()).replace(/\/$/, "");
}

function askStrataUrl(): string {
  const context = `Guardian · ${window.location.pathname}${window.location.search}`;
  return `${agentBaseUrl()}/embed/ask?context=${encodeURIComponent(context)}`;
}

function initAskStrata(): void {
  const drawer = document.getElementById("askStrataDrawer");
  const frame = document.getElementById("askStrataFrame") as HTMLIFrameElement | null;
  const external = document.getElementById("askStrataExternal") as HTMLAnchorElement | null;
  const close = document.getElementById("askStrataClose") as HTMLButtonElement | null;
  let previousFocus: HTMLElement | null = null;
  const button = document.getElementById("askStrataButton");
  const open = () => {
    const url = askStrataUrl();
    if (frame) frame.src = url;
    if (external) external.href = url;
    previousFocus = document.activeElement as HTMLElement | null;
    if (drawer) drawer.hidden = false;
    button?.setAttribute("aria-expanded", "true");
    window.setTimeout(() => close?.focus(), 30);
  };
  const hide = () => {
    if (drawer) drawer.hidden = true;
    button?.setAttribute("aria-expanded", "false");
    previousFocus?.focus();
  };
  button?.addEventListener("click", () => {
    if (drawer?.hidden === false) hide();
    else open();
  });
  close?.addEventListener("click", hide);
  drawer?.addEventListener("click", (event) => {
    if (event.target === drawer) hide();
  });
  window.addEventListener("keydown", (event) => {
    if (!drawer || drawer.hidden) return;
    if (event.key === "Escape") {
      hide();
      return;
    }
    if (event.key !== "Tab") return;
    const focusable = Array.from(drawer.querySelectorAll<HTMLElement>(
      'a[href], button:not([disabled]), iframe, input, select, textarea, [tabindex]:not([tabindex="-1"])'
    ));
    if (focusable.length === 0) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  });
}

// ── Command palette ──────────────────────────────────
interface PaletteCommand {
  group: string;
  label: string;
  hint?: string;
  run: () => void;
}

let paletteCommands: PaletteCommand[] = [];
let paletteActive = 0;

function buildPaletteCommands(): PaletteCommand[] {
  const panels: Array<[string, string]> = [
    ["Overview", "overviewPanel"],
    ["Traffic", "trafficPanel"],
    ["Topology", "topologyPanel"],
    ["Rollouts", "rolloutsPanel"],
    ["Feature flags", "flagsPanel"],
    ["History", "historyPanel"],
    ["Scan & Import", "scanPanel"],
    ["Unmanaged Stacks", "unmanagedPanel"],
    ["Pushers & Repos", "registryPanel"],
    ["Build", "builderPanel"],
    ["Runbooks", "runbooksPanel"],
    ["Supply chain", "supplyChainPanel"],
  ];
  const commands: PaletteCommand[] = panels.map(([label, panel]) => ({
    group: "Go to",
    label,
    hint: "panel",
    run: () => activatePanel(panel),
  }));
  for (const partition of state.overview?.partitions ?? []) {
    commands.push({
      group: "Partitions",
      label: partition.name,
      hint: partition.health ?? "partition",
      run: () => { selectPartition(partition.name).catch(handleError); },
    });
  }
  return commands;
}

function renderPalette(query = ""): void {
  const list = document.getElementById("commandList");
  if (!list) return;
  const needle = query.trim().toLowerCase();
  const filtered = paletteCommands.filter((command) =>
    `${command.group} ${command.label}`.toLowerCase().includes(needle)
  );
  paletteActive = Math.max(0, Math.min(paletteActive, filtered.length - 1));
  if (filtered.length === 0) {
    list.innerHTML = '<div class="command-empty">No matching commands.</div>';
    return;
  }
  let lastGroup = "";
  list.innerHTML = filtered.map((command, index) => {
    const group = command.group !== lastGroup
      ? `<div class="command-group">${escapeHtml(command.group)}</div>`
      : "";
    lastGroup = command.group;
    return `${group}<button type="button" class="command-item${index === paletteActive ? " is-active" : ""}" data-command-index="${index}">
      <span>${escapeHtml(command.label)}</span>
      ${command.hint ? `<kbd>${escapeHtml(command.hint)}</kbd>` : ""}
    </button>`;
  }).join("");
  list.querySelectorAll<HTMLElement>("[data-command-index]").forEach((element) => {
    element.addEventListener("click", () => {
      const index = Number(element.dataset.commandIndex);
      const command = filtered[index];
      if (!command) return;
      closeCommandPalette();
      command.run();
    });
  });
  // Keep the active row in view.
  list.querySelector<HTMLElement>(".command-item.is-active")?.scrollIntoView({ block: "nearest" });
}

function openCommandPalette(): void {
  paletteCommands = buildPaletteCommands();
  paletteActive = 0;
  const root = document.getElementById("commandPalette");
  const input = document.getElementById("commandSearch") as HTMLInputElement | null;
  if (!root || !input) return;
  root.classList.remove("hidden");
  input.value = "";
  renderPalette();
  window.setTimeout(() => input.focus(), 20);
}

function closeCommandPalette(): void {
  document.getElementById("commandPalette")?.classList.add("hidden");
}

function initCommandPalette(): void {
  document.getElementById("commandTrigger")?.addEventListener("click", openCommandPalette);
  const root = document.getElementById("commandPalette");
  const input = document.getElementById("commandSearch") as HTMLInputElement | null;
  root?.addEventListener("click", (event) => {
    if (event.target === root) closeCommandPalette();
  });
  input?.addEventListener("input", () => {
    paletteActive = 0;
    renderPalette(input.value);
  });
  input?.addEventListener("keydown", (event) => {
    const filtered = paletteCommands.filter((command) =>
      `${command.group} ${command.label}`.toLowerCase().includes(input.value.trim().toLowerCase())
    );
    if (event.key === "ArrowDown") {
      event.preventDefault();
      paletteActive = Math.min(paletteActive + 1, filtered.length - 1);
      renderPalette(input.value);
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      paletteActive = Math.max(paletteActive - 1, 0);
      renderPalette(input.value);
    } else if (event.key === "Enter") {
      event.preventDefault();
      const command = filtered[paletteActive];
      if (command) {
        closeCommandPalette();
        command.run();
      }
    } else if (event.key === "Escape") {
      closeCommandPalette();
    }
  });
  window.addEventListener("keydown", (event) => {
    if (root && !root.classList.contains("hidden") && event.key === "Tab") {
      const card = root.querySelector<HTMLElement>(".command-palette-card");
      if (card) {
        const focusable = Array.from(card.querySelectorAll<HTMLElement>(
          'input, button:not([disabled]), a[href], [tabindex]:not([tabindex="-1"])'
        ));
        if (focusable.length > 0) {
          const first = focusable[0];
          const last = focusable[focusable.length - 1];
          if (event.shiftKey && document.activeElement === first) {
            event.preventDefault();
            last.focus();
          } else if (!event.shiftKey && document.activeElement === last) {
            event.preventDefault();
            first.focus();
          }
        }
      }
    }
    const target = event.target as HTMLElement | null;
    const typing = target?.tagName === "INPUT" || target?.tagName === "TEXTAREA" || target?.isContentEditable;
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
      event.preventDefault();
      if (root?.classList.contains("hidden")) openCommandPalette();
      else closeCommandPalette();
      return;
    }
    if (!typing && event.key === "/") {
      event.preventDefault();
      openCommandPalette();
    }
  });
}

document.addEventListener("DOMContentLoaded", () => {
  createIcons({
    icons: {
      LayoutGrid,
      Link2,
      ClipboardCheck,
      Workflow,
      Network,
      GitBranch,
      History,
      Radar,
      Sparkles,
      ShieldCheck,
      ExternalLink,
      X,
      Menu,
      ListChecks,
      Database,
    },
    attrs: { "stroke-width": 1.75 },
  });
  initThemePicker();
  initCommandPalette();
  initAskStrata();
  initMobileSidebar();
  hydrateStateFromLocation();
  wireEvents();
  bootstrap().catch(handleError);
});

async function bootstrap(): Promise<void> {
  activatePanel(state.activePanel, state.selectedPartition ? "existing" : undefined);
  await refreshOverview();
  scheduleNextOverviewRefresh();
  if (state.activePanel === "rolloutsPanel" && state.selectedPartition) {
    scheduleRolloutsRefresh();
  }
}

function scheduleNextOverviewRefresh(): void {
  if (state.refreshTimer !== undefined) {
    window.clearTimeout(state.refreshTimer);
  }
  state.refreshTimer = window.setTimeout(async () => {
    try {
      await refreshOverview(state.activePanel !== "historyPanel" && state.activePanel !== "rolloutsPanel");
    } catch {
      // Keep polling after transient fetch errors.
    } finally {
      scheduleNextOverviewRefresh();
    }
  }, nextOverviewRefreshDelayMs());
}

function nextOverviewRefreshDelayMs(): number {
  if (document.hidden) {
    return hiddenRefreshMs();
  }
  if (Date.now() < state.fastRefreshUntil || hasActivePartitionTransitions()) {
    return fastRefreshMs();
  }
  return baseRefreshMs();
}

function hasActivePartitionTransitions(): boolean {
  const detail = state.detail;
  if (!detail) {
    return false;
  }
  if (String(detail?.health?.status ?? "").toLowerCase() === "pending") {
    return true;
  }
  const intents = Array.isArray(detail?.intents) ? detail.intents : [];
  for (const intent of intents) {
    switch (String(intent?.status ?? "")) {
      case "Checking":
      case "Diffing":
      case "Applying":
      case "Destroying":
      case "Ready":
      case "Blocked":
        return true;
      default:
        break;
    }
  }
  const services = Array.isArray(detail?.health?.services) ? detail.health.services : [];
  return services.some((svc: any) => svc?.taskActive === true);
}

function armFastRefreshBurst(durationMs = FAST_REFRESH_BURST_MS): void {
  const until = Date.now() + durationMs;
  if (until > state.fastRefreshUntil) {
    state.fastRefreshUntil = until;
  }
}

// ── Rollouts refresh ─────────────────────────────────
function scheduleRolloutsRefresh(): void {
  if (state.rolloutsRefreshTimer !== undefined) {
    window.clearTimeout(state.rolloutsRefreshTimer);
  }
  state.rolloutsRefreshTimer = window.setTimeout(async () => {
    try {
      if (state.activePanel === "rolloutsPanel") {
        await ensureRolloutsLoaded(true);
      }
      if (state.activePanel === "flagsPanel") {
        await ensureFlagsLoaded(true);
      }
    } catch {
      // Keep polling after transient fetch errors.
    } finally {
      scheduleRolloutsRefresh();
    }
  }, rolloutsRefreshMs());
}

function clearRolloutsRefresh(): void {
  if (state.rolloutsRefreshTimer !== undefined) {
    window.clearTimeout(state.rolloutsRefreshTimer);
    state.rolloutsRefreshTimer = undefined;
  }
}

// ── Overview ─────────────────────────────────────────
async function refreshOverview(loadSelected = true): Promise<void> {
  setSync("Refreshing…");
  state.overview = await fetchJSON("/api/overview");
  renderSummary();
  renderPartitionBrowser();
  if (state.activePanel === "trafficPanel") {
    renderTrafficPanel(true).catch(handleError);
  }

  const current = state.selectedPartition;
  const names = (state.overview?.partitions ?? []).map((p: any) => p.name as string);

  const partitionViews = ["topologyPanel", "rolloutsPanel", "historyPanel"];
  if (!current && names.length > 0 && partitionViews.includes(state.activePanel)) {
    await selectPartition(names[0], false);
    setSync("Updated just now");
    return;
  }

  if (current && names.includes(current) && loadSelected) {
    await selectPartition(current, false);
  } else if (!names.length) {
    state.selectedPartition = "";
    state.detail = null;
    state.history = null;
    state.rollouts = null;
    state.rolloutExecutions = [];
    state.flags = null;
    state.flagsLoading = false;
    state.flagsError = "";
    state.expandedRolloutKeys = {};
    renderPartitionDetail();
    renderHistory();
    renderRollouts();
    renderFlags();
    renderTopologyPanel();
    syncLocationState();
  }
  if (!state.selectedPartition) {
    renderPartitionDetail();
  }
  setSync("Updated just now");
}

async function selectPartition(name: string, announce = true): Promise<void> {
  if (!name) return;
  const requestSeq = ++partitionRequestSeq;
  armFastRefreshBurst();
  const samePartition = state.selectedPartition === name;
  state.selectedPartition = name;
  state.activityDrawer = { intentName: "", data: null, loading: false, error: "" };
  if (!samePartition) {
    state.expandedAssetKey = "";
    state.expandedRolloutKeys = {};
    state.diagnosticDetails = {};
    state.detail = null;
    state.history = null;
    state.historyLoading = false;
    state.historyError = "";
    state.rollouts = null;
    state.rolloutsLoading = false;
    state.rolloutsError = "";
    state.rolloutExecutions = [];
    state.rolloutExecutionsLoading = false;
    state.rolloutExecutionsError = "";
    state.flags = null;
    state.flagsLoading = false;
    state.flagsError = "";
  }
  syncLocationState();
  renderPartitionBrowser();
  if (!samePartition) {
    // Do not leave the previous partition's hero/cards on screen while the
    // new detail request is in flight. MonoFS reads can take tens of seconds
    // under load; stale content looked like the switch was ignored.
    renderPartitionDetail();
    renderHistory();
    renderRollouts();
    renderFlags();
    renderTopologyPanel();
    renderPageChrome();
  }
  let detail: any;
  try {
    detail = await fetchJSON(`/api/partitions/${encodeURIComponent(name)}`);
  } catch (error) {
    if (requestSeq === partitionRequestSeq && state.selectedPartition === name) {
      const hero = document.getElementById("heroContent");
      if (hero) {
        hero.className = "empty-state text-sm text-text-muted";
        hero.textContent = `Could not load ${name}: ${error instanceof Error ? error.message : "request failed"}`;
      }
    }
    throw error;
  }
  if (requestSeq !== partitionRequestSeq || state.selectedPartition !== name) {
    return;
  }
  state.detail = detail;
  renderPartitionDetail();
  renderHistory();
  renderRollouts();
  renderFlags();
  renderTopologyPanel();
  renderPageChrome();
  if (state.activePanel === "historyPanel") {
    ensureHistoryLoaded().catch(handleError);
  }
  if (state.activePanel === "rolloutsPanel") {
    ensureRolloutsLoaded(samePartition).catch(handleError);
    scheduleRolloutsRefresh();
  }
  if (state.activePanel === "flagsPanel") {
    ensureFlagsLoaded(samePartition).catch(handleError);
    scheduleRolloutsRefresh();
  }
  if (state.activePanel === "builderPanel" && !samePartition) {
    builder.render();
  }
}

// ── Panel activation ─────────────────────────────────
type PanelScope = "new" | "existing";

function activatePanel(panelId: string, scope?: PanelScope): void {
  state.activePanel = panelId;
  syncLocationState();

  document.querySelectorAll(".panel").forEach((panel) => {
    const isActive = panel.id === panelId;
    panel.classList.toggle("active", isActive);
    panel.classList.toggle("hidden", !isActive);
  });
  document.querySelectorAll("[data-tab-target]").forEach((btn) => {
    btn.classList.toggle("active", (btn as HTMLElement).dataset.tabTarget === panelId);
  });
  const navTarget = ["topologyPanel", "rolloutsPanel", "flagsPanel", "historyPanel", "setPanel"].includes(panelId)
    ? "overviewPanel"
    : panelId === "scanPanel" ? "unmanagedPanel" : panelId;
  document.querySelectorAll<HTMLElement>(".nav-item[data-tab-target]").forEach((btn) => {
    const active = btn.dataset.tabTarget === navTarget;
    btn.classList.toggle("active", active);
    if (active) btn.setAttribute("aria-current", "page");
    else btn.removeAttribute("aria-current");
  });
  document.querySelectorAll<HTMLElement>("[data-adopt-tab]").forEach((btn) => {
    btn.classList.toggle("active", btn.dataset.adoptTab === panelId);
  });

  const targetPartition = scope === "existing" ? state.selectedPartition : "";
  const resetTarget = scope === "new";

  renderPartitionBrowser();
  renderPartitionDetail();
  renderHistory();
  renderRollouts();
  renderFlags();
  if (panelId === "scanPanel" || panelId === "unmanagedPanel") {
    renderScanPanel({ targetPartition, resetTarget });
    renderUnmanagedPanel({ targetPartition, resetTarget });
  }
  if (
    ["topologyPanel", "rolloutsPanel", "historyPanel"].includes(panelId) &&
    !state.selectedPartition
  ) {
    const first = (state.overview?.partitions ?? [])[0]?.name as string | undefined;
    if (first) {
      void selectPartition(first, false).catch(handleError);
    }
  }
  if (panelId === "registryPanel") {
    renderRegistryPanel({ targetPartition, resetTarget });
  }
  if (panelId === "builderPanel") {
    if (scope === "new") {
      builder.open();
    } else if (scope === "existing" && state.selectedPartition) {
      builder.open(state.selectedPartition);
    } else {
      builder.render();
    }
  }
  if (panelId === "trafficPanel") {
    renderTrafficPanel(true).catch(handleError);
  }
  if (panelId === "runbooksPanel") {
    renderRunbooksPanel().catch(handleError);
  }
  if (panelId === "supplyChainPanel") {
    renderSupplyChainPanel().catch(handleError);
  }
  renderPageChrome();
  renderSets();

  if (panelId === "historyPanel" && state.selectedPartition) {
    ensureHistoryLoaded().catch(handleError);
  }
  if (panelId === "rolloutsPanel" && state.selectedPartition) {
    ensureRolloutsLoaded(true).catch(handleError);
    scheduleRolloutsRefresh();
  }
  if (panelId === "flagsPanel" && state.selectedPartition) {
    ensureFlagsLoaded(true).catch(handleError);
    scheduleRolloutsRefresh();
  }
  if (panelId !== "rolloutsPanel" && panelId !== "flagsPanel") {
    clearRolloutsRefresh();
  }
}

// ── URL state ─────────────────────────────────────────
function hydrateStateFromLocation(): void {
  const params = new URLSearchParams(window.location.search);
  const partition = params.get("partition");
  if (partition) state.selectedPartition = partition.trim();
  const set = params.get("set");
  if (set) state.selectedSet = set.trim();
  const panel = params.get("panel");
  if (["overviewPanel", "trafficPanel", "builderPanel", "runbooksPanel", "supplyChainPanel", "topologyPanel", "rolloutsPanel", "flagsPanel", "historyPanel", "scanPanel", "registryPanel", "unmanagedPanel", "setPanel"].includes(panel ?? "")) {
    state.activePanel = panel!;
  }
  const rawLimit = Number.parseInt(params.get("historyLimit") ?? "", 10);
  if (Number.isFinite(rawLimit) && rawLimit > 0) state.historyOptions.limit = rawLimit;
  const since = params.get("historySince");
  if (since) state.historyOptions.since = since;
  const until = params.get("historyUntil");
  if (until) state.historyOptions.until = until;
  syncHistoryControlsFromState();
}

function syncLocationState(): void {
  const params = new URLSearchParams(window.location.search);
  if (state.selectedPartition) params.set("partition", state.selectedPartition);
  else params.delete("partition");
  if (state.activePanel && state.activePanel !== "overviewPanel") params.set("panel", state.activePanel);
  else params.delete("panel");
  if (state.selectedSet) params.set("set", state.selectedSet);
  else params.delete("set");
  if (state.historyOptions.limit !== 10) params.set("historyLimit", String(state.historyOptions.limit));
  else params.delete("historyLimit");
  if (state.historyOptions.since) params.set("historySince", state.historyOptions.since);
  else params.delete("historySince");
  if (state.historyOptions.until) params.set("historyUntil", state.historyOptions.until);
  else params.delete("historyUntil");
  const query = params.toString();
  window.history.replaceState(null, "", `${window.location.pathname}${query ? `?${query}` : ""}`);
}

async function fetchPartitionHistory(name: string): Promise<any> {
  const params = new URLSearchParams();
  params.set("limit", String(state.historyOptions.limit));
  if (state.historyOptions.since) params.set("since", state.historyOptions.since);
  if (state.historyOptions.until) params.set("until", state.historyOptions.until);
  return fetchJSON(`/api/partitions/${encodeURIComponent(name)}/history?${params.toString()}`);
}

async function fetchPartitionRollouts(name: string): Promise<any> {
  const since = new Date(Date.now() - 6 * 60 * 60 * 1000).toISOString();
  return fetchJSON(`/api/partitions/${encodeURIComponent(name)}/rollouts?limit=10&since=${encodeURIComponent(since)}`);
}

async function fetchPartitionRolloutExecutions(name: string): Promise<any[]> {
  const response = await fetchJSON(`/api/rollouts?all=true&partition=${encodeURIComponent(name)}`);
  return Array.isArray(response?.rollouts) ? response.rollouts : [];
}

async function fetchPartitionFlags(name: string): Promise<any> {
  return fetchJSON(`/api/flags?partition=${encodeURIComponent(name)}`);
}

async function ensureFlagsLoaded(force = false): Promise<void> {
  if (!state.selectedPartition) {
    state.flags = null;
    state.flagsLoading = false;
    state.flagsError = "";
    renderFlags();
    return;
  }
  if (state.flagsLoading) return;
  if (!force && state.flags) {
    renderFlags();
    return;
  }
  const partition = state.selectedPartition;
  const requestSeq = ++flagsRequestSeq;
  state.flagsLoading = true;
  state.flagsError = "";
  renderFlags();
  try {
    const result = await fetchPartitionFlags(partition);
    if (requestSeq !== flagsRequestSeq || state.selectedPartition !== partition) return;
    state.flags = result;
  } catch (error: any) {
    if (requestSeq !== flagsRequestSeq || state.selectedPartition !== partition) return;
    state.flags = null;
    state.flagsError = error?.message ?? "Failed to load feature flags.";
  } finally {
    if (requestSeq === flagsRequestSeq) {
      state.flagsLoading = false;
      renderFlags();
      renderPageChrome();
    }
  }
}

function syncHistoryControlsFromState(): void {
  const limitInput = document.getElementById("historyLimit") as HTMLInputElement | null;
  if (limitInput) limitInput.value = String(state.historyOptions.limit);
  const sinceInput = document.getElementById("historySince") as HTMLInputElement | null;
  if (sinceInput) sinceInput.value = toDateTimeLocalValue(state.historyOptions.since);
  const untilInput = document.getElementById("historyUntil") as HTMLInputElement | null;
  if (untilInput) untilInput.value = toDateTimeLocalValue(state.historyOptions.until);
}

function readHistoryControlsIntoState(): void {
  const limitInput = document.getElementById("historyLimit") as HTMLInputElement | null;
  const parsedLimit = Number.parseInt(limitInput?.value ?? "", 10);
  state.historyOptions.limit = Number.isFinite(parsedLimit) && parsedLimit > 0 ? parsedLimit : 10;
  const sinceInput = document.getElementById("historySince") as HTMLInputElement | null;
  state.historyOptions.since = fromDateTimeLocalValue(sinceInput?.value ?? "");
  const untilInput = document.getElementById("historyUntil") as HTMLInputElement | null;
  state.historyOptions.until = fromDateTimeLocalValue(untilInput?.value ?? "");
}

async function applyHistoryFilters(): Promise<void> {
  readHistoryControlsIntoState();
  syncLocationState();
  if (!state.selectedPartition) {
    renderHistory();
    return;
  }
  await ensureHistoryLoaded(true);
}

async function resetHistoryFilters(): Promise<void> {
  state.historyOptions = { limit: 10, since: "", until: "" };
  syncHistoryControlsFromState();
  await applyHistoryFilters();
}

async function ensureHistoryLoaded(force = false): Promise<void> {
  if (!state.selectedPartition) {
    state.history = null;
    state.historyLoading = false;
    state.historyError = "";
    renderHistory();
    renderPageChrome();
    return;
  }
  if (state.historyLoading) {
    return;
  }
  if (!force && state.history) {
    renderHistory();
    renderPageChrome();
    return;
  }

  const partition = state.selectedPartition;
  const requestSeq = ++historyRequestSeq;
  state.historyLoading = true;
  state.historyError = "";
  renderHistory();
  renderPageChrome();
  try {
    const history = await fetchPartitionHistory(partition);
    if (requestSeq !== historyRequestSeq || state.selectedPartition !== partition) {
      return;
    }
    state.history = history;
  } catch (error: any) {
    if (requestSeq !== historyRequestSeq || state.selectedPartition !== partition) {
      return;
    }
    state.history = null;
    state.historyError = error?.message ?? "Failed to load history.";
    throw error;
  } finally {
    if (requestSeq === historyRequestSeq) {
      state.historyLoading = false;
      renderHistory();
      renderPageChrome();
    }
  }
}

async function ensureRolloutsLoaded(force = false): Promise<void> {
  if (!state.selectedPartition) {
    state.rollouts = null;
    state.rolloutsLoading = false;
    state.rolloutsError = "";
    state.rolloutExecutions = [];
    state.rolloutExecutionsLoading = false;
    state.rolloutExecutionsError = "";
    renderRollouts();
    renderPageChrome();
    return;
  }
  if (state.rolloutsLoading) {
    return;
  }
  if (!force && state.rollouts) {
    renderRollouts();
    renderPageChrome();
    return;
  }

  const partition = state.selectedPartition;
  const requestSeq = ++rolloutsRequestSeq;
  state.rolloutsLoading = true;
  state.rolloutsError = "";
  state.rolloutExecutionsLoading = true;
  state.rolloutExecutionsError = "";
  renderRollouts();
  renderPageChrome();
  try {
    const [historyResult, executionResult] = await Promise.allSettled([
      fetchPartitionRollouts(partition),
      fetchPartitionRolloutExecutions(partition),
    ]);
    if (requestSeq !== rolloutsRequestSeq || state.selectedPartition !== partition) {
      return;
    }
    if (historyResult.status === "fulfilled") {
      state.rollouts = historyResult.value;
    } else {
      state.rollouts = null;
      state.rolloutsError = historyResult.reason?.message ?? "Failed to load rollout history.";
    }
    if (executionResult.status === "fulfilled") {
      state.rolloutExecutions = executionResult.value;
    } else {
      state.rolloutExecutions = [];
      state.rolloutExecutionsError = executionResult.reason?.message ?? "Failed to load active rollouts.";
    }
  } finally {
    if (requestSeq === rolloutsRequestSeq) {
      state.rolloutsLoading = false;
      state.rolloutExecutionsLoading = false;
      renderRollouts();
      renderPageChrome();
    }
  }
}

// ── Render: summary strip ─────────────────────────────
function renderSummary(): void {
  const s = state.overview?.summary ?? {};
  setText("summaryPartitions", s.partitions ?? 0);
  setText("summaryIntents", s.intents ?? 0);
  setText("summaryAssets", s.assets ?? 0);
  setText("summaryStable", s.healthyAssets ?? s.servicesHealthy ?? 0);
  setText("summaryAttention", s.attentionAssets ?? s.servicesAttention ?? 0);
  setText("summaryFailed", s.failingAssets ?? s.failedIntents ?? 0);
  const line = document.getElementById("overviewHealthLine");
  if (line) {
    line.innerHTML = `<strong>${s.partitions ?? 0} applications</strong>
      <span class="sep">·</span><span><span class="status-dot status-dot-healthy"></span> ${s.healthyAssets ?? 0} healthy</span>
      <span><span class="status-dot status-dot-attention"></span> ${s.attentionAssets ?? 0} attention</span>
      <span><span class="status-dot status-dot-failing"></span> ${s.failingAssets ?? 0} failing</span>
      <span class="right">${s.assets ?? 0} assets across ${s.intents ?? 0} intents</span>`;
  }
}

// ── Render: partition browser (sidebar vs app-grid) ───
function renderPartitionBrowser(): void {
  const showOverviewChooser = state.activePanel === "overviewPanel" && !state.selectedPartition;

  renderSets();
  if (showOverviewChooser) {
    renderAppGrid();
  } else {
    clearAppGrid();
  }
}

function clearPartitionList(): void {
  const el = document.getElementById("partitionList");
  if (el) { el.className = "grid gap-1"; el.innerHTML = ""; }
}

function clearAppGrid(): void {
  const el = document.getElementById("appGrid");
  if (el) { el.className = "grid grid-cols-[repeat(auto-fill,minmax(230px,1fr))] gap-2.5"; el.innerHTML = ""; }
}

function renderPartitionList(): void {
  const container = document.getElementById("partitionList");
  if (!container) return;
  if (!state.overview) {
    container.className = "grid gap-1 loading-state text-sm text-text-muted";
    container.textContent = "Loading partitions…";
    return;
  }
  const search = (document.getElementById("partitionSearch") as HTMLInputElement)?.value.trim().toLowerCase() ?? "";
  const partitions = (state.overview?.partitions ?? []).filter((p: any) => {
    if (!search) return true;
    return `${p.name} ${Object.keys(p.labels ?? {}).join(" ")} ${Object.values(p.labels ?? {}).join(" ")}`.toLowerCase().includes(search);
  });
  if (!partitions.length) {
    container.className = "grid gap-1 empty-state text-sm text-text-muted";
    container.textContent = "No partitions available.";
    return;
  }
  container.className = "grid gap-1";
  container.innerHTML = partitions.map((item: any) => {
    const active = item.name === state.selectedPartition;
    const diagnostic = joinDiagnosticLines([
      item.errors?.join("\n"),
      item.lastDisplayStatus ? `Last known status: ${item.lastDisplayStatus}` : "",
    ]);
    return `
      <button class="partition-list-item ${active ? "active" : ""}" data-partition="${escapeAttr(item.name)}">
        <div class="partition-list-title">
          <strong>${escapeHtml(item.name)}</strong>
          ${renderBadge(item.health, item.displayStatus, `${item.name} status`, diagnostic, `partition:${item.name}`)}
        </div>
        ${item.originLabel ? `<div class="partition-list-origin"><span class="origin-pill origin-${escapeAttr(item.origin ?? "native")}" title="${escapeAttr(item.originDetail ?? "")}">${escapeHtml(item.originLabel)}</span></div>` : ""}
        <div class="partition-list-meta">
          <span>${item.intentCount ?? 0} intents</span>
          <span>${item.assetCount ?? 0} assets</span>
          <span>${item.healthyAssets ?? item.servicesHealthy ?? 0} stable</span>
          ${(item.rolloutStrategies ?? []).length ? `<span class="partition-list-rollout">${(item.rolloutStrategies ?? []).map((strategy: string) => escapeHtml(rolloutStrategyLabel(strategy))).join(" · ")}</span>` : ""}
        </div>
      </button>
    `;
  }).join("");
  container.querySelectorAll<HTMLElement>("[data-partition]").forEach((btn) => {
    btn.addEventListener("click", () => selectPartition(btn.dataset.partition!).catch(handleError));
  });
}

function renderAppGrid(): void {
  const container = document.getElementById("appGrid");
  if (!container) return;
  const search = ((document.getElementById("appGridSearch") as HTMLInputElement)?.value ?? "").trim().toLowerCase();
  const allPartitions = (state.overview?.partitions ?? []).filter((p: any) => {
    if (!search) return true;
    return `${p.name} ${Object.values(p.labels ?? {}).join(" ")}`.toLowerCase().includes(search);
  });
  const partitions = allPartitions.slice(0, 12);
  if (!partitions.length) {
    container.className = "grid grid-cols-[repeat(auto-fill,minmax(230px,1fr))] gap-2.5 empty-state text-sm text-text-muted";
    container.textContent = state.overview ? "No partitions match the filter." : "Loading partitions…";
    return;
  }
  container.className = "grid grid-cols-[repeat(auto-fill,minmax(230px,1fr))] gap-2.5";
  container.innerHTML = partitions.map((item: any) => {
    const active = item.name === state.selectedPartition;
    const labels = tileLabelEntries(item.labels ?? {});
    return `
      <button class="app-tile ${active ? "active" : ""}" data-partition="${escapeAttr(item.name)}" data-health="${escapeAttr(item.health ?? "neutral")}">
        <div class="app-tile-body">
          <div class="app-tile-name">${escapeHtml(item.name)}</div>
          ${(item.errors ?? []).length ? `<div class="app-tile-error" title="${escapeAttr((item.errors ?? []).join("\n"))}"><span class="badge badge-failing">Error</span><span>${escapeHtml(item.errors[0])}</span></div>` : ""}
          ${item.originLabel ? `<div class="app-tile-origin"><span class="origin-pill origin-${escapeAttr(item.origin ?? "native")}" title="${escapeAttr(item.originDetail ?? "")}">${escapeHtml(item.originLabel)}</span></div>` : ""}
          ${labels.length ? `<div class="app-tile-labels">${labels.map((l: string) => `<span class="app-tile-label">${escapeHtml(l)}</span>`).join("")}</div>` : ""}
          ${(item.rolloutStrategies ?? []).length ? `<div class="app-tile-rollout">${(item.rolloutStrategies ?? []).map((strategy: string) => rolloutStrategyBadge(strategy)).join("")}</div>` : ""}
          <div class="app-tile-status-row">
            <span class="status-row">
              <span class="status-dot status-dot-${escapeAttr(item.health ?? "neutral")}"></span>
              <span>${escapeHtml(item.displayStatus ?? humanize(item.health ?? "neutral"))}</span>
            </span>
          </div>
          <div class="app-tile-meta">
            <span class="app-tile-meta-item">${item.intentCount ?? 0} intents</span>
            <span class="app-tile-meta-item">${item.assetCount ?? 0} assets</span>
            <span class="app-tile-meta-item">${item.healthyAssets ?? item.servicesHealthy ?? 0} healthy</span>
          </div>
        </div>
      </button>
    `;
  }).join("");
  if (allPartitions.length > partitions.length) {
    const hint = document.createElement("div");
    hint.className = "app-grid-hint";
    hint.textContent = `Showing ${partitions.length} of ${allPartitions.length} partitions. Use the set tree or search to narrow the list.`;
    container.appendChild(hint);
  }
  container.querySelectorAll<HTMLElement>("[data-partition]").forEach((tile) => {
    tile.addEventListener("click", () => selectPartition(tile.dataset.partition!).catch(handleError));
  });
}

function compilerErrorAction(message: string, hint?: string): string {
  if (hint && hint.trim()) return hint.trim();
  const lower = (message || "").toLowerCase();
  if (lower.includes("capacity poolset") && lower.includes("not found")) {
    return "Seed or create the referenced Atlas CapacityPoolSet (for the chart: atlas.defaultPoolSet.enabled=true or run seed-atlas-default-poolset.sh), mirror /atlas/v1 to this Guardian store or set ATLAS_URL/ATLAS_TOKEN on guardiand, then reconcile the partition.";
  }
  if (lower.includes("has no enabled pool")) {
    return "Enable at least one Kubernetes CapacityPool in the referenced CapacityPoolSet, or remove defaults.capacity from the partition.";
  }
  if (lower.includes("guardian_atlas_pools_enabled")) {
    return "Set GUARDIAN_ATLAS_POOLS_ENABLED=true on guardiand (the Helm chart sets this when atlas.enabled=true), then restart guardiand.";
  }
  if (lower.includes("conflicts with defaults.targetpusher")) {
    return "Remove defaults.targetPusher from the partition config, or add the atlas.strata.io/allow-capacity-override=true label to opt into a static target.";
  }
  if (lower.includes("load atlas capacity pool set")) {
    return "Check ATLAS_URL/ATLAS_TOKEN and MonoFS connectivity from guardiand to the Atlas state store, then reconcile again.";
  }
  return "Review the compiler message below, fix the referenced partition config or intent/payload manifest, then re-push and reconcile the partition.";
}

function renderCompilerDiagnostic(detail: any): string {
  const message = String(detail?.compilerError ?? "").trim();
  if (!message) return "";
  const action = compilerErrorAction(message, detail?.compilerHint);
  return `
    <div class="compiler-diagnostic" role="alert">
      <div class="compiler-diagnostic-message"><span class="badge badge-failing">Compiler error</span><span class="compiler-diagnostic-text">${escapeHtml(message)}</span></div>
      <div class="compiler-diagnostic-action"><strong>Action:</strong> ${escapeHtml(action)}</div>
    </div>
  `;
}

// ── Render: partition detail ──────────────────────────
function setOverviewPlaceholders(intentsText: string, servicesText: string): void {
  for (const [id, text] of [["intentCards", intentsText], ["serviceHealthCards", servicesText]] as const) {
    const el = document.getElementById(id);
    if (!el) continue;
    el.className = "empty-state text-sm text-text-muted";
    el.textContent = text;
  }
}

function renderPartitionDetail(): void {
  const detail = state.detail;
  const hero = document.getElementById("heroContent");
  renderAssignments();
  if (!hero) return;

  if (state.activePanel !== "overviewPanel") {
    renderPageChrome();
    return;
  }

  if (!detail) {
    hero.className = "loading-state text-sm text-text-muted";
    hero.textContent = state.selectedPartition
      ? `Loading ${state.selectedPartition}…`
      : "Select a partition to inspect its current shape.";
    renderGlobalAttention();
    setDetailCardsVisible(false);
    setOverviewPlaceholders(
      state.selectedPartition
        ? "Loading intents…"
        : "Select a partition to inspect intent blueprints.",
      state.selectedPartition
        ? "Loading services…"
        : "Select a partition to inspect service health.",
    );
    renderPageChrome();
    return;
  }
  setDetailCardsVisible(true);

  const health = detail.health ?? {};
  const partitionLabels = { ...(detail.partition?.manifest?.metadata?.labels ?? {}), ...(detail.partition?.manifest?.spec?.labels ?? {}) };
  hero.className = "";
  hero.innerHTML = `
    <div class="hero-grid">
      <div class="hero-main">
        <div class="pill-row mb-2">
          ${renderBadge(health.status, health.displayStatus)}
          ${partitionLabels.role ? `<span class="pill">${escapeHtml(partitionLabels.role)}</span>` : ""}
          ${partitionLabels.component ? `<span class="pill">${escapeHtml(partitionLabels.component)}</span>` : ""}
          ${partitionLabels.stack ? `<span class="pill">${escapeHtml(partitionLabels.stack)}</span>` : ""}
          <span class="pill">${escapeHtml(detail.partition.manifest.spec?.deletionPolicy ?? "orphan")} deletion</span>
          <span class="pill">${escapeHtml(detail.partition.manifest.spec?.reconciliation?.mode ?? "manual")} reconcile</span>
          ${detail.compilerError ? `<span class="badge badge-failing" title="${escapeAttr(detail.compilerError)}">Compiler error</span>` : ""}
        </div>
        <h2>${escapeHtml(detail.partition.manifest.metadata.name)}</h2>
        <p>${escapeHtml(health.summary ?? "Partition summary unavailable.")}</p>
        ${renderCompilerDiagnostic(detail)}
        ${health.status === "pending" ? renderProgressingInfo(detail) : ""}
        <div class="pill-row mt-2">
          ${partitionLabels.endpoint ? `<span class="pill">${escapeHtml(partitionLabels.endpoint)}</span>` : ""}
          ${partitionLabels.topology ? `<span class="pill">${escapeHtml(partitionLabels.topology)}</span>` : ""}
          ${partitionLabels.managedBy ? `<span class="pill">${escapeHtml(partitionLabels.managedBy)}</span>` : ""}
          ${(detail.partition.state?.errors ?? []).map((e: string) => `<span class="pill">${escapeHtml(e)}</span>`).join("")}
        </div>
      </div>
      ${heroMetric("Healthy", health.healthy ?? 0)}
      ${heroMetric("Attention", (health.attention ?? 0) + (health.pending ?? 0))}
      ${heroMetric("Failing", health.failing ?? 0)}
    </div>
  `;

  renderAttentionAssets();
  renderIntentCards();
  renderServiceHealth();
  renderPageChrome();
}

function renderAssignments(): void {
  const card = document.getElementById("assignmentCard");
  const grid = document.getElementById("assignmentGrid");
  const badge = document.getElementById("assignmentBadge");
  if (!card || !grid) return;
  const detail = state.detail;
  if (state.activePanel !== "overviewPanel" || !detail || !detail.assignments) {
    card.classList.add("hidden");
    return;
  }
  const assignments = detail.assignments;
  const repos = Array.isArray(assignments.repos) ? assignments.repos : [];
  const pushers = Array.isArray(assignments.pushers) ? assignments.pushers : [];
  const warnings = Array.isArray(assignments.warnings) ? assignments.warnings : [];
  const unregistered = pushers.some((p: any) => p.registered === false);
  const needsAttention = warnings.length > 0 || repos.length === 0 || unregistered;
  card.classList.remove("hidden");
  if (badge) {
    badge.innerHTML = needsAttention
      ? `<span class="assignment-warn">Needs attention</span>`
      : `<span class="assignment-ok">✓ Assignment complete</span>`;
  }

  const repoHtml = repos.length ? repos.map((repo: any) => {
    if (repo.sourceType === "native") {
      return `
      <div class="assignment-repo assignment-repo-native">
        <div class="assignment-repo-head"><strong>Native platform</strong></div>
        <div class="assignment-meta">No repository required — desired state is native/control-plane.</div>
        <div class="assignment-paths">
          ${assignmentPath("Partition path", repo.partitionPath ?? repo.monofsPath)}
          ${assignmentPath("Source path", repo.sourcePath ?? "native/control-plane")}
          ${assignmentPath("MonoFS", repo.monofsPath)}
          ${assignmentPath("Config", repo.configPath)}
        </div>
        ${repo.repoPathHint ? `<div class="assignment-meta">${escapeHtml(repo.repoPathHint)}</div>` : ""}
      </div>`;
    }
    const source = String(repo.source ?? "").trim();
    const branch = String(repo.branch ?? "main").trim() || "main";
    const commit = String(repo.commit ?? "unknown").trim() || "unknown";
    const synced = repo.lastSyncedAt ? formatDateTime(repo.lastSyncedAt) : "never";
    const selector = String(repo.binding?.selector ?? "").trim();
    return `
      <div class="assignment-repo">
        <div class="assignment-repo-head">
          <strong>${escapeHtml(repo.name ?? "repository")}</strong>
          ${source ? `<a class="btn-secondary" style="padding:2px 8px;font-size: 12px;" href="${escapeAttr(source)}" target="_blank" rel="noreferrer">Open repo ↗</a>` : ""}
        </div>
        <div class="assignment-meta">branch ${escapeHtml(branch)} · commit ${escapeHtml(commit)} · last ingest ${escapeHtml(synced)}</div>
        ${selector ? `<div class="assignment-meta">binding selector ${escapeHtml(selector)}</div>` : ""}
        <div class="assignment-paths">
          ${assignmentPath("Partition path", repo.partitionPath ?? repo.repoPath)}
          ${assignmentPath("Source path", repo.sourcePath ?? source)}
          ${assignmentPath("MonoFS", repo.monofsPath)}
          ${assignmentPath("Payload", repo.payloadPath)}
          ${assignmentPath("Config", repo.configPath)}
        </div>
        ${repo.repoPathHint ? `<div class="assignment-meta">${escapeHtml(repo.repoPathHint)}</div>` : ""}
        ${repo.lastSyncError ? `<div class="assignment-warning">${escapeHtml(repo.lastSyncError)}</div>` : ""}
      </div>`;
  }).join("") : `
    <div class="assignment-warning">
      No source is assigned to this partition.
      <button class="btn-secondary" style="padding:2px 8px;font-size: 12px;" data-assignment-action="connections">Bind repo</button>
    </div>`;

  const pusherHtml = pushers.length ? pushers.map((pusher: any) => {
    const registered = pusher.registered !== false;
    const intents = Array.isArray(pusher.intents) ? pusher.intents : [];
    return `
      <div class="assignment-target">
        <span class="status-dot status-dot-${registered ? "healthy" : "failing"}"></span>
        <div>
          <strong>${escapeHtml(pusher.name ?? "pusher")}</strong>
          <div class="meta">${pusher.account ? `account ${escapeHtml(pusher.account)} · ` : ""}${escapeHtml(pusher.region ?? "region unknown")}${registered ? "" : " · not registered"}</div>
        </div>
        <span class="right">${intents.map((intent: string) => `<span class="assignment-chip">${escapeHtml(intent)}</span>`).join("")}</span>
      </div>`;
  }).join("") : `<div class="assignment-empty">No target pusher found for this partition.</div>`;

  const warningsHtml = warnings.length ? `
    <div class="assignment-warnings">
      ${warnings.map((warning: string) => `<div class="item">⚠ ${escapeHtml(warning)}</div>`).join("")}
    </div>` : "";

  grid.innerHTML = `
    <div class="assignment-block">
      <div class="assignment-block-head">
        <span class="assignment-title">Source</span>
        <span class="right"><button class="btn-secondary" style="padding:2px 8px;font-size: 12px;" data-assignment-action="connections">Manage in Connections</button></span>
      </div>
      ${repoHtml}
    </div>
    <div class="assignment-block">
      <div class="assignment-block-head">
        <span class="assignment-title">Targets</span>
        <span class="assignment-chip">${pushers.length} pusher${pushers.length === 1 ? "" : "s"}</span>
      </div>
      ${pusherHtml}
    </div>
    ${warningsHtml}`;
}

function assignmentPath(label: string, value: unknown): string {
  const text = String(value ?? "").trim();
  if (!text) return "";
  return `<div class="assignment-path-row"><span class="label">${escapeHtml(label)}</span><code>${escapeHtml(text)}</code><button class="copy" data-copy="${escapeAttr(text)}">copy</button></div>`;
}

function heroMetric(label: string, value: number): string {
  return `
    <div class="stat-card rounded-lg border border-border">
      <div class="stat-label">${escapeHtml(label)}</div>
      <div class="stat-value">${value}</div>
    </div>
  `;
}

// ── Render: attention assets ──────────────────────────
function setDetailCardsVisible(visible: boolean): void {
  for (const id of ["intentMapCard", "serviceHealthCard", "recentEventsCard"]) {
    const el = document.getElementById(id);
    if (el) el.style.display = visible ? "" : "none";
  }
}

function renderGlobalAttention(): void {
  const container = document.getElementById("attentionAssetsList");
  if (!container) return;
  const items = (state.overview?.partitions ?? []).filter((p: any) => {
    const health = String(p.health ?? "").toLowerCase();
    return health !== "healthy" && health !== "observed";
  }).slice(0, 12);
  if (!items.length) {
    container.className = "empty-state text-sm text-text-muted";
    container.textContent = "Nothing needs attention right now.";
    return;
  }
  container.className = "attention-asset-list";
  container.innerHTML = items.map((p: any) => `
    <article class="attention-asset-card attention-asset-card-${escapeAttr(p.health ?? "attention")}">
      <div class="attention-asset-card-header">
        <div>
          <h3>${escapeHtml(p.name)}</h3>
          <div class="muted">${escapeHtml(p.displayStatus ?? humanize(p.health ?? "attention"))} · ${p.intentCount ?? 0} intents · ${p.assetCount ?? 0} assets</div>
        </div>
        <button class="btn-secondary" data-global-partition="${escapeAttr(p.name)}">Open →</button>
      </div>
      ${p.summary ? `<p class="muted mt-1">${escapeHtml(p.summary)}</p>` : ""}
    </article>
  `).join("");
  container.querySelectorAll<HTMLElement>("[data-global-partition]").forEach((btn) => {
    btn.addEventListener("click", () => selectPartition(btn.dataset.globalPartition!).catch(handleError));
  });
}

function renderAttentionAssets(): void {
  const container = document.getElementById("attentionAssetsList");
  if (!container) return;
  const flagged = collectFlaggedAssets();
  const pending = collectPendingAssets();
  if (!flagged.length && !pending.length) {
    container.className = "empty-state text-sm text-text-muted";
    container.textContent = "No assets need attention right now.";
    return;
  }
  container.className = "attention-asset-list";
  const flaggedHtml = flagged.map(({ intent, asset }: any) => {
    const displaySummary = assetSummaryForDisplay(asset);
    return `
    <article class="attention-asset-card attention-asset-card-${escapeAttr(asset.health)}">
      <div class="attention-asset-card-header">
        <div>
          <h3>${escapeHtml(asset.name)}</h3>
          <div class="muted">${escapeHtml(intent.name)} · ${escapeHtml(assetTitle(asset.type))}</div>
        </div>
        ${renderBadge(asset.health, asset.displayStatus, `${intent.name} / ${asset.name}`, asset.summary, `asset:${state.selectedPartition}:${intent.name}:${asset.name}`)}
      </div>
      <p class="muted mt-1">${escapeHtml(displaySummary)}</p>
      <div class="pill-row mt-2">
        <span class="pill">${escapeHtml(intent.targetSummary ?? "Unassigned")}</span>
        ${(asset.quickFacts ?? []).slice(0, 3).map((f: any) => `<span class="${f.label === "Release" ? "pill pill-release" : "pill"}">${escapeHtml(`${f.label}: ${f.value}`)}</span>`).join("")}
      </div>
    </article>
  `;
  }).join("");
  const pendingHtml = pending.length ? `
    <div class="progressing-asset-list mt-2">
      <div class="progressing-assets-header">Progressing — awaiting first reconcile (${pending.length})</div>
      ${pending.map(({ intent, asset }: any) => {
        const displaySummary = assetSummaryForDisplay(asset);
        return `
        <div class="progressing-asset-item">
          <div>
            <div>${escapeHtml(asset.name)}</div>
            <div class="muted">${escapeHtml(intent.name)} · ${escapeHtml(assetTitle(asset.type))}${displaySummary ? ` · ${escapeHtml(displaySummary)}` : ""}</div>
          </div>
          ${renderBadge(asset.health, asset.displayStatus, `${intent.name} / ${asset.name}`, asset.summary, `asset:${state.selectedPartition}:${intent.name}:${asset.name}`)}
        </div>
      `;
      }).join("")}
    </div>
  ` : "";
  container.innerHTML = flaggedHtml + pendingHtml;
}

function collectFlaggedAssets(): any[] {
  return (state.detail?.intents ?? [])
    .flatMap((intent: any) => (intent.assets ?? []).map((asset: any) => ({ intent, asset })))
    .filter(({ asset }: any) => asset?.health === "failing" || asset?.health === "attention" || asset?.health === "drifted" || asset?.health === "drifted-locked")
    .sort((a: any, b: any) => {
      const sev = attentionSeverityRank(a.asset.health) - attentionSeverityRank(b.asset.health);
      if (sev !== 0) return sev;
      return a.intent.name !== b.intent.name ? a.intent.name.localeCompare(b.intent.name) : a.asset.name.localeCompare(b.asset.name);
    });
}

function collectPendingAssets(): any[] {
  return (state.detail?.intents ?? [])
    .flatMap((intent: any) => (intent.assets ?? []).map((asset: any) => ({ intent, asset })))
    .filter(({ asset }: any) => asset?.health === "pending")
    .sort((a: any, b: any) => a.intent.name !== b.intent.name ? a.intent.name.localeCompare(b.intent.name) : a.asset.name.localeCompare(b.asset.name));
}

function assetSummaryForDisplay(asset: any): string {
  const summary = String(asset?.summary ?? "").trim();
  const observed = String(asset?.observedHealth?.summary ?? "").trim();
  const status = String(asset?.status ?? "");
  if ((status === "Drifted" || status === "DriftedLocked") && observed) {
    if (summary.includes(observed)) {
      return summary;
    }
    return summary ? `${summary}: ${observed}` : observed;
  }
  return summary;
}

function attentionSeverityRank(status: string): number {
  if (status === "failing") return 0;
  if (status === "drifted-locked") return 1;
  if (status === "drifted") return 2;
  if (status === "attention") return 3;
  return 4;
}

// ── Render: intent cards ──────────────────────────────
function renderIntentCards(): void {
  const container = document.getElementById("intentCards");
  if (!container) return;
  const intents = state.detail?.intents ?? [];
  if (!intents.length) {
    container.className = "empty-state text-sm text-text-muted";
    container.textContent = "No intents defined for this partition yet.";
    return;
  }
  container.className = "intent-stack";
  container.innerHTML = intents.map((intent: any) => {
    const catSummary = summarizeIntentCategories(intent.assets ?? []);
    const intentRolloutStrategies = [...new Set(((intent.manifest?.spec?.assets ?? []) as any[])
      .filter((asset: any) => asset?.rollout)
      .map((asset: any) => String(asset.rollout.strategy ?? "").trim())
      .filter(Boolean))];
    const manifestAssets = new Map<string, any>(((intent.manifest?.spec?.assets ?? []) as any[]).map((asset: any) => [asset.name, asset]));
    const activityOpen = state.activityDrawer.intentName === intent.name;
    const assetGroups = groupAssetsByCategory(intent.assets ?? []);
    const assetsHtml = assetGroups.map((group: any) => `
      <section class="intent-asset-group">
        <div class="intent-asset-group-title">
          <span class="intent-lane-group-dot" style="background:${categoryAccent(group.category)}"></span>
          <span>${escapeHtml(group.category)} · ${group.assets.length}</span>
        </div>
        <div class="asset-grid">
          ${group.assets.map((asset: any) => {
            const displaySummary = assetSummaryForDisplay(asset);
            const assetKey = makeAssetKey(intent.name, asset.name);
            const expanded = state.expandedAssetKey === assetKey;
            const cat = assetCategory(asset.type);
            const isProbeAsset = String(asset.type ?? "").toLowerCase() === "probe";
            const rollout = manifestAssets.get(asset.name)?.rollout;
            const detailsHeading = isProbeAsset ? "Journey steps" : "Manifest details";
            const expandCopy = isProbeAsset
              ? "Show journey steps and expected results"
              : "Show image, mounts, outputs, and manifest details";
            const detailId = `asset-detail-${makeAssetDomKey(assetKey)}`;
            const quickFacts = [...(asset.quickFacts ?? [])]
              .sort((a: any, b: any) => (a.label === "Release" ? -1 : b.label === "Release" ? 1 : 0))
              .map((f: any) => `<span class="fact${factClass(f.label)}" title="${escapeAttr(factTitle(f.label))}">${escapeHtml(f.label)}: ${escapeHtml(f.value)}</span>`)
              .join("");
            const propertyDetails = expanded ? renderAssetPropertiesBlock(asset, { limit: Number.MAX_SAFE_INTEGER, truncateAt: 160 }) : "";
            const outputFacts = expanded ? renderOutputFacts(asset.outputs ?? {}, [], { limit: Number.MAX_SAFE_INTEGER, truncateAt: 160 }) : "";
            const referenceFacts = expanded
              ? (asset.references ?? []).map((r: string) => `<span class="fact">${escapeHtml(r)}</span>`).join("")
              : "";
            const dependencyFacts = expanded && (asset.dependsOn ?? []).length
              ? (asset.dependsOn ?? []).map((dep: string) => `<span class="fact">${escapeHtml(dep)}</span>`).join("")
              : "";
            return `
              <article
                class="asset-chip asset-chip-${escapeAttr(asset.health ?? "neutral")}${expanded ? " asset-chip-expanded" : ""}"
                data-asset-toggle="${escapeAttr(assetKey)}"
                data-asset-card="${escapeAttr(makeAssetDomKey(assetKey))}"
                role="button"
                tabindex="0"
                aria-expanded="${expanded ? "true" : "false"}"
                aria-controls="${escapeAttr(detailId)}"
              >
                <div class="asset-chip-top">
                  <div>
                    <div class="asset-chip-title">${escapeHtml(asset.name)}</div>
                    <div class="asset-chip-type-row">
                      <span class="asset-chip-type">${escapeHtml(assetTitle(asset.type))}</span>
                      <span class="asset-chip-category">${escapeHtml(cat)}</span>
                      ${rollout ? rolloutStrategyBadge(String(rollout.strategy ?? "")) : ""}
                      ${asset.originLabel ? `<span class="asset-origin asset-origin-${escapeAttr(asset.origin ?? "native")}" title="${escapeAttr(asset.template ? `${asset.originLabel} · ${asset.template}` : asset.originLabel)}">${escapeHtml(asset.originLabel)}</span>` : ""}
                    </div>
                  </div>
                  ${renderBadge(asset.health, asset.displayStatus, `${intent.name} / ${asset.name}`, asset.summary, `asset:${state.selectedPartition}:${intent.name}:${asset.name}`)}
                </div>
                ${displaySummary ? `<div class="muted mt-1">${escapeHtml(displaySummary)}</div>` : ""}
                ${quickFacts ? `<div class="fact-row">${quickFacts}</div>` : ""}
                <div class="asset-chip-toggle-row">
                  <span class="asset-chip-toggle-copy">${expanded ? "Hide full asset details" : expandCopy}</span>
                  <span class="asset-chip-toggle-indicator" aria-hidden="true">${expanded ? "−" : "+"}</span>
                </div>
                ${expanded ? `
                  <div class="asset-chip-details" id="${escapeAttr(detailId)}">
                    ${dependencyFacts ? `<div class="asset-chip-detail-block"><div class="asset-chip-detail-heading">Depends on</div><div class="fact-row">${dependencyFacts}</div></div>` : ""}
                    ${propertyDetails ? `<div class="asset-chip-detail-block"><div class="asset-chip-detail-heading">${detailsHeading}</div>${propertyDetails}</div>` : ""}
                    ${outputFacts ? `<div class="asset-chip-detail-block"><div class="asset-chip-detail-heading">Outputs</div><div class="fact-row">${outputFacts}</div></div>` : ""}
                    ${referenceFacts ? `<div class="asset-chip-detail-block"><div class="asset-chip-detail-heading">Output refs</div><div class="fact-row">${referenceFacts}</div></div>` : ""}
                  </div>
                ` : ""}
              </article>
            `;
          }).join("")}
        </div>
      </section>
    `).join("");

    return `
      <article class="intent-card">
        <div class="intent-card-header">
          <div>
            <h3>${escapeHtml(intent.name)}</h3>
            <div class="muted">${escapeHtml(intent.summary ?? "")}</div>
            <div class="pill-row mt-2">
              ${intent.originLabel ? `<span class="pill origin-pill origin-${escapeAttr(intent.origin ?? "native")}" title="${escapeAttr(intent.originDetail ?? "")}">${escapeHtml(intent.originLabel)}</span>` : ""}
              ${renderBadge(intent.health, intent.displayStatus, `${intent.name} intent`, intent.summary, `intent:${state.selectedPartition}:${intent.name}`)}
              ${(() => {
                const freshness = intentFreshness(intent);
                return renderBadge(
                  freshness.status,
                  freshness.label,
                  `${intent.name} snapshot freshness`,
                  freshness.detail,
                  `intent-freshness:${state.selectedPartition}:${intent.name}`,
                );
              })()}
              ${intent.lastDeployment?.createdAt ? (() => {
                const deployMs = new Date(intent.lastDeployment.createdAt).getTime();
                const ageMs = Number.isFinite(deployMs) ? Date.now() - deployMs : null;
                const deployLabel = ageMs !== null && ageMs >= 0
                  ? `Applied ${formatAgeMs(ageMs)}`
                  : `Applied ${formatDateTime(intent.lastDeployment.createdAt)}`;
                return `<span class="pill" title="${escapeAttr(`Last deployment: ${formatDateTime(intent.lastDeployment.createdAt)}`)}">${escapeHtml(deployLabel)}</span>`;
              })() : ""}
              <span class="pill">${escapeHtml(intent.targetSummary ?? "Unassigned")}</span>
              ${(intent.joined ?? []).map((j: string) => `<span class="pill">joins ${escapeHtml(j)}</span>`).join("")}
              ${catSummary.map((g: any) => `<span class="pill">${escapeHtml(`${g.category} ${g.count}`)}</span>`).join("")}
              ${intentRolloutStrategies.map((strategy: string) => rolloutStrategyBadge(strategy)).join("")}
              ${intent.locked ? `<span class="pill">locked</span>` : ""}
              <button class="activity-btn ${activityOpen ? "active" : ""}" type="button" data-activity-intent="${escapeAttr(intent.name)}">&#9685;</button>
            </div>
          </div>
        </div>
        ${activityOpen ? renderActivityDrawer() : ""}
        ${assetsHtml}
      </article>
    `;
  }).join("");

  container.querySelectorAll<HTMLElement>("[data-activity-intent]").forEach((btn) => {
    btn.addEventListener("click", () => toggleActivityDrawer(btn.dataset.activityIntent!).catch(handleError));
  });
  container.querySelectorAll<HTMLElement>("[data-asset-toggle]").forEach((card) => {
    card.addEventListener("click", () => toggleExpandedAsset(card.dataset.assetToggle ?? ""));
    card.addEventListener("keydown", (event) => {
      if (event.key !== "Enter" && event.key !== " ") {
        return;
      }
      event.preventDefault();
      toggleExpandedAsset(card.dataset.assetToggle ?? "");
    });
  });
}

function makeAssetKey(intentName: string, assetName: string): string {
  return `${intentName}::${assetName}`;
}

function makeAssetDomKey(assetKey: string): string {
  return assetKey.replace(/[^a-zA-Z0-9_-]+/g, "-");
}

function toggleExpandedAsset(assetKey: string): void {
  if (!assetKey) {
    return;
  }
  state.expandedAssetKey = state.expandedAssetKey === assetKey ? "" : assetKey;
  renderIntentCards();
}

function focusAssetInIntentMap(assetKey: string): void {
  if (!assetKey) {
    return;
  }
  state.expandedAssetKey = assetKey;
  renderIntentCards();
  const domKey = makeAssetDomKey(assetKey);
  requestAnimationFrame(() => {
    document.querySelector<HTMLElement>(`[data-asset-card="${domKey}"]`)?.scrollIntoView({
      behavior: "smooth",
      block: "center",
      inline: "nearest",
    });
  });
}

async function toggleActivityDrawer(intentName: string): Promise<void> {
  if (state.activityDrawer.intentName === intentName) {
    state.activityDrawer = { intentName: "", data: null, loading: false, error: "" };
    renderIntentCards();
    return;
  }
  state.activityDrawer = { intentName, data: null, loading: true, error: "" };
  renderIntentCards();
  try {
    const partition = state.selectedPartition;
    const data = await fetchJSON(`/api/partitions/${encodeURIComponent(partition)}/intents/${encodeURIComponent(intentName)}/activity`);
    state.activityDrawer = { intentName, data, loading: false, error: "" };
  } catch (err: any) {
    state.activityDrawer = { intentName, data: null, loading: false, error: err.message ?? "Failed to load activity" };
  }
  renderIntentCards();
}

function renderActivityDrawer(): string {
  const { data, loading, error } = state.activityDrawer;
  if (loading) return `<div class="activity-drawer"><div class="activity-loading">Loading activity…</div></div>`;
  if (error) return `<div class="activity-drawer"><div class="activity-error">${escapeHtml(error)}</div></div>`;
  if (!data) return `<div class="activity-drawer"><div class="activity-loading">No activity data.</div></div>`;

  const ts = data.timestamps ?? {};
  const tsRows = [
    { label: "Queued", value: ts.lastQueuedAt },
    { label: "Check", value: ts.lastCheckAt },
    { label: "Diff", value: ts.lastDiffAt },
    { label: "Apply", value: ts.lastApplyAt },
  ].filter((t) => t.value && t.value !== "0001-01-01T00:00:00Z");
  const logs = data.logs ?? [];
  const drift = data.drift;

  const taskAgeMs = ts.lastQueuedAt ? Date.now() - new Date(ts.lastQueuedAt).getTime() : null;
  const taskAgeStr = taskAgeMs !== null && taskAgeMs > 0 ? formatAgeMs(taskAgeMs) : null;

  let taskStatusHtml = "";
  if (data.taskTimedOut) {
    taskStatusHtml = `
      <div class="activity-task-status activity-task-stale">
        <span class="activity-task-status-icon">⚠</span>
        <div>
          <strong>Task appears stuck</strong>
          <div class="activity-task-status-detail">Queued ${taskAgeStr ?? "a while"} ago. The worker may be down or the task lost. Check pusher logs for errors.</div>
        </div>
      </div>`;
  } else if (data.taskActive) {
    taskStatusHtml = `
      <div class="activity-task-status activity-task-running">
        <span class="activity-task-status-icon">◌</span>
        <div>
          <strong>Task in progress</strong>
          <div class="activity-task-status-detail">Running for ${taskAgeStr ?? "unknown duration"}. ${data.lastOp ? `Current op: ${escapeHtml(data.lastOp)}` : ""}</div>
        </div>
      </div>`;
  }

  return `
    <div class="activity-drawer">
      <div class="activity-header">
        <span class="activity-header-title">Activity log</span>
        ${data.lastOp ? `<span class="activity-op-badge">last op: ${escapeHtml(data.lastOp)}</span>` : ""}
        ${data.lastTaskID ? `<span class="activity-task-id">${escapeHtml(data.lastTaskID.slice(0, 16))}…</span>` : ""}
      </div>
      ${taskStatusHtml}
      ${tsRows.length ? `
        <div class="activity-timestamps">
          ${tsRows.map((t) => `<span class="activity-ts-item"><span class="activity-ts-label">${escapeHtml(t.label)}</span> ${formatDateTime(t.value)}</span>`).join("")}
        </div>` : ""}
      ${data.lastError ? `<div class="activity-error-row"><span class="activity-error-label">Error:</span> ${escapeHtml(data.lastError)}</div>` : ""}
      ${drift ? `<div class="activity-drift">
        <span class="activity-drift-label">Drift:</span> ${escapeHtml(drift.summary ?? drift.status ?? "")}
        ${(drift.changedAssets ?? []).length ? `<span class="activity-drift-assets">${drift.changedAssets.map((a: string) => escapeHtml(a)).join(", ")}</span>` : ""}
      </div>` : ""}
      ${logs.length ? `
        <div class="activity-logs-label">Logs (${logs.length})</div>
        <div class="activity-logs">${logs.map((log: any) => {
          const lvl = (log.level ?? "info").toLowerCase();
          const assetPfx = log.asset ? `[${escapeHtml(log.asset)}] ` : "";
          const tsStr = log.timestamp ? formatDateTime(log.timestamp) + " " : "";
          return `<div class="activity-log-entry ${escapeAttr(lvl)}">${tsStr}<span class="activity-log-level">${escapeHtml(log.level ?? "info")}</span> ${assetPfx}${escapeHtml(log.message ?? "")}</div>`;
        }).join("")}</div>`
      : `<div class="activity-no-logs">No logs from last task result.</div>`}
    </div>
  `;
}

// ── Render: service health ────────────────────────────
function renderServiceHealth(): void {
  const container = document.getElementById("serviceHealthCards");
  if (!container) return;
  const services = state.detail?.health?.services ?? [];
  if (!services.length) {
    container.className = "empty-state text-sm text-text-muted";
    container.textContent = "No service-like assets to score yet.";
    return;
  }
  const healthyCount = services.filter((svc: any) => svc.status === "healthy").length;
  const attentionCount = services.filter((svc: any) => svc.status === "attention").length;
  const failingCount = services.filter((svc: any) => svc.status === "failing").length;
  const activeCount = services.filter((svc: any) => svc.taskActive).length;
  const timedOutCount = services.filter((svc: any) => svc.taskTimedOut).length;
  container.className = "service-stack";
  container.innerHTML = `
    <div class="service-health-summary">
      <span class="pill">${services.length} services</span>
      ${healthyCount ? `<span class="pill">stable ${healthyCount}</span>` : ""}
      ${attentionCount ? `<span class="pill">attention ${attentionCount}</span>` : ""}
      ${failingCount ? `<span class="pill">failing ${failingCount}</span>` : ""}
      ${activeCount ? `<span class="pill">reconciling ${activeCount}</span>` : ""}
      ${timedOutCount ? `<span class="pill">timed out ${timedOutCount}</span>` : ""}
    </div>
    ${services.map((svc: any) => `
    <article class="service-card service-card-${escapeAttr(svc.status ?? "neutral")}">
      <div class="service-card-header">
        <div>
          <h3>${escapeHtml(svc.asset)}</h3>
          <div class="muted">${escapeHtml(svc.intent)} · ${escapeHtml(assetTitle(svc.type))}</div>
        </div>
        ${renderBadge(svc.status, svc.displayStatus, `${svc.intent} / ${svc.asset}`, svc.summary, `service:${state.selectedPartition}:${svc.intent}:${svc.asset}`)}
      </div>
      <p class="service-card-note">${escapeHtml(serviceHealthNote(svc))}</p>
      <div class="service-health-meta">
        ${renderServiceHealthMeta(svc)}
      </div>
      <div class="service-card-actions">
        <button class="btn-secondary service-card-action" type="button" data-service-focus="${escapeAttr(makeAssetKey(svc.intent, svc.asset))}">Open details</button>
      </div>
    </article>
  `).join("")}
  `;
  container.querySelectorAll<HTMLElement>("[data-service-focus]").forEach((button) => {
    button.addEventListener("click", () => focusAssetInIntentMap(button.dataset.serviceFocus ?? ""));
  });
}

function serviceHealthNote(service: any): string {
  if (service.taskTimedOut) {
    return "Last reconcile task timed out. Open details in the intent map for config and outputs.";
  }
  if (service.taskActive) {
    return "Reconcile is currently running for this service.";
  }
  switch (service.status) {
    case "healthy":
      return "Operational summary only. Configuration and ports stay in the intent map.";
    case "pending":
      return "Waiting for the first successful reconcile.";
    case "attention":
      return String(service.summary ?? "Needs attention.");
    case "failing":
      return String(service.summary ?? "Service is failing.");
    default:
      return String(service.summary ?? "Service status unavailable.");
  }
}

function renderServiceHealthMeta(service: any): string {
  const items: string[] = [];
  if (service.taskActive) {
    items.push("reconcile running");
  }
  if (service.taskTimedOut) {
    items.push("last task timed out");
  }
  const updatedAt = formatDateTime(service.lastUpdatedAt);
  if (updatedAt !== "—") {
    items.push(`updated ${updatedAt}`);
  }
  return items.map((item) => `<span class="service-health-meta-item">${escapeHtml(item)}</span>`).join("");
}

// ── Render: recent events ─────────────────────────────

// ── Render: history panel ─────────────────────────────
function renderHistory(): void {
  const dContainer = document.getElementById("deploymentTimeline");
  const eContainer = document.getElementById("eventTimeline");
  if (!dContainer || !eContainer) return;
  if (!state.selectedPartition) {
    dContainer.className = "empty-state text-sm text-text-muted";
    dContainer.textContent = "Select a partition to inspect deployment history.";
    eContainer.className = "empty-state text-sm text-text-muted";
    eContainer.textContent = "Select a partition to inspect event history.";
    return;
  }
  if (state.historyLoading) {
    dContainer.className = "loading-state text-sm text-text-muted";
    dContainer.textContent = "Loading deployment history…";
    eContainer.className = "loading-state text-sm text-text-muted";
    eContainer.textContent = "Loading event history…";
    return;
  }
  if (state.historyError) {
    dContainer.className = "empty-state text-sm text-text-muted";
    dContainer.textContent = state.historyError;
    eContainer.className = "empty-state text-sm text-text-muted";
    eContainer.textContent = state.historyError;
    return;
  }
  const history = state.history;
  if (!history) {
    dContainer.className = "empty-state text-sm text-text-muted";
    dContainer.textContent = "Open the History tab to load deployment history.";
    eContainer.className = "empty-state text-sm text-text-muted";
    eContainer.textContent = "Open the History tab to load event history.";
    return;
  }
  const filter = ((document.getElementById("historyFilter") as HTMLInputElement)?.value ?? "").trim().toLowerCase();
  const deployments = (history.deployments ?? []).filter((d: any) => {
    if (!filter) return true;
    return `${d.intent} ${d.deploymentRevision} ${(d.assets ?? []).map((a: any) => `${a.asset} ${a.version ?? ""}`).join(" ")}`.toLowerCase().includes(filter);
  });
  const events = (history.events ?? []).filter((e: any) => {
    if (!filter) return true;
    return `${e.intent ?? ""} ${e.title ?? ""} ${e.message ?? ""}`.toLowerCase().includes(filter);
  });

  dContainer.className = deployments.length ? "timeline-stack" : "empty-state text-sm text-text-muted";
  dContainer.innerHTML = deployments.length ? deployments.map(renderDeploymentCard).join("") : "No deployment entries match the current filter.";

  const groupToggle = document.getElementById("historyGroupToggle") as HTMLInputElement | null;
  const shouldGroup = !groupToggle || groupToggle.checked;
  const groupedEvents = shouldGroup ? groupEventsByType(events) : events;
  eContainer.className = groupedEvents.length ? "timeline-stack" : "empty-state text-sm text-text-muted";
  eContainer.innerHTML = groupedEvents.length ? groupedEvents.map(renderEventCard).join("") : "No events match the current filter.";
}

// ── Rollouts: shared time helpers ──────────────────────────────────────────

function buildRolloutTimeWindow(rollouts: any[]): { minTime: number; paddedMaxTime: number; span: number } {
  const createdTimes = rollouts
    .map((item: any) => new Date(item.createdAt).getTime())
    .filter((ms: number) => Number.isFinite(ms));
  const appliedTimes = rollouts
    .map((item: any) => parseTimestampMs(item.appliedAt))
    .filter((v): v is number => v !== null);
  const minTime = createdTimes.length ? Math.min(...createdTimes) : Date.now();
  const maxTime = Math.max(...createdTimes, ...appliedTimes, Date.now());
  const paddedMaxTime = maxTime + Math.max(60_000, Math.floor((maxTime - minTime || 60_000) * 0.08));
  const span = Math.max(1, paddedMaxTime - minTime);
  return { minTime, paddedMaxTime, span };
}

function pct(ms: number, minTime: number, span: number): number {
  return Math.min(100, Math.max(0, ((ms - minTime) / span) * 100));
}

// ── Rollouts: main render ───────────────────────────────────────────────────

function renderRollouts(): void {
  const container = document.getElementById("rolloutsTimeline");
  if (!container) return;
  if (!state.selectedPartition) {
    container.className = "empty-state text-sm text-text-muted";
    container.textContent = "Select a partition to inspect rollouts.";
    return;
  }

  const configs = rolloutConfigsFromDetail();
  const executions = state.rolloutExecutions ?? [];
  const history: any[] = state.rollouts?.rollouts ?? [];
  const sections: string[] = [];

  sections.push(renderRolloutConfigSection(configs));
  sections.push(renderRolloutExecutionSection(executions));

  if (state.rolloutsLoading && !history.length) {
    sections.push(`<div class="loading-state text-sm text-text-muted">Loading archived rollouts…</div>`);
  } else if (state.rolloutsError) {
    sections.push(`<div class="empty-state text-sm text-text-muted">${escapeHtml(state.rolloutsError)}</div>`);
  } else if (history.length) {
    sections.push(renderRolloutHistoryTimeline(history));
  } else if (!configs.length && !executions.length) {
    sections.push(`<div class="empty-state text-sm text-text-muted">No rollout configuration or archived rollouts were found for this partition yet.</div>`);
  }

  container.className = "rollout-view";
  container.innerHTML = sections.join("");

  container.querySelectorAll<HTMLElement>("[data-rollout-toggle]").forEach((button) => {
    button.addEventListener("click", (event) => {
      event.preventDefault();
      const rolloutKey = button.dataset.rolloutToggle ?? "";
      if (!rolloutKey) return;
      toggleRolloutExpanded(rolloutKey);
    });
  });
}

// ── Flags: main render ──────────────────────────────────────────────────────

function renderFlags(): void {
  const container = document.getElementById("flagsList");
  const countEl = document.getElementById("flagsCount");
  if (!container) return;

  const setCount = (value: number) => {
    if (countEl) countEl.textContent = String(value);
  };
  const showMessage = (message: string, className = "empty-state text-sm text-text-muted") => {
    container.className = className;
    container.textContent = message;
  };

  if (!state.selectedPartition) {
    setCount(0);
    showMessage("Select a partition to inspect feature flags.");
    return;
  }
  const data = state.flags;
  const flags: any[] = Array.isArray(data?.flags) ? data.flags : [];
  setCount(flags.length);

  if (state.flagsLoading && !data) {
    showMessage("Loading feature flags…", "loading-state text-sm text-text-muted");
    return;
  }
  if (state.flagsError) {
    showMessage(state.flagsError);
    return;
  }
  if (!data) {
    showMessage("Feature flags have not been loaded yet.");
    return;
  }
  if (!data.enabled) {
    showMessage(data.warning || "Feature flags are disabled for this Guardian deployment.");
    return;
  }
  if (!flags.length) {
    showMessage(`No feature flags are defined for ${data.tenant ?? "default"}/${data.partition ?? state.selectedPartition}.`);
    return;
  }

  const meta = `<div class="flags-meta">
    <span>tenant <code>${escapeHtml(String(data.tenant ?? "default"))}</code></span>
    <span>partition <code>${escapeHtml(String(data.partition ?? state.selectedPartition))}</code></span>
    ${data.version ? `<span>version <strong>${escapeHtml(String(data.version))}</strong></span>` : ""}
    ${data.generatedAt ? `<span>updated ${escapeHtml(formatDateTime(String(data.generatedAt)))}</span>` : ""}
  </div>`;
  container.className = "flags-list";
  container.innerHTML = meta + flags.map((flag) => renderFlagCard(flag)).join("");
}

function formatFlagValue(value: any): string {
  if (typeof value === "string") return value;
  try { return JSON.stringify(value); } catch { return String(value); }
}

function renderFlagCard(flag: any): string {
  const key = String(flag?.key ?? "—");
  const variants = flag?.variants && typeof flag.variants === "object" ? Object.entries(flag.variants) : [];
  const targeting: any[] = Array.isArray(flag?.targeting) ? flag.targeting : [];
  const rollout = flag?.rollout && typeof flag.rollout === "object" ? flag.rollout : null;
  const rolloutPct = rollout ? Number(rollout.percentage ?? 0) : 0;
  const stickiness = rollout?.stickiness ?? {};
  return `
    <article class="flag-card${flag?.killSwitch ? " flag-card-killed" : ""}">
      <div class="flag-card-head">
        <div class="flag-card-title">
          <code class="flag-key">${escapeHtml(key)}</code>
          ${flag?.description ? `<span class="flag-description">${escapeHtml(String(flag.description))}</span>` : ""}
        </div>
        <div class="flag-badges">
          ${flag?.killSwitch ? `<span class="badge badge-failing">kill switch on</span>` : ""}
          ${flag?.disabled ? `<span class="badge badge-neutral">disabled</span>` : ""}
          ${rollout ? `<span class="badge badge-pending">rollout ${escapeHtml(String(rolloutPct))}%</span>` : ""}
          ${targeting.length ? `<span class="badge badge-attention">${targeting.length} targeting rule${targeting.length === 1 ? "" : "s"}</span>` : ""}
          <span class="pill">default <code>${escapeHtml(String(flag?.defaultVariant ?? "—"))}</code></span>
          ${flag?.version !== undefined ? `<span class="pill">v${escapeHtml(String(flag.version))}</span>` : ""}
        </div>
      </div>
      <div class="flag-variants">
        ${variants.map(([name, value]) => `<span class="flag-variant"><code>${escapeHtml(String(name))}</code> = ${escapeHtml(formatFlagValue(value))}</span>`).join("")}
      </div>
      ${rollout ? `<div class="flag-meta">
        <span>rollout variant <code>${escapeHtml(String(rollout.variant ?? "on"))}</code></span>
        <span>stickiness <code>${escapeHtml(String(stickiness.attribute ?? "user_id"))}</code></span>
        ${stickiness.salt ? `<span>salt <code>${escapeHtml(String(stickiness.salt))}</code></span>` : ""}
        ${flag?.onError ? `<span>on error <code>${escapeHtml(String(flag.onError))}</code></span>` : ""}
      </div>` : ""}
      ${targeting.length ? `<div class="flag-targeting">
        ${targeting.map((rule: any) => `<span class="flag-rule"><code>${escapeHtml(String(rule?.attribute ?? ""))}</code> ${escapeHtml(String(rule?.operator ?? "in"))} <code>${escapeHtml((Array.isArray(rule?.values) ? rule.values : []).join(", "))}</code>${rule?.variant ? ` → <code>${escapeHtml(String(rule.variant))}</code>` : ""}</span>`).join("")}
      </div>` : ""}
    </article>
  `;
}

function rolloutConfigsFromDetail(): any[] {
  const out: any[] = [];
  for (const intent of state.detail?.intents ?? []) {
    for (const asset of intent.manifest?.spec?.assets ?? []) {
      if (!asset?.rollout) continue;
      out.push({
        intent: intent.name,
        asset: asset.name,
        type: asset.type,
        rollout: asset.rollout,
        deployment: intent.state?.outputs?.[`${asset.name}.id`] ?? "",
      });
    }
  }
  return out;
}

function rolloutStrategyLabel(value: string): string {
  const key = String(value ?? "").trim().toLowerCase();
  if (key === "bluegreen") return "Blue / Green";
  if (key === "canary") return "Canary";
  if (key === "rolling") return "Rolling";
  return value ? humanize(value) : "Rollout";
}

function rolloutStrategyBadge(value: string): string {
  const key = String(value ?? "").trim().toLowerCase();
  return `<span class="rollout-badge rollout-badge-${escapeAttr(key)}">${escapeHtml(rolloutStrategyLabel(value))}</span>`;
}

function renderRolloutConfigSection(configs: any[]): string {
  if (!configs.length) return "";
  return `
    <section class="card rollout-config-section">
      <div class="card-header">
        <div class="flex items-center gap-2 flex-wrap">
          <h2 class="card-title">Rollout strategy &amp; health queries</h2>
          <span class="pill">${configs.length}</span>
        </div>
        <p class="muted text-[13px]">Configured progressive-delivery policy for assets in this partition.</p>
      </div>
      <div class="rollout-config-list">
        ${configs.map((config) => renderRolloutConfigCard(config)).join("")}
      </div>
    </section>
  `;
}

function renderRolloutConfigCard(config: any): string {
  const rollout = config.rollout ?? {};
  const strategy = String(rollout.strategy ?? "").trim() || "unknown";
  const workload = rollout.workload ?? {};
  const deployment = String(workload.deployment ?? config.deployment ?? "").trim() || "workload auto-resolved";
  const metrics: any[] = Array.isArray(rollout.analysis?.metrics) ? rollout.analysis.metrics : [];
  const sloGate = rollout.analysis?.sloGate && typeof rollout.analysis.sloGate === "object" ? rollout.analysis.sloGate : null;
  const stages = rolloutConfigStages(rollout);
  return `
    <article class="rollout-config-card">
      <div class="rollout-config-head">
        <div class="rollout-config-title">
          <span class="rollout-config-intent">${escapeHtml(config.intent)}</span>
          <span class="rollout-config-asset">${escapeHtml(config.asset)}</span>
          ${rolloutStrategyBadge(strategy)}
        </div>
        <span class="pill" title="Rollout-managed Deployment">${escapeHtml(deployment)}</span>
      </div>
      <div class="rollout-config-sub">
        ${workload.container ? `<span>container <code>${escapeHtml(workload.container)}</code></span>` : ""}
        ${workload.port ? `<span>port <code>${escapeHtml(String(workload.port))}</code></span>` : ""}
        ${rollout.analysis?.onMissingData ? `<span>missing data: ${escapeHtml(String(rollout.analysis.onMissingData))}</span>` : ""}
        ${rollout.analysis?.insufficientSamplesAction ? `<span>insufficient: ${escapeHtml(String(rollout.analysis.insufficientSamplesAction))}</span>` : ""}
      </div>
      ${sloGate ? `<div class="rollout-config-sub rollout-gate-config">
        <span>SLO gate <strong>${escapeHtml(String(sloGate.mode ?? "observe"))}</strong></span>
        <span>${sloGate.sloId ? `SLO <code>${escapeHtml(String(sloGate.sloId))}</code>` : "partition SLO"}</span>
        ${sloGate.requireSLO ? `<span>require SLO</span>` : ""}
      </div>` : ""}
      ${stages ? `<div class="rollout-config-stages">${stages}</div>` : ""}
      <div class="rollout-query-block">
        <div class="rollout-query-heading">Health queries <span class="pill">${metrics.length}</span></div>
        ${renderQueryRows(metrics)}
      </div>
    </article>
  `;
}

function rolloutConfigStages(rollout: any): string {
  const strategy = String(rollout?.strategy ?? "").trim().toLowerCase();
  if (strategy === "canary") {
    const steps: any[] = Array.isArray(rollout.canary?.steps) ? rollout.canary.steps : [];
    if (!steps.length) return "";
    return `<div class="rollout-step-rail">${steps.map((step, index) => {
      const pause = step?.pause?.duration ? ` · ${formatDurationNs(durationToNs(step.pause.duration))}` : step?.pause?.manualApproval ? " · approval" : "";
      return `<span class="rollout-step" title="Step ${index + 1}"><strong>${escapeHtml(String(step.setWeight ?? "?"))}%</strong>${escapeHtml(pause)}</span>`;
    }).join("")}</div>`;
  }
  if (strategy === "bluegreen") {
    const bg = rollout.blueGreen ?? {};
    return `<div class="rollout-config-sub">
      <span>green replicas <code>${escapeHtml(String(bg.greenReplicas ?? "—"))}</code></span>
      <span>bake <code>${escapeHtml(String(bg.switch?.postSwitchBake ?? "—"))}</code></span>
      <span>retain <code>${escapeHtml(String(bg.cleanup?.retainBlueFor ?? "—"))}</code></span>
    </div>`;
  }
  if (strategy === "rolling") {
    const rolling = rollout.rolling ?? {};
    return `<div class="rollout-config-sub">
      <span>mode <code>${escapeHtml(String(rolling.mode ?? "provider"))}</code></span>
      <span>max surge <code>${escapeHtml(String(rolling.maxSurge ?? "—"))}</code></span>
      <span>max unavailable <code>${escapeHtml(String(rolling.maxUnavailable ?? "—"))}</code></span>
      <span>batch <code>${escapeHtml(String(rolling.batchSize ?? "—"))}</code></span>
    </div>`;
  }
  return "";
}

function renderRolloutExecutionSection(executions: any[]): string {
  if (!state.rolloutExecutionsLoading && !state.rolloutExecutionsError && !executions.length) return "";
  const body = state.rolloutExecutionsLoading && !executions.length
    ? `<div class="loading-state text-sm text-text-muted">Loading automatic rollouts…</div>`
    : state.rolloutExecutionsError
      ? `<div class="empty-state text-sm text-text-muted">${escapeHtml(state.rolloutExecutionsError)}</div>`
      : `<div class="rollout-exec-list">${executions.slice(0, 12).map((exec) => renderRolloutExecutionCard(exec)).join("")}</div>`;
  return `
    <section class="card rollout-exec-section">
      <div class="card-header">
        <div class="flex items-center gap-2 flex-wrap">
          <h2 class="card-title">Automatic rollouts</h2>
          <span class="pill">${executions.length}</span>
        </div>
        <p class="muted text-[13px]">Live and recent executions from the rollout controller, with their current stage.</p>
      </div>
      ${body}
    </section>
  `;
}

function renderRolloutExecutionCard(exec: any): string {
  const spec = exec?.Spec ?? {};
  const strategy = String(exec?.Strategy ?? spec?.Strategy ?? "").trim();
  const phase = String(exec?.Phase ?? "").trim() || "Unknown";
  const effectivePhase = phase === "Paused" ? "Progressing" : phase;
  const phases = rolloutPhases(strategy);
  const metrics: any[] = Array.isArray(spec?.Analysis?.Queries) ? spec.Analysis.Queries : [];
  const reason = String(exec?.Reason ?? "").trim();
  const gate = exec?.GateDecision ?? exec?.gateDecision ?? null;
  const gateHistory: any[] = Array.isArray(exec?.GateHistory)
    ? exec.GateHistory
    : Array.isArray(exec?.gateHistory)
      ? exec.gateHistory
      : [];
  const gatePaused = Boolean(exec?.GatePaused ?? exec?.gatePaused);
  const sloGatePolicy = spec?.Analysis?.SLOGate ?? spec?.Analysis?.sloGate ?? null;
  return `
    <article class="rollout-exec-card">
      <div class="rollout-exec-head">
        <div class="rollout-exec-title">
          <span class="rollout-exec-intent">${escapeHtml(String(exec?.Intent ?? "—"))}</span>
          <span class="rollout-exec-asset">${escapeHtml(String(exec?.Asset ?? "—"))}</span>
          ${rolloutStrategyBadge(strategy)}
        </div>
        <div class="flex items-center gap-2 flex-wrap">
          ${gatePaused ? `<span class="rollout-phase-badge rollout-phase-paused">Gate hold</span>` : ""}
          ${phase === "Paused" ? `<span class="rollout-phase-badge rollout-phase-paused">Paused</span>` : ""}
          ${phase === "RollingBack" || phase === "RolledBack" ? `<span class="rollout-phase-badge rollout-phase-rollback">${escapeHtml(phase)}</span>` : ""}
          <span class="rollout-phase-badge rollout-phase-${escapeHtml(phase.toLowerCase())}">${escapeHtml(phase)}</span>
        </div>
      </div>
      ${renderStageBar(phases, effectivePhase)}
      ${renderCanaryStepRail(spec, exec, phase)}
      <div class="rollout-exec-meta">
        <span class="rollout-exec-rev" title="${escapeAttr(String(exec?.FromRevision ?? ""))}">${escapeHtml(shortRevision(exec?.FromRevision))} → ${escapeHtml(shortRevision(exec?.ToRevision))}</span>
        ${spec?.Workload?.Deployment ? `<span>deployment <code>${escapeHtml(String(spec.Workload.Deployment))}</code></span>` : ""}
        ${exec?.Step !== undefined ? `<span>step <strong>${escapeHtml(String(exec.Step))}</strong></span>` : ""}
        ${exec?.RollingUpdated !== undefined ? `<span>wave <strong>${escapeHtml(String(exec.RollingUpdated))}</strong></span>` : ""}
        ${exec?.CreatedAt ? `<span>${escapeHtml(formatDateTime(String(exec.CreatedAt)))}</span>` : ""}
      </div>
      ${reason ? `<div class="rollout-exec-reason">${escapeHtml(reason)}</div>` : ""}
      ${gate ? renderRolloutGateDecision(gate, gateHistory) : (sloGatePolicy ? `<div class="rollout-gate-box rollout-gate-pending">SLO gate configured (<code>${escapeHtml(String(sloGatePolicy.Mode ?? sloGatePolicy.mode ?? "observe"))}</code>) — no decision recorded yet.</div>` : "")}
      ${metrics.length ? `<div class="rollout-query-block"><div class="rollout-query-heading">Health queries</div>${renderQueryRows(metrics.map((q: any) => ({ name: q.Name, query: q.Query, maxDeviationRatio: q.MaxDeviationRatio, hardCap: q.HardCap, minValue: q.MinValue })))}</div>` : ""}
    </article>
  `;
}

function gateActionLabel(value: any): string {
  return String(value ?? "").trim().toLowerCase();
}

function renderRolloutGateDecision(gate: any, history: any[]): string {
  const action = gateActionLabel(gate?.action ?? gate?.Action ?? "hold");
  const state = String(gate?.state ?? gate?.State ?? "").trim();
  const mode = String(gate?.mode ?? gate?.Mode ?? "observe").trim();
  const sloId = String(gate?.sloId ?? gate?.SLOID ?? "").trim();
  const message = String(gate?.message ?? gate?.Message ?? "").trim();
  const enforced = Boolean(gate?.enforced ?? gate?.Enforced);
  const warning = Boolean(gate?.warning ?? gate?.Warning);
  const checkedAt = String(gate?.checkedAt ?? gate?.CheckedAt ?? "").trim();
  const latest = history.length ? history.slice(-8).reverse() : [];
  return `
    <div class="rollout-gate-box rollout-gate-${escapeAttr(action)}">
      <div class="rollout-gate-head">
        <span class="rollout-gate-badge">SLO gate · ${escapeHtml(action)}${state ? ` · ${escapeHtml(state)}` : ""}</span>
        <span class="pill">${escapeHtml(mode)}${enforced ? " · enforced" : " · observe"}</span>
        ${warning ? `<span class="badge badge-attention">warning</span>` : ""}
        ${sloId ? `<span class="pill">SLO <code>${escapeHtml(sloId)}</code></span>` : ""}
        ${checkedAt ? `<span class="rollout-gate-time">${escapeHtml(formatDateTime(checkedAt))}</span>` : ""}
      </div>
      ${message ? `<div class="rollout-gate-message">${escapeHtml(message)}</div>` : ""}
      ${latest.length ? `<details class="rollout-gate-history">
        <summary>Gate history (${history.length})</summary>
        <div class="rollout-gate-history-list">
          ${latest.map((item: any) => {
            const itemAction = gateActionLabel(item?.action ?? item?.Action ?? "hold");
            const itemState = String(item?.state ?? item?.State ?? "").trim();
            const itemMessage = String(item?.message ?? item?.Message ?? "").trim();
            const itemChecked = String(item?.checkedAt ?? item?.CheckedAt ?? "").trim();
            return `<div class="rollout-gate-history-row">
              <span class="rollout-gate-history-action">${escapeHtml(itemAction)}</span>
              <span>${escapeHtml(itemState || "—")}</span>
              <span class="rollout-gate-history-message">${escapeHtml(itemMessage || "—")}</span>
              ${itemChecked ? `<span class="rollout-gate-time">${escapeHtml(formatDateTime(itemChecked))}</span>` : ""}
            </div>`;
          }).join("")}
        </div>
      </details>` : ""}
    </div>
  `;
}

function rolloutPhases(strategy: string): { key: string; label: string }[] {
  if (String(strategy).toLowerCase() === "bluegreen") {
    return [
      { key: "ProvisioningGreen", label: "Provision green" },
      { key: "GreenReady", label: "Green ready" },
      { key: "PreSwitchAnalysis", label: "Pre-switch analysis" },
      { key: "Switching", label: "Switch" },
      { key: "Baking", label: "Bake" },
      { key: "Promoting", label: "Promote" },
      { key: "Retaining", label: "Retain" },
      { key: "Completed", label: "Complete" },
    ];
  }
  if (String(strategy).toLowerCase() === "rolling") {
    return [
      { key: "Rolling", label: "Rolling waves" },
      { key: "Completed", label: "Complete" },
    ];
  }
  return [
    { key: "Initializing", label: "Initialize" },
    { key: "Warmup", label: "Warmup" },
    { key: "Progressing", label: "Weight steps" },
    { key: "Promoting", label: "Promote" },
    { key: "Completed", label: "Complete" },
  ];
}

function renderStageBar(phases: { key: string; label: string }[], phase: string): string {
  const current = phases.findIndex((item) => item.key.toLowerCase() === String(phase).toLowerCase());
  return `<div class="rollout-stage-bar">${phases.map((item, index) => {
    const cls = current < 0 ? "" : index < current ? "done" : index === current ? "active" : "";
    return `<span class="rollout-stage ${cls}" title="${escapeAttr(item.key)}">${escapeHtml(item.label)}</span>`;
  }).join("")}</div>`;
}

function renderCanaryStepRail(spec: any, exec: any, phase: string): string {
  const steps: any[] = Array.isArray(spec?.Steps) ? spec.Steps : [];
  if (!steps.length) return "";
  return `<div class="rollout-step-rail">${steps.map((step, index) => {
    const done = exec?.Step > index || phase === "Promoting" || phase === "Completed";
    const active = phase === "Progressing" && exec?.Step === index;
    const pause = step?.Pause > 0 ? ` · ${formatDurationNs(step.Pause)}` : step?.ManualApproval ? " · approval" : "";
    return `<span class="rollout-step ${done ? "done" : active ? "active" : ""}"><strong>${escapeHtml(String(step.Weight ?? "?"))}%</strong>${escapeHtml(pause)}</span>`;
  }).join("")}</div>`;
}

function renderQueryRows(metrics: any[]): string {
  if (!metrics.length) {
    return `<div class="rollout-query-empty">No health queries configured — analysis passes immediately.</div>`;
  }
  return `<div class="rollout-query-list">${metrics.map((metric) => {
    const name = String(metric?.name ?? metric?.Name ?? "query");
    const query = String(metric?.query ?? metric?.Query ?? "");
    const deviation = metric?.maxDeviationRatio ?? metric?.MaxDeviationRatio;
    const hardCap = metric?.hardCap ?? metric?.HardCap;
    const minValue = metric?.minValue ?? metric?.MinValue;
    const thresholds = [
      deviation ? `max Δ ${deviation}x` : "",
      hardCap ? `hard cap ${hardCap}` : "",
      minValue ? `min ${minValue}` : "",
    ].filter(Boolean).join(" · ");
    return `<div class="rollout-query-row">
      <div class="rollout-query-head">
        <span class="rollout-query-name">${escapeHtml(name)}</span>
        ${thresholds ? `<span class="rollout-query-threshold">${escapeHtml(thresholds)}</span>` : ""}
      </div>
      <code class="rollout-query-expr" title="${escapeAttr(query)}">${escapeHtml(truncate(query, 160))}</code>
    </div>`;
  }).join("")}</div>`;
}

function durationToNs(value: any): number {
  if (typeof value === "number") return value;
  const text = String(value ?? "").trim();
  if (!text) return 0;
  const match = text.match(/^(\d+(?:\.\d+)?)(ns|us|µs|ms|s|m|h)$/);
  if (!match) return 0;
  const amount = Number(match[1]);
  const unit = match[2];
  const scale: Record<string, number> = { ns: 1, us: 1e3, "µs": 1e3, ms: 1e6, s: 1e9, m: 6e10, h: 3.6e12 };
  return amount * (scale[unit] ?? 0);
}

function formatDurationNs(ns: any): string {
  const value = Number(ns);
  if (!Number.isFinite(value) || value <= 0) return "—";
  const seconds = value / 1e9;
  if (seconds < 60) return `${Math.round(seconds)}s`;
  const minutes = seconds / 60;
  if (minutes < 60) return `${Math.round(minutes)}m`;
  return `${Math.round(minutes / 60)}h`;
}

function shortRevision(value: any): string {
  const text = String(value ?? "").trim();
  if (!text) return "—";
  return text.length > 28 ? `${text.slice(0, 12)}…${text.slice(-10)}` : text;
}

function renderRolloutHistoryTimeline(rollouts: any[]): string {
  const { minTime, paddedMaxTime, span } = buildRolloutTimeWindow(rollouts);
  const laneMap = new Map<string, any[]>();
  for (const item of rollouts) {
    const lane = String(item.intent ?? "").trim() || "(unknown intent)";
    const existing = laneMap.get(lane);
    if (existing) { existing.push(item); }
    else { laneMap.set(lane, [item]); }
  }
  const lanes = Array.from(laneMap.entries())
    .map(([intent, items]) => ({
      intent,
      items: items.slice().sort((a: any, b: any) => new Date(a.createdAt).getTime() - new Date(b.createdAt).getTime()),
    }))
    .sort((a, b) => {
      const aLatest = new Date(a.items[a.items.length - 1]?.createdAt ?? 0).getTime();
      const bLatest = new Date(b.items[b.items.length - 1]?.createdAt ?? 0).getTime();
      return bLatest - aLatest;
    });
  const nowPct = pct(Date.now(), minTime, span);
  const axisTicks = makeRolloutAxisTicks(minTime, paddedMaxTime, 6);
  const allEvents = rollouts.slice().sort((a: any, b: any) => new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime());
  return `
    <section class="card rollout-history-section">
      <div class="card-header">
        <h2 class="card-title">Archived rollout timeline</h2>
        <p class="muted text-[13px]">Per-intent deployment history — when each rollout deployed, what changed, and what recovered.</p>
      </div>
      <div class="rollout-timeline-wrap">
        <div class="rollout-axis-header">
          <div class="rollout-axis-label-col"></div>
          <div class="rollout-axis-track-col">
            <div class="rollout-now-line" style="left:${nowPct}%" aria-hidden="true"><span class="rollout-now-label">NOW</span></div>
            <div class="rollout-axis-ticks" role="presentation">
              ${axisTicks.map((tick) => `<div class="rollout-axis-tick" style="left:${tick.left}%"><span>${escapeHtml(tick.label)}</span></div>`).join("")}
            </div>
          </div>
        </div>
        <div class="rollout-lanes-body">${lanes.map((lane) => renderRolloutLane(lane, minTime, span)).join("")}</div>
      </div>
      <div class="rollout-event-stream">
        <div class="rollout-event-stream-header">
          <span class="rollout-event-stream-title">Event stream</span>
          <span class="rollout-event-stream-count">${allEvents.length} event${allEvents.length === 1 ? "" : "s"}</span>
        </div>
        <div class="rollout-event-list">${allEvents.map((item: any) => renderRolloutEventRow(item)).join("")}</div>
      </div>
    </section>
  `;
}

// ── Rollout event row (event stream at the bottom) ─────────────────────────

function renderRolloutEventRow(item: any): string {
  const rollout = describeRollout(item);
  const rolloutKey = makeRolloutKey(item);
  const expanded = !!state.expandedRolloutKeys[rolloutKey];
  const revShort = (item.deploymentRevision ?? "").slice(0, 8);
  const assets = item.assets ?? [];

  // Build event type label and icon color
  let eventLabel = rollout.statusText;
  let dotClass = rollout.pointClass;
  if (item.newIntent) { eventLabel = "New intent"; dotClass = "point-new"; }
  else if (item.rollback) { eventLabel = "Rollback"; dotClass = "point-rollback"; }
  else if (item.selfHealing) { eventLabel = "Self-heal"; dotClass = "point-heal"; }
  else if (item.current) {
    if (item.healthStatus === "failing") { eventLabel = "Error"; dotClass = "point-failing"; }
    else if (item.healthStatus === "attention") { eventLabel = "Degraded"; dotClass = "point-degraded"; }
    else { eventLabel = "Deployed"; dotClass = "point-current"; }
  } else {
    eventLabel = "Deployed";
  }

  const changedAssets = assets.filter((a: any) => a.change && a.change !== "unchanged");
  const assetSummary = changedAssets.length
    ? changedAssets.slice(0, 3).map((a: any) => escapeHtml(a.name)).join(", ") + (changedAssets.length > 3 ? ` +${changedAssets.length - 3}` : "")
    : assets.length ? `${assets.length} asset${assets.length === 1 ? "" : "s"}` : "";

  return `
    <div class="rollout-event-row${item.current ? " event-row-current" : ""}${expanded ? " event-row-expanded" : ""}">
      <div class="rollout-event-row-main">
        <div class="rollout-event-dot-col">
          <span class="rollout-event-dot rollout-lane-point ${dotClass}" aria-hidden="true"></span>
          <span class="rollout-event-line" aria-hidden="true"></span>
        </div>
        <div class="rollout-event-body">
          <div class="rollout-event-top">
            <span class="rollout-event-intent">${escapeHtml(item.intent ?? "—")}</span>
            <span class="rollout-event-type rollout-type-${dotClass.replace("point-", "")}">${escapeHtml(eventLabel)}</span>
            ${item.current ? '<span class="rollout-event-current-badge">current</span>' : ""}
          </div>
          <div class="rollout-event-meta">
            <span class="rollout-event-time" title="${escapeAttr(formatDateTime(item.createdAt))}">${escapeHtml(formatRolloutShortTime(new Date(item.createdAt).getTime()))}</span>
            <span class="rollout-event-rev" title="${escapeAttr(item.deploymentRevision ?? "")}">${escapeHtml(revShort)}</span>
            ${item.target ? `<span class="rollout-event-target">${escapeHtml(item.target)}</span>` : ""}
            ${assetSummary ? `<span class="rollout-event-assets">${assetSummary}</span>` : ""}
          </div>
          ${item.summary ? `<div class="rollout-event-summary">${escapeHtml(item.summary)}</div>` : ""}
          ${item.rollback && item.rollbackTo ? `<div class="rollout-event-rollback-note">↩ rolled back to <code>${escapeHtml(item.rollbackTo.slice(0, 8))}</code>${item.rollbackReason ? ` — ${escapeHtml(item.rollbackReason)}` : ""}</div>` : ""}
          ${item.healthSummary && item.current ? `<div class="rollout-event-health-note">${escapeHtml(item.healthSummary)}</div>` : ""}
        </div>
        <button
          class="rollout-event-expand-btn"
          type="button"
          data-rollout-toggle="${escapeAttr(rolloutKey)}"
          aria-expanded="${expanded ? "true" : "false"}"
          title="${expanded ? "Hide assets" : `Show ${assets.length} asset${assets.length === 1 ? "" : "s"}`}"
        >${expanded ? "▲" : "▼"}</button>
      </div>
      ${expanded && assets.length ? `
        <div class="rollout-event-assets-detail">
          ${assets.map((asset: any) => `
            <div class="rollout-event-asset-row">
              <span class="rollout-event-asset-type">${escapeHtml(asset.type || "Asset")}</span>
              <span class="rollout-event-asset-name">${escapeHtml(asset.name)}</span>
              <span class="rollout-event-asset-version">${escapeHtml(asset.version ? asset.version.slice(0, 8) : revShort)}</span>
              ${renderBadge(rolloutChangeStatus(asset.change), humanize(asset.change || "updated"), undefined, undefined, undefined, rolloutChangeHint(asset.change))}
            </div>
          `).join("")}
        </div>
      ` : ""}
    </div>
  `;
}

// ── Rollout lane rendering ──────────────────────────────────────────────────

function renderRolloutLane(
  lane: { intent: string; items: any[] },
  minTime: number,
  span: number,
): string {
  const now = Date.now();
  const currentItem = lane.items.find((it: any) => it.current) ?? lane.items[lane.items.length - 1];
  const rolloutDesc = currentItem ? describeRollout(currentItem) : null;

  // Segments
  const segments: string[] = [];
  for (let index = 0; index < lane.items.length; index++) {
    const item = lane.items[index];
    const isLast = index === lane.items.length - 1;
    const start = new Date(item.createdAt).getTime();
    const appliedAt = parseTimestamp(item.appliedAt);
    const next = isLast ? Math.max(start, now) : new Date(lane.items[index + 1].createdAt).getTime();
    const canSplit = isLast && appliedAt !== null && appliedAt > start && appliedAt < next;
    if (canSplit) {
      const left1 = pct(start, minTime, span);
      const splitLeft = Math.max(left1 + 0.5, pct(appliedAt!, minTime, span));
      const width1 = Math.max(0.5, splitLeft - left1);
      segments.push(`<div class="rollout-lane-segment seg-deploying" style="left:${left1.toFixed(3)}%;width:${width1.toFixed(3)}%" title="Deploying: ${formatRolloutShortTime(start)}"></div>`);
      const nextLeft = Math.max(splitLeft + 0.5, pct(next, minTime, span));
      const width2 = Math.max(0.5, nextLeft - splitLeft);
      const stableClass = describeRollout(item).segmentClass;
      segments.push(`<div class="rollout-lane-segment ${stableClass}" style="left:${splitLeft.toFixed(3)}%;width:${width2.toFixed(3)}%"></div>`);
    } else {
      const left = pct(start, minTime, span);
      const nextLeft = Math.max(left + 1, pct(next, minTime, span));
      const width = Math.max(1, nextLeft - left);
      const activeRollout = isLast ? describeRollout(item) : describeRollout(lane.items[index + 1]);
      segments.push(`<div class="rollout-lane-segment ${activeRollout.segmentClass}" style="left:${left.toFixed(3)}%;width:${width.toFixed(3)}%"></div>`);
    }
  }

  // Markers
  const markers = lane.items.map((item: any, idx: number) => {
    const rolloutKey = makeRolloutKey(item);
    const expanded = !!state.expandedRolloutKeys[rolloutKey];
    const at = new Date(item.createdAt).getTime();
    const left = Math.max(0.5, Math.min(99.5, pct(at, minTime, span)));
    const rollout = describeRollout(item);
    const revShort = (item.deploymentRevision ?? "").slice(0, 7);
    return `
      <div class="rollout-point-group" style="left:${left.toFixed(3)}%">
        <button
          class="rollout-lane-point ${rollout.pointClass}${expanded ? " active" : ""}"
          type="button"
          data-rollout-toggle="${escapeAttr(rolloutKey)}"
          aria-expanded="${expanded ? "true" : "false"}"
          title="${escapeAttr(`${rollout.statusText}: ${item.deploymentRevision} — ${formatDateTime(item.createdAt)}`)}"
        ></button>
        <span class="rollout-point-label" title="${escapeAttr(item.deploymentRevision ?? "")}">${escapeHtml(revShort)}</span>
        ${item.current && idx === lane.items.length - 1 ? '<span class="rollout-point-current-badge">now</span>' : ''}
      </div>
    `;
  });

  const phases = buildLanePhases(lane.items);
  const phaseBar = renderPhaseBar(phases);

  // Current status chip
  const statusChip = rolloutDesc
    ? `<span class="rollout-lane-status-chip chip-${rolloutDesc.pointClass.replace("point-", "")}" title="${escapeAttr(rolloutDesc.statusText)}">${escapeHtml(rolloutDesc.statusText)}</span>`
    : "";

  return `
    <div class="rollout-lane-row">
      <div class="rollout-lane-label-col">
        <div class="rollout-lane-intent" title="${escapeAttr(lane.intent)}">${escapeHtml(lane.intent)}</div>
        <div class="rollout-lane-label-meta">
          ${statusChip}
          <span class="rollout-lane-count">${lane.items.length}×</span>
        </div>
      </div>
      <div class="rollout-lane-chart-col">
        <div class="rollout-lane-track-wrap">
          <div class="rollout-lane-track"></div>
          <div class="rollout-lane-segments">${segments.join("")}</div>
          <div class="rollout-lane-points">${markers.join("")}</div>
        </div>
        ${phaseBar}
        ${lane.items
          .filter((item: any) => state.expandedRolloutKeys[makeRolloutKey(item)])
          .map((item: any) => renderRolloutCard(item))
          .map((card) => `<div class="rollout-lane-card-wrap">${card}</div>`)
          .join("")}
      </div>
    </div>
  `;
}

// ── Rollout detail card (expanded from lane marker) ─────────────────────────

function renderRolloutCard(item: any): string {
  const rollout = describeRollout(item);
  const assets = item.assets ?? [];
  const assetCount = assets.length;
  const rolloutKey = makeRolloutKey(item);
  const expanded = !!state.expandedRolloutKeys[rolloutKey];

  const diagnosticTitle = item.healthText || rollout.statusText;
  const diagnosticDetail = item.healthSummary || "";
  const statusBadge = renderBadge(
    rollout.statusKey,
    rollout.statusText,
    diagnosticTitle,
    diagnosticDetail,
    undefined,
    rolloutStatusHint(rollout.statusText),
  );

  const revShort = (item.deploymentRevision ?? "").slice(0, 8);
  const revFull = item.deploymentRevision ?? "";

  return `
    <div class="rollout-detail-card ${rollout.cardClass}">
      <div class="rollout-detail-header">
        <div class="rollout-card-top">
          <div class="rollout-card-rev" title="${escapeAttr(revFull)}">
            <span class="rollout-card-rev-hash">${escapeHtml(revShort)}</span>
          </div>
          <div class="rollout-card-status-row">
            ${statusBadge}
            ${item.rollbackTo ? `<span class="rollout-card-rollback-info" title="Rolled back to this revision">rolled back to <code>${escapeHtml(item.rollbackTo.slice(0, 8))}</code></span>` : ""}
          </div>
        </div>

        <div class="rollout-card-meta">
          <span title="${escapeAttr(formatDateTime(item.createdAt))}">${escapeHtml(formatRolloutShortTime(new Date(item.createdAt).getTime()))}</span>
          ${item.target ? `<span>${escapeHtml(item.target)}</span>` : ""}
          ${item.summary ? `<span class="rollout-card-summary-text">${escapeHtml(item.summary)}</span>` : ""}
        </div>

        ${buildRollbackDetail(item)}
      </div>

      ${expanded && assetCount ? `
        <div class="rollout-card-assets">
          ${assets.map((asset: any) => `
            <div class="rollout-card-asset">
              <div class="rollout-card-asset-name">${escapeHtml(asset.name)}</div>
              <div class="rollout-card-asset-meta">
                <span>${escapeHtml(asset.type || "Asset")}</span>
                <span class="rollout-card-asset-version">${escapeHtml(asset.version || item.deploymentRevision)}</span>
                ${renderBadge(rolloutChangeStatus(asset.change), humanize(asset.change || "updated"), undefined, undefined, undefined, rolloutChangeHint(asset.change))}
              </div>
            </div>
          `).join("")}
        </div>
      ` : ""}

      <button
        class="rollout-card-toggle"
        type="button"
        data-rollout-toggle="${escapeAttr(rolloutKey)}"
        aria-expanded="${expanded ? "true" : "false"}"
      >
        <span>${expanded ? "Hide details" : assetCount ? `Show ${assetCount} asset${assetCount === 1 ? "" : "s"}` : "No assets"}</span>
      </button>
    </div>
  `;
}

function makeRolloutAxisTicks(min: number, max: number, count: number): Array<{ left: number; label: string }> {
  if (count <= 1 || max <= min) {
    return [{ left: 0, label: formatRolloutAxisLabel(min) }];
  }
  const ticks: Array<{ left: number; label: string }> = [];
  const span = max - min;
  for (let idx = 0; idx < count; idx++) {
    const ratio = idx / (count - 1);
    const ts = min + span * ratio;
    ticks.push({ left: Number((ratio * 100).toFixed(3)), label: formatRolloutAxisLabel(ts) });
  }
  return ticks;
}

function formatRolloutAxisLabel(timestampMs: number): string {
  const date = new Date(timestampMs);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  const datePart = date.toLocaleDateString(undefined, { month: "short", day: "numeric" });
  const timePart = date.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hour12: false });
  return `${datePart}, ${timePart}`;
}

function formatSplitTime(ms: number): string {
  const date = new Date(ms);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hour12: false });
}

function formatRolloutShortTime(ms: number): string {
  const date = new Date(ms);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleDateString(undefined, { month: "short", day: "numeric" }) + " " + date.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hour12: false });
}

interface RolloutPhase {
  type: string;
  label: string;
  startMs: number;
  endMs: number;
  cssClass: string;
  rollout: any;
}

function buildLanePhases(items: any[]): RolloutPhase[] {
  const phases: RolloutPhase[] = [];
  const now = Date.now();
  const MAX_PHASE_MS = 3600_000;

  const rollbackItems = items.filter((it: any) => !!it.rollback);

  for (let i = 0; i < items.length; i++) {
    const item = items[i];
    const nextItem = items[i + 1];

    const createdAt = parseTimestamp(item.createdAt);
    if (createdAt === null) continue;
    const appliedAt = parseTimestamp(item.appliedAt);
    const nextCreatedAt = nextItem ? parseTimestamp(nextItem.createdAt) : null;

    const hasFailureAfter = nextItem != null
      && !!nextItem.rollback
      && nextItem.rollbackTo === item.deploymentRevision;

    if (item.rollback) {
      const recoverEnd = appliedAt || Math.min(createdAt + 60000, nextCreatedAt || createdAt + 60000);
      if (recoverEnd > createdAt) {
        phases.push({
          type: "recovering",
          label: "Recover",
          startMs: createdAt,
          endMs: recoverEnd,
          cssClass: "phase-recovering",
          rollout: item,
        });
      }
      const stableEnd = nextCreatedAt || (item.current ? now : createdAt + 60000);
      const clampedEnd = item.current ? stableEnd : Math.min(stableEnd, recoverEnd + MAX_PHASE_MS);
      if (clampedEnd > recoverEnd) {
        let pType = "healthy";
        let cssClass = "phase-healthy";
        if (item.healthStatus === "failing") {
          pType = "failing"; cssClass = "phase-failing";
        } else if (item.healthStatus === "attention") {
          pType = "degraded"; cssClass = "phase-degraded";
        }
        const compressed = item.current && !nextItem && (clampedEnd - recoverEnd > 5 * 60 * 1000);
        phases.push({
          type: pType,
          label: item.healthStatus === "failing" ? "Failed" : item.healthStatus === "attention" ? "Degraded" : "Healthy",
          startMs: recoverEnd,
          endMs: clampedEnd,
          cssClass: compressed ? cssClass + " phase-compressed" : cssClass,
          rollout: item,
        });
      }
      continue;
    }

    if (hasFailureAfter) {
      const failEnd = nextCreatedAt || createdAt + 30000;
      phases.push({
        type: "failing",
        label: "Failed",
        startMs: createdAt,
        endMs: failEnd,
        cssClass: "phase-failing",
        rollout: item,
      });
      continue;
    }

    const deployEnd = appliedAt || Math.min(createdAt + 30000, nextCreatedAt || createdAt + 30000);

    const failedDuring = rollbackItems.find((rb: any) => {
      const rbAt = parseTimestamp(rb.createdAt);
      return rbAt !== null && rbAt > createdAt && deployEnd !== null && rbAt < deployEnd;
    });

    if (failedDuring && appliedAt !== null) {
      const failAt = parseTimestamp(failedDuring.createdAt)!;
      const recoverGap = 2000;
      if (failAt > createdAt + 2000) {
        phases.push({
          type: "deploying",
          label: "Deploy",
          startMs: createdAt,
          endMs: failAt,
          cssClass: "phase-deploying",
          rollout: item,
        });
      }
      phases.push({ type: "failing", label: "Failed", startMs: failAt, endMs: failAt + recoverGap, cssClass: "phase-failing", rollout: item });
      phases.push({ type: "recovering", label: "Recover", startMs: failAt + recoverGap, endMs: appliedAt, cssClass: "phase-recovering", rollout: item });
    } else if (deployEnd > createdAt) {
      phases.push({
        type: "deploying",
        label: "Deploy",
        startMs: createdAt,
        endMs: deployEnd,
        cssClass: "phase-deploying",
        rollout: item,
      });
    }

    const stableEnd = nextCreatedAt || (item.current ? now : createdAt + 60000);
    const clampedEnd = item.current ? stableEnd : Math.min(stableEnd, deployEnd + MAX_PHASE_MS);
    if (clampedEnd > deployEnd) {
      let pType = "healthy";
      let cssClass = "phase-healthy";
      if (item.healthStatus === "failing") {
        pType = "failing"; cssClass = "phase-failing";
      } else if (item.healthStatus === "attention") {
        pType = "degraded"; cssClass = "phase-degraded";
      } else if (item.selfHealing) {
        pType = "recovering"; cssClass = "phase-recovering";
      }
      const compressed = item.current && !nextItem && (clampedEnd - deployEnd > 5 * 60 * 1000);
      phases.push({
        type: pType,
        label: item.selfHealing ? "Recover" : item.healthStatus === "failing" ? "Failed" : item.healthStatus === "attention" ? "Degraded" : "Healthy",
        startMs: deployEnd,
        endMs: clampedEnd,
        cssClass: compressed ? cssClass + " phase-compressed" : cssClass,
        rollout: item,
      });
    }
  }

  phases.sort((a, b) => a.startMs - b.startMs);
  return phases;
}

function formatPhaseTime(ms: number): string {
  if (ms <= 0) return "";
  const sec = Math.round(ms / 1000);
  if (sec < 120) return sec + "s";
  if (sec < 3600) return Math.round(sec / 60) + "min";
  if (sec < 86400) {
    const h = Math.floor(sec / 3600);
    const m = Math.round((sec % 3600) / 60);
    return m > 0 ? h + "h " + m + "min" : h + "h";
  }
  const d = Math.floor(sec / 86400);
  const h = Math.round((sec % 86400) / 3600);
  if (d < 30) return h > 0 ? d + "d " + h + "h" : d + "d";
  return Math.round(d / 30) + "mo";
}

function renderPhaseBar(phases: RolloutPhase[]): string {
  if (!phases.length) return "";

  const CAP_STEADY_SEC = 300;
  const MIN_PHASE_SEC = 20;
  const capped = phases.map((p) => {
    const rawSec = (p.endMs - p.startMs) / 1000;
    if (p.type === "healthy" || p.type === "degraded") {
      return Math.min(rawSec, CAP_STEADY_SEC);
    }
    return Math.max(rawSec, MIN_PHASE_SEC);
  });
  const totalCapped = capped.reduce((s, v) => s + v, 0);

  return `
    <div class="rollout-phase-bar">
      ${phases.map((p, idx) => {
        const pct = totalCapped > 0 ? Math.max(2, (capped[idx] / totalCapped) * 100) : 100 / phases.length;
        const duration = formatPhaseTime(p.endMs - p.startMs);
        const label = duration ? `${p.label} ${duration}` : p.label;
        return `<div class="rollout-phase ${p.cssClass}" style="flex:0 1 ${pct}%" title="${escapeAttr(p.label + ": " + formatSplitTime(p.startMs) + " \u2192 " + formatSplitTime(p.endMs) + (duration ? " (" + duration + ")" : ""))}"><span>${escapeHtml(p.label)}</span>${duration ? `<span class="rollout-phase-duration">${duration}</span>` : ""}</div>`;
      }).join("")}
    </div>
  `;
}

function describeRollout(item: any): { statusText: string; statusKey: string; cardClass: string; segmentClass: string; pointClass: string } {
  if (item.current) {
    if (item.rollback) {
      return { statusText: "Current (rollback)", statusKey: "attention", cardClass: "card-current card-rollback", segmentClass: "seg-rollback", pointClass: "point-rollback" };
    }
    if (item.healthStatus === "failing") {
      return { statusText: "Error", statusKey: "failing", cardClass: "card-current card-failing", segmentClass: "seg-failing", pointClass: "point-failing" };
    }
    if (item.healthStatus === "attention") {
      return { statusText: "Degraded", statusKey: "attention", cardClass: "card-current card-degraded", segmentClass: "seg-degraded", pointClass: "point-degraded" };
    }
    if (item.healthStatus === "healthy" || item.healthStatus === "ready") {
      return { statusText: "Current", statusKey: "healthy", cardClass: "card-current", segmentClass: "seg-current", pointClass: "point-current" };
    }
    if (item.newIntent) {
      return { statusText: "New intent", statusKey: "pending", cardClass: "card-current card-new", segmentClass: "seg-new", pointClass: "point-new" };
    }
    return { statusText: "Current", statusKey: "healthy", cardClass: "card-current", segmentClass: "seg-current", pointClass: "point-current" };
  }
  if (item.newIntent) {
    return { statusText: "New intent", statusKey: "pending", cardClass: "card-new", segmentClass: "seg-new", pointClass: "point-new" };
  }
  if (item.rollback) {
    return { statusText: "Rollback", statusKey: "attention", cardClass: "card-rollback", segmentClass: "seg-rollback", pointClass: "point-rollback" };
  }
  if (item.selfHealing) {
    return { statusText: "Self-heal", statusKey: "neutral", cardClass: "", segmentClass: "seg-heal", pointClass: "point-heal" };
  }
  return { statusText: "Superseded", statusKey: "neutral", cardClass: "", segmentClass: "seg-old", pointClass: "point-old" };
}

function rolloutStatusHint(statusText: string): string {
  switch (statusText) {
    case "Current":
      return "This is the latest successful rollout revision for the intent.";
    case "Current (rollback)":
      return "The intent was rolled back to this revision after a failed deploy.";
    case "Error":
      return "The current rollout has failing assets (e.g. ImagePullBackOff, CrashLoopBackOff).";
    case "Degraded":
      return "The current rollout has assets that are not fully ready.";
    case "New intent":
      return "The intent appeared for the first time in this rollout.";
    case "Self-heal":
      return "Guardian reconciled drift and re-applied the desired state without a new intent change.";
    case "Rollback":
      return "Guardian reverted to a previously known-good deployment revision.";
    case "Recover":
      return "Guardian is re-deploying after a failed APPLY attempt (auto-heal rollout).";
    default:
      return "An older rollout kept for history; it is no longer the active revision.";
  }
}

function rolloutChangeHint(change: string | undefined): string {
  switch ((change ?? "").toLowerCase()) {
    case "added":
      return "This asset was introduced in this rollout.";
    case "removed":
      return "This asset was removed in this rollout.";
    case "refreshed":
      return "Guardian re-applied this asset during self-heal to restore desired state.";
    case "updated":
      return "This asset definition or effective version changed in this rollout.";
    default:
      return "This asset participated in this rollout.";
  }
}

function toggleRolloutExpanded(rolloutKey: string): void {
  if (!rolloutKey) return;
  state.expandedRolloutKeys = {
    ...state.expandedRolloutKeys,
    [rolloutKey]: !state.expandedRolloutKeys[rolloutKey],
  };
  renderRollouts();
}

function makeRolloutKey(item: any): string {
  return `${item.intent ?? ""}::${item.deploymentRevision ?? ""}`;
}

function buildRollbackDetail(item: any): string {
  if (!item.rollback) return "";
  const details: string[] = [];
  if (item.rollbackTo) {
    details.push(`Rolled back to revision <code>${escapeHtml(item.rollbackTo)}</code>`);
  }
  const reason = String(item.rollbackReason ?? "").trim();
  if (reason) {
    details.push(`Reason: ${escapeHtml(reason)}`);
  }
  if (!details.length) return "";
  return `<div class="rollout-tl-row"><div class="rollout-tl-rollback-detail">${details.join(" &middot; ")}</div></div>`;
}

function rolloutChangeStatus(change: string | undefined): string {
  switch ((change ?? "").toLowerCase()) {
    case "added":
      return "pending";
    case "removed":
      return "attention";
    default:
      return "healthy";
  }
}

function groupEventsByType(events: any[]): any[] {
  const groups = new Map<string, { latest: any; count: number }>();
  for (const event of events) {
    const key = `${event.intent ?? ""}::${event.title}`;
    const existing = groups.get(key);
    if (!existing || new Date(event.timestamp) > new Date(existing.latest.timestamp)) {
      groups.set(key, { latest: event, count: (existing?.count ?? 0) + 1 });
    } else {
      existing.count++;
    }
  }
  return Array.from(groups.values())
    .sort((a, b) => new Date(b.latest.timestamp).getTime() - new Date(a.latest.timestamp).getTime())
    .map((g) => ({ ...g.latest, groupCount: g.count }));
}

function renderEventCard(item: any): string {
  const countPill = item.groupCount > 1 ? `<span class="event-count-pill" title="${item.groupCount} occurrences">${item.groupCount}×</span>` : "";
  const titleNorm = (item.title ?? "").toLowerCase().replace(/[^a-z0-9]/g, "");
  const msgNorm = (item.message ?? "").toLowerCase().replace(/[^a-z0-9]/g, "");
  const showMsg = item.message && msgNorm !== titleNorm;
  return `
    <article class="timeline-card">
      <div class="timeline-head">
        <div>
          <span class="event-type-eyebrow">Event type</span>
          <h3>${escapeHtml(item.title ?? "Event")} ${countPill}</h3>
          ${showMsg ? `<div class="muted">${escapeHtml(item.message)}</div>` : ""}
        </div>
        ${renderBadge(item.status, item.displayStatus, item.title ?? "Event", item.message ?? "")}
      </div>
      <div class="timeline-meta">
        <span>${formatDateTime(item.timestamp)}</span>
        ${item.intent ? `<span>${escapeHtml(item.intent)}</span>` : ""}
        ${item.taskID ? `<span>${escapeHtml(item.taskID)}</span>` : ""}
        ${item.deploymentRevision ? `<span>${escapeHtml(item.deploymentRevision)}</span>` : ""}
      </div>
    </article>
  `;
}

function renderDeploymentCard(item: any): string {
  return `
    <article class="timeline-card">
      <div class="timeline-head">
        <div>
          <h3>${escapeHtml(item.intent)}</h3>
          <div class="muted">${escapeHtml(item.deploymentRevision)}</div>
        </div>
        ${renderBadge(item.status, item.displayStatus)}
      </div>
      <div class="timeline-meta">
        <span>${formatDateTime(item.createdAt)}</span>
        <span>${escapeHtml(item.target ?? "Unassigned")}</span>
        ${(item.taskIDs ?? []).map((t: string) => `<span>${escapeHtml(t)}</span>`).join("")}
      </div>
      <div class="timeline-assets">
        ${(item.assets ?? []).map((a: any) => `
          <div class="timeline-asset">
            <div class="flex justify-between items-start gap-2">
              <div>
                <strong class="text-[13px] text-text-primary">${escapeHtml(a.asset)}</strong>
                <div class="muted">${escapeHtml(a.summary ?? "")}</div>
              </div>
              ${renderBadge(a.status, a.displayStatus)}
            </div>
            <div class="fact-row mt-1">
              ${a.version ? `<span class="fact fact-release">Release: ${escapeHtml(a.version)}</span>` : ""}
              ${Object.entries(a.outputs ?? {}).map(([k, v]) => `<span class="fact">${escapeHtml(k)}=${escapeHtml(String(v))}</span>`).join("")}
            </div>
            <div class="timeline-asset-logs">
              ${(a.logs ?? []).map((l: any) => `<div class="timeline-log">${escapeHtml(l.level ?? "info")} · ${escapeHtml(l.message ?? "")}</div>`).join("")}
            </div>
          </div>
        `).join("")}
      </div>
    </article>
  `;
}

// ── Render: topology panel ────────────────────────────
function renderTopologyPanel(): void {
  const canvas = document.getElementById("topologyCanvas");
  if (!canvas) return;
  const topology = state.detail?.topology;
  renderTopologyLegend(document.getElementById("topologyLegend")!);
  renderTopology({
    canvas,
    topology,
    zoom: state.topology.zoom,
    savedPositions: state.topology.nodePositions,
    selectedNodeId: state.topology.selectedNodeId,
    filters: {
      contains: (document.getElementById("showContainEdges") as HTMLInputElement)?.checked ?? true,
      join: (document.getElementById("showJoinEdges") as HTMLInputElement)?.checked ?? true,
      routesTo: (document.getElementById("showSemanticEdges") as HTMLInputElement)?.checked ?? true,
      triggers: (document.getElementById("showSemanticEdges") as HTMLInputElement)?.checked ?? true,
      uses: (document.getElementById("showUsesEdges") as HTMLInputElement)?.checked ?? false,
      logsTo: (document.getElementById("showUsesEdges") as HTMLInputElement)?.checked ?? false,
      network: (document.getElementById("showUsesEdges") as HTMLInputElement)?.checked ?? false,
      dependsOn: (document.getElementById("showAssetEdges") as HTMLInputElement)?.checked ?? true,
      outputRef: (document.getElementById("showOutputEdges") as HTMLInputElement)?.checked ?? true,
    },
    showInfrastructure: (document.getElementById("showInfrastructure") as HTMLInputElement)?.checked ?? false,
    onSelectNode: (nodeId: string) => {
      state.topology.selectedNodeId = nodeId;
      renderTopologyDetailsPanel();
      renderTopologyPanel(); // re-render for selection highlight
    },
    onDragNode: (nodeId: string, positions: Record<string, { x: number; y: number }>) => {
      // Remember only the card the user actually moved. Freezing the whole
      // layout here would make later filter changes lay out around stale
      // positions and reintroduce overlaps.
      const pos = positions[nodeId];
      if (pos) state.topology.nodePositions[nodeId] = { x: pos.x, y: pos.y };
    },
  });
  renderTopologyDetailsPanel();
}

function renderTopologyDetailsPanel(): void {
  const container = document.getElementById("topologyDetails");
  if (!container) return;
  const topology = state.detail?.topology;
  if (!topology?.nodes?.length) {
    container.className = "empty-state text-sm text-text-muted";
    container.textContent = "Select a node to inspect its status, metadata, and linked details.";
    return;
  }
  const nodeMap = new Map<string, any>(topology.nodes.map((n: any) => [n.id, n]));
  const selectedNode = nodeMap.get(state.topology.selectedNodeId);
  if (!selectedNode) {
    container.className = "empty-state text-sm text-text-muted";
    container.textContent = "Select a node to inspect its status, metadata, and linked details.";
    return;
  }
  const filters = {
    contains: (document.getElementById("showContainEdges") as HTMLInputElement)?.checked ?? true,
    join: (document.getElementById("showJoinEdges") as HTMLInputElement)?.checked ?? true,
    routesTo: (document.getElementById("showSemanticEdges") as HTMLInputElement)?.checked ?? true,
    triggers: (document.getElementById("showSemanticEdges") as HTMLInputElement)?.checked ?? true,
    uses: (document.getElementById("showUsesEdges") as HTMLInputElement)?.checked ?? false,
    logsTo: (document.getElementById("showUsesEdges") as HTMLInputElement)?.checked ?? false,
    network: (document.getElementById("showUsesEdges") as HTMLInputElement)?.checked ?? false,
    dependsOn: (document.getElementById("showAssetEdges") as HTMLInputElement)?.checked ?? true,
    outputRef: (document.getElementById("showOutputEdges") as HTMLInputElement)?.checked ?? true,
  };
  const edges = (topology.edges ?? []).filter((e: any) => (filters as any)[e.kind] !== false);
  const relatedEdges = edges.filter((e: any) => e.from === selectedNode.id || e.to === selectedNode.id);
  const assetDoc = selectedNode.kind === "asset" ? findAssetInDetail(selectedNode.intent, selectedNode.asset ?? selectedNode.label) : null;
  const intentDoc = selectedNode.kind === "intent" ? findIntentInDetail(selectedNode.intent ?? selectedNode.label) : null;
  const propertyDetails = assetDoc ? renderAssetPropertiesBlock(assetDoc) : "";
  const outputFacts = renderOutputFacts(assetDoc?.outputs ?? intentDoc?.outputs ?? {}, assetDoc ? [] : (intentDoc?.outputHints ?? []));
  const refFacts = (assetDoc?.references ?? []).map((r: string) => `<span class="fact">${escapeHtml(r)}</span>`).join("");

  const relatedRows = relatedEdges.map((edge: any) => {
    const peerId = edge.from === selectedNode.id ? edge.to : edge.from;
    const peer = nodeMap.get(peerId);
    if (!peer) return "";
    const dir = edge.from === selectedNode.id ? "out" : "in";
    return `
      <div class="topology-detail-row">
        <span class="topology-detail-direction">${dir}</span>
        <span class="topology-detail-name">${escapeHtml(peer.label)}</span>
        <span class="topology-detail-kind">${escapeHtml(humanize(edge.kind))}</span>
      </div>
    `;
  }).join("");

  container.className = "topology-detail-card";
  container.innerHTML = `
    <div style="--node-accent:${topologyNodeAccent(selectedNode)}">
      <div class="topology-detail-header">
        <div class="topology-detail-icon">${escapeHtml(topologyNodeIcon(selectedNode))}</div>
        <div>
          <h3>${escapeHtml(selectedNode.label)}</h3>
          <p>${escapeHtml(topologyNodeSubtitle(selectedNode))}</p>
        </div>
      </div>
      <div class="pill-row mb-2">
        ${renderBadge(selectedNode.health ?? selectedNode.status, selectedNode.displayStatus ?? humanize(selectedNode.kind), selectedNode.label, selectedNode.description, `topology:${state.selectedPartition}:${selectedNode.id}`)}
        <span class="pill">${escapeHtml(humanize(selectedNode.kind))}</span>
        ${selectedNode.assetType ? `<span class="pill">${escapeHtml(assetTitle(selectedNode.assetType))}</span>` : ""}
      </div>
      <div class="topology-detail-copy">${escapeHtml(selectedNode.description ?? "")}</div>
      ${Object.keys(selectedNode.meta ?? {}).length ? `
        <div class="topology-detail-meta mt-2">
          ${Object.entries(selectedNode.meta ?? {}).map(([k, v]) => `<span class="fact">${escapeHtml(`${humanize(k)}: ${v}`)}</span>`).join("")}
        </div>
      ` : ""}
      ${propertyDetails ? `<div class="topology-detail-block"><div class="topology-detail-heading">Properties</div>${propertyDetails}</div>` : ""}
      ${outputFacts ? `<div class="topology-detail-block"><div class="topology-detail-heading">Outputs</div><div class="fact-row">${outputFacts}</div></div>` : ""}
      ${refFacts ? `<div class="topology-detail-block"><div class="topology-detail-heading">Output refs</div><div class="fact-row">${refFacts}</div></div>` : ""}
      <div class="topology-detail-block">
        <div class="topology-detail-heading">Linked edges</div>
        ${relatedRows ? `<div class="topology-detail-list">${relatedRows}</div>` : `<div class="muted">No linked edges after current filters.</div>`}
      </div>
    </div>
  `;
}

// ── Render: page chrome ───────────────────────────────
const PANEL_COPY: Record<string, { eyebrow: string; title: string }> = {
  overviewPanel: { eyebrow: "Control center", title: "Overview" },
  trafficPanel: { eyebrow: "Control center", title: "Traffic" },
  setPanel: { eyebrow: "Set", title: "Set" },
  registryPanel: { eyebrow: "Control center", title: "Connections" },
  unmanagedPanel: { eyebrow: "Control center", title: "Adopt" },
  scanPanel: { eyebrow: "Control center", title: "Adopt" },
  builderPanel:  { eyebrow: "Visual editor",  title: "Build" },
  runbooksPanel: { eyebrow: "Operations",     title: "Runbooks" },
  supplyChainPanel: { eyebrow: "Security",    title: "Supply chain" },
  topologyPanel: { eyebrow: "Deployment graph", title: "Topology" },
  rolloutsPanel: { eyebrow: "Release timeline", title: "Rollouts" },
  flagsPanel:    { eyebrow: "Release controls", title: "Feature flags" },
  historyPanel:  { eyebrow: "Push timeline",    title: "History" },
};

function renderPageChrome(): void {
  const activePanel = state.activePanel;
  const detail = state.detail;
  const copy = PANEL_COPY[activePanel] ?? PANEL_COPY.overviewPanel;
  const overviewOnly = activePanel === "overviewPanel";
  const hasSelection = Boolean(state.selectedPartition);
  const showOverviewChooser = overviewOnly && !hasSelection;

  // Section visibility — use style.display to beat Tailwind's display utilities
  const set = (id: string, visible: boolean) => {
    const el = document.getElementById(id);
    if (el) el.style.display = visible ? "" : "none";
  };
  const partitionScoped = ["overviewPanel", "topologyPanel", "rolloutsPanel", "flagsPanel", "historyPanel"].includes(activePanel);
  set("appGridSection", showOverviewChooser);
  set("setCardsSection", showOverviewChooser);
  set("summaryGrid", false);
  set("selectedPartitionHero", overviewOnly && hasSelection);
  set("sidebarPartitionSection", true);
  const healthLine = document.getElementById("overviewHealthLine");
  if (healthLine) healthLine.style.display = showOverviewChooser ? "flex" : "none";
  const tabsRow = document.getElementById("partitionTabs");
  if (tabsRow) tabsRow.style.display = partitionScoped && hasSelection ? "flex" : "none";

  setText("pageEyebrow", copy.eyebrow);
  setText("pageTitle", activePanel === "setPanel"
    ? selectedSetName()
    : activePanel === "overviewPanel" && hasSelection
      ? state.selectedPartition
      : copy.title);

  let subtitle = "Monitor partitions, inspect topology, and review history.";
  let pills = "";

  if (activePanel === "overviewPanel" && detail) {
    subtitle = `${detail.partition.manifest.spec?.deletionPolicy ?? "orphan"} policy · ${detail.partition.manifest.spec?.reconciliation?.mode ?? "manual"} reconcile · ${detail.intents.length} intents`;
    const freshness = partitionFreshness(detail);
    const freshnessBadge = renderBadge(
      freshness.status,
      freshness.label,
      `${detail.partition.manifest.metadata.name} snapshot freshness`,
      freshness.detail,
      `partition-freshness:${detail.partition.manifest.metadata.name}`,
    );
    pills = `${renderBadge(detail.health?.status, detail.health?.displayStatus ?? "Selected", `${detail.partition.manifest.metadata.name} health`, detail.health?.summary, `partition-health:${detail.partition.manifest.metadata.name}`)} ${freshnessBadge} ${detail.originLabel ? `<span class="pill origin-pill origin-${escapeAttr(detail.origin ?? "native")}" title="${escapeAttr(detail.originDetail ?? "")}">${escapeHtml(detail.originLabel)}</span>` : ""} <span class="pill">${detail.topology?.nodes?.length ?? 0} nodes</span>`;
  }
  if (activePanel === "builderPanel") {
    subtitle = detail ? `Compose intents and assets for ${detail.partition.manifest.metadata.name}.` : "Compose a new partition or edit an existing one.";
    pills = detail ? `<span class="pill">${escapeHtml(detail.partition.manifest.metadata.name)}</span><span class="pill">${detail.intents?.length ?? 0} intents</span>` : "";
  }
  if (activePanel === "registryPanel") {
    subtitle = "Agents, source repositories, and partition bindings.";
  }
  if (activePanel === "trafficPanel") {
    subtitle = "Native cloud, Kubernetes, and lb-edge load balancers.";
  }
  if (activePanel === "runbooksPanel") {
    subtitle = "Run versioned procedures, review history, and approve gated steps.";
  }
  if (activePanel === "supplyChainPanel") {
    subtitle = "Inspect image attestations, policy decisions, and CVE waivers.";
  }
  if (activePanel === "setPanel") {
    subtitle = "Named group of partitions; membership is virtual.";
    pills = "";
  }
  if (activePanel === "unmanagedPanel" || activePanel === "scanPanel") {
    subtitle = "Bring existing AWS stacks under repository ownership.";
  }
  if (activePanel === "topologyPanel") {
    subtitle = detail ? `Topology for ${detail.partition.manifest.metadata.name}.` : "Select a partition to inspect its graph.";
    pills = detail ? `<span class="pill">${escapeHtml(detail.partition.manifest.metadata.name)}</span><span class="pill">${detail.topology?.nodes?.length ?? 0} nodes</span>` : "";
  }
  if (activePanel === "rolloutsPanel") {
    subtitle = detail ? `Review archived rollout changes for ${detail.partition.manifest.metadata.name}.` : "Select a partition to inspect rollout history.";
    pills = detail ? `<span class="pill">${escapeHtml(detail.partition.manifest.metadata.name)}</span><span class="pill">${state.rollouts?.rollouts?.length ?? 0} rollouts</span>` : "";
  }
  if (activePanel === "flagsPanel") {
    const flagCount = Array.isArray(state.flags?.flags) ? state.flags.flags.length : 0;
    subtitle = detail ? `Inspect service-owned feature flags and kill switches for ${detail.partition.manifest.metadata.name}.` : "Select a partition to inspect feature flags.";
    pills = detail ? `<span class="pill">${escapeHtml(detail.partition.manifest.metadata.name)}</span><span class="pill">${flagCount} flags</span>${state.flags?.enabled ? "" : `<span class="pill">disabled</span>`}` : "";
  }
  if (activePanel === "historyPanel") {
    subtitle = detail ? `Review deployments and state changes for ${detail.partition.manifest.metadata.name}.` : "Select a partition to inspect history.";
    pills = detail ? `<span class="pill">${escapeHtml(detail.partition.manifest.metadata.name)}</span><span class="pill">${state.history?.deployments?.length ?? 0} deployments</span>` : "";
  }

  setText("pageSubtitle", subtitle);
  const pillsEl = document.getElementById("headerContextPills");
  if (pillsEl) { pillsEl.innerHTML = pills; pillsEl.style.display = pills.trim() ? "" : "none"; }

  const topnavEl = document.getElementById("topnavPartition");
  const topnavLabel = activePanel === "setPanel"
    ? selectedSetName()
    : partitionScoped && state.selectedPartition
      ? state.selectedPartition
      : copy.title || "Overview";
  if (topnavEl) topnavEl.textContent = topnavLabel;
}

// ── Helpers ───────────────────────────────────────────
function renderBadge(status: string | undefined, label?: string, diagnosticTitle?: string, diagnosticDetail?: string, diagnosticKey?: string, hint?: string): string {
  const normalized = String(status ?? "neutral").toLowerCase();
  const display = label ?? humanize(normalized);
  const detail = resolveDiagnosticDetail(diagnosticKey, normalized, diagnosticDetail);
  const clickable = (normalized === "failing" || normalized === "attention" || normalized === "drifted" || normalized === "drifted-locked") && detail.length > 0;
  const hintAttr = hint ? ` title="${escapeAttr(hint)}"` : "";
  if (!clickable) {
    return `<span class="badge badge-${escapeAttr(normalized)}"${hintAttr}>${escapeHtml(display)}</span>`;
  }
  return `<button type="button" class="badge badge-${escapeAttr(normalized)} badge-clickable" data-diagnostic-title="${escapeAttr((diagnosticTitle ?? display).trim())}" data-diagnostic-detail="${escapeAttr(detail)}" aria-label="Show diagnostic details for ${escapeAttr(display)}"${hintAttr}>${escapeHtml(display)}</button>`;
}

function parseTimestampMs(value: unknown): number | null {
  if (!value) {
    return null;
  }
  const str = String(value);
  if (str === "0001-01-01T00:00:00Z" || str === "") {
    return null;
  }
  const ms = Date.parse(str);
  if (!Number.isFinite(ms)) {
    return null;
  }
  return ms;
}

function parseTimestamp(value: unknown): number | null {
  if (!value) return null;
  const ms = Date.parse(String(value));
  return Number.isFinite(ms) ? ms : null;
}

function latestIntentSampleMs(intent: any): number | null {
  const ts = intent?.state?.timestamps ?? {};
  const candidates = [
    parseTimestampMs(ts.lastCheckAt),
    parseTimestampMs(ts.lastApplyAt),
    parseTimestampMs(ts.lastDiffAt),
    parseTimestampMs(ts.lastQueuedAt),
  ].filter((v): v is number => v !== null);
  if (candidates.length === 0) {
    return null;
  }
  return Math.max(...candidates);
}

function formatAgeMs(ageMs: number): string {
  const sec = Math.max(0, Math.floor(ageMs / 1000));
  if (sec < 60) {
    return `${sec}s ago`;
  }
  const min = Math.floor(sec / 60);
  if (min < 60) {
    return `${min}m ago`;
  }
  const hr = Math.floor(min / 60);
  if (hr < 24) {
    return `${hr}h ago`;
  }
  const day = Math.floor(hr / 24);
  return `${day}d ago`;
}

function intentFreshness(intent: any): { status: string; label: string; detail: string } {
  const sampleMs = latestIntentSampleMs(intent);
  if (sampleMs === null) {
    return {
      status: "neutral",
      label: "No sample",
      detail: "No reconciliation timestamps are available yet for this intent.",
    };
  }
  const ageMs = Date.now() - sampleMs;
  const stale = ageMs > STALE_SNAPSHOT_AFTER_MS;
  return {
    status: stale ? "attention" : "healthy",
    label: stale ? `Stale ${formatAgeMs(ageMs)}` : `Fresh ${formatAgeMs(ageMs)}`,
    detail: `Last sampled ${formatAgeMs(ageMs)} at ${formatDateTime(new Date(sampleMs).toISOString())}.`,
  };
}

function partitionFreshness(detail: any): { status: string; label: string; detail: string } {
  const intents = Array.isArray(detail?.intents) ? detail.intents : [];
  const samples = intents
    .map((intent: any) => latestIntentSampleMs(intent))
    .filter((v: number | null): v is number => v !== null);
  if (samples.length === 0) {
    return {
      status: "neutral",
      label: "No samples",
      detail: "No intent reconciliation timestamps are available for this partition.",
    };
  }
  const newest = Math.max(...samples);
  const ageMs = Date.now() - newest;
  const stale = ageMs > STALE_SNAPSHOT_AFTER_MS;
  return {
    status: stale ? "attention" : "healthy",
    label: stale ? `Stale snapshot ${formatAgeMs(ageMs)}` : `Fresh snapshot ${formatAgeMs(ageMs)}`,
    detail: `Most recent intent sample is ${formatAgeMs(ageMs)} old (${formatDateTime(new Date(newest).toISOString())}).`,
  };
}

function resolveDiagnosticDetail(cacheKey: string | undefined, status: string, detail: string | undefined): string {
  const key = String(cacheKey ?? "").trim();
  const nextDetail = String(detail ?? "").trim();
  if (!key) {
    return nextDetail;
  }
  if (status === "failing" || status === "attention" || status === "drifted" || status === "drifted-locked") {
    if (nextDetail) {
      state.diagnosticDetails[key] = nextDetail;
      return nextDetail;
    }
    return state.diagnosticDetails[key] ?? "";
  }
  delete state.diagnosticDetails[key];
  return nextDetail;
}

function joinDiagnosticLines(lines: Array<string | undefined | null>): string {
  return lines
    .map((line) => String(line ?? "").trim())
    .filter((line) => line.length > 0)
    .join("\n");
}

function ensureDiagnosticsModal(): HTMLElement {
  const existing = document.getElementById("diagnosticsModal");
  if (existing) return existing;

  const overlay = document.createElement("div");
  overlay.id = "diagnosticsModal";
  overlay.className = "diagnostics-modal hidden";
  overlay.innerHTML = `
    <div class="diagnostics-modal-card" role="dialog" aria-modal="true" aria-labelledby="diagnosticsModalTitle">
      <div class="diagnostics-modal-header">
        <h3 id="diagnosticsModalTitle">Status details</h3>
        <button type="button" class="diagnostics-close" data-diagnostics-close="true" aria-label="Close diagnostics">×</button>
      </div>
      <pre id="diagnosticsModalBody" class="diagnostics-modal-body"></pre>
    </div>
  `;
  overlay.addEventListener("click", (event) => {
    const target = event.target as HTMLElement;
    if (target === overlay || target.closest("[data-diagnostics-close='true']")) {
      closeDiagnosticsModal();
    }
  });
  document.body.appendChild(overlay);
  return overlay;
}

function openDiagnosticsModal(title: string, detail: string): void {
  const overlay = ensureDiagnosticsModal();
  const titleEl = overlay.querySelector<HTMLElement>("#diagnosticsModalTitle");
  const bodyEl = overlay.querySelector<HTMLElement>("#diagnosticsModalBody");
  if (titleEl) {
    titleEl.textContent = title.trim() || "Status details";
  }
  if (bodyEl) {
    bodyEl.textContent = detail.trim();
  }
  overlay.classList.remove("hidden");
  document.body.classList.add("diagnostics-open");
}

function closeDiagnosticsModal(): void {
  const overlay = document.getElementById("diagnosticsModal");
  if (!overlay) return;
  overlay.classList.add("hidden");
  document.body.classList.remove("diagnostics-open");
}

function renderProgressingInfo(detail: any): string {
  const reconcileMode = detail.partition?.manifest?.spec?.reconciliation?.mode ?? "manual";
  const managedBy = detail.partition?.manifest?.spec?.labels?.managedBy ?? "";
  const intents = detail.intents ?? [];
  const hasPusher = intents.some((i: any) => i.targetSummary && i.targetSummary !== "Unassigned");
  const pendingCount = detail.health?.pending ?? 0;
  const lines: string[] = [];
  lines.push(`${pendingCount} asset${pendingCount !== 1 ? "s are" : " is"} in <strong>Planned</strong> state — no reconcile has run yet.`);
  if (managedBy === "external-compose") lines.push("Resources in this partition are managed externally by Docker Compose.");
  if (reconcileMode === "manual") {
    if (hasPusher) lines.push("Click <strong>Reconcile now</strong> in the sidebar to run the first reconcile and deploy assets.");
    else lines.push("No pusher is assigned. Assets will stay in Planned state until a pusher is configured.");
  } else {
    lines.push("The reconciler will process these assets automatically in the next cycle.");
  }
  return `<div class="info-callout mt-2"><span class="info-callout-icon">?</span><div><strong>Why is this partition Progressing?</strong><p>${lines.join(" ")}</p></div></div>`;
}

function tileLabelEntries(labels: Record<string, string>): string[] {
  const ordered = ["component", "role", "stack", "topology"];
  const values: string[] = [];
  ordered.forEach((k) => { if (labels[k]) values.push(labels[k]); });
  return [...new Set(values)];
}

function findIntentInDetail(intentName: string): any {
  return (state.detail?.intents ?? []).find((i: any) => i.name === intentName) ?? null;
}

function findAssetInDetail(intentName: string, assetName: string): any {
  const intent = findIntentInDetail(intentName);
  return intent?.assets?.find((a: any) => a.name === assetName) ?? null;
}

// ── Topology node helpers ─────────────────────────────
const ACCESSIBLE_NODE_COLORS = {
  partition: "#F0E442",
  intent: "#CC79A7",
  runtime: "#0072B2",
  config: "#009E73",
  storage: "#56B4E9",
  traffic: "#D55E00",
  muted: "#8B949E",
};

function topologyNodeAccent(node: any): string {
  if (node.kind === "partition") return ACCESSIBLE_NODE_COLORS.partition;
  if (node.kind === "intent") return ACCESSIBLE_NODE_COLORS.intent;
  const family = topologyObservedFamily(node);
  if (family === "runtime") return ACCESSIBLE_NODE_COLORS.runtime;
  if (family === "traffic") return ACCESSIBLE_NODE_COLORS.traffic;
  if (family === "storage") return ACCESSIBLE_NODE_COLORS.storage;
  if (family === "config") return ACCESSIBLE_NODE_COLORS.config;
  if (family === "infra") return ACCESSIBLE_NODE_COLORS.muted;
  return assetAccent(node.assetType ?? node.kind);
}
function topologyNodeIcon(node: any): string {
  if (node.kind === "partition") return "◫";
  if (node.kind === "intent") return "⊞";
  const family = topologyObservedFamily(node);
  if (family === "runtime") return "▣";
  if (family === "traffic") return "⇄";
  if (family === "storage") return "⛁";
  if (family === "config") return "≡";
  if (family === "infra") return "⬡";
  return assetIcon(node.assetType ?? node.kind);
}
function topologyNodeSubtitle(node: any): string {
  if (node.kind === "partition") return `${node.meta?.reconciliation ?? "manual"} reconcile · ${node.meta?.deletionPolicy ?? "orphan"} delete`;
  if (node.kind === "intent") return node.meta?.target ?? node.displayStatus ?? "Intent";
  const provider = String(node.meta?.provider ?? "");
  const resourceType = String(node.meta?.resourceType ?? node.meta?.cfnType ?? "");
  if (provider === "gcp") return gcpTopologySubtitle(resourceType);
  if (provider === "kubernetes") {
    const namespace = String(node.meta?.location ?? "");
    return namespace ? `${resourceType} · ${namespace}` : resourceType;
  }
  return `${assetTitle(node.assetType ?? node.kind)} · ${node.displayStatus ?? "Asset"}`;
}
function gcpTopologySubtitle(resourceType: string): string {
  const raw = String(resourceType ?? "");
  const slash = raw.indexOf("/");
  if (slash < 0) return raw;
  const service = raw.slice(0, slash).replace(/\.googleapis\.com$/, "");
  return `${service} / ${raw.slice(slash + 1)}`;
}
function topologyObservedFamily(node: any): string {
  const provider = String(node.meta?.provider ?? "");
  const resourceType = String(node.meta?.resourceType ?? node.meta?.cfnType ?? "");
  if (provider === "gcp") {
    if (resourceType.startsWith("run.googleapis.com/")) return "runtime";
    if (resourceType.startsWith("storage.googleapis.com/") || resourceType.startsWith("file.googleapis.com/")) return "storage";
    if (resourceType.startsWith("secretmanager.googleapis.com/")) return "config";
    if (resourceType.startsWith("sqladmin.googleapis.com/")) return "traffic";
    if (resourceType.startsWith("logging.googleapis.com/") || resourceType.startsWith("monitoring.googleapis.com/")) return "config";
    if (resourceType.startsWith("compute.googleapis.com/") || resourceType.startsWith("servicenetworking.googleapis.com/")) return "infra";
    return "";
  }
  if (provider === "kubernetes") {
    switch (resourceType.toLowerCase()) {
      case "deployment": return "runtime";
      case "service", "ingress": return "traffic";
      case "configmap", "secret", "serviceaccount": return "config";
      case "persistentvolumeclaim": return "storage";
      case "networkpolicy": return "infra";
      default: return "";
    }
  }
  return "";
}

// ── Asset helpers ─────────────────────────────────────
const LIBRARY_SECTION_ORDER = ["Compute","Network","Config","Storage","Operations"];
const ASSET_ACCENTS: Record<string, string> = {
  Compute: ACCESSIBLE_NODE_COLORS.runtime,
  Volume: ACCESSIBLE_NODE_COLORS.storage,
  Config: ACCESSIBLE_NODE_COLORS.config,
  ObjectStore: ACCESSIBLE_NODE_COLORS.storage,
  Database: ACCESSIBLE_NODE_COLORS.traffic,
  SQLDatabase: ACCESSIBLE_NODE_COLORS.traffic,
  LoadBalancer: ACCESSIBLE_NODE_COLORS.traffic,
  Observability: ACCESSIBLE_NODE_COLORS.config,
};

// ── Fact label helpers ────────────────────────────────
const FACT_HINTS: Record<string, string> = {
  Image:     "Container image reference (registry/name:tag@digest)",
  Scale:     "Desired replica count",
  Env:       "Environment variables injected at runtime",
  Config:    "ConfigMap or file mounts",
  Storage:   "Persistent volume mounts",
  Ports:     "Exposed service ports",
  Port:      "Service listener port",
  Health:    "Health check probe is configured",
  CPU:       "CPU resource limit/request",
  Memory:    "Memory resource limit/request",
  Engine:    "Storage engine or database type",
  Version:   "Engine version",
  Database:  "Database name",
  Mode:      "Deployment or storage mode",
  Endpoint:  "Connection endpoint address",
  Size:      "Volume storage capacity",
  Access:    "Volume access mode (e.g. ReadWriteOnce)",
  Format:    "Config file format (yaml / json / env)",
  Files:     "Config file definitions",
  Inline:    "Config data is defined inline in the manifest",
  Targets:   "Number of load balancer backend targets",
  Listeners: "Number of load balancer listeners",
  Buckets:   "Object storage bucket names",
  Provider:  "Observability provider",
  Receivers: "Telemetry input protocols",
  Exporters: "Telemetry export destinations",
  Outputs:   "Output keys exposed to dependent intents",
};
const FACT_COLOR: Record<string, string> = {
  Scale:    "fact-scale",
  Ports:    "fact-port",
  Port:     "fact-port",
  CPU:      "fact-resource",
  Memory:   "fact-resource",
  Env:      "fact-env",
  Storage:  "fact-storage",
  Size:     "fact-storage",
  Engine:   "fact-engine",
  Version:  "fact-engine",
  Outputs:  "fact-outputs",
};
function factClass(label: string): string {
  if (label === "Release") return "fact-release";
  return FACT_COLOR[label] ? ` ${FACT_COLOR[label]}` : "";
}
function factTitle(label: string): string {
  return FACT_HINTS[label] ?? label;
}

function assetTemplate(assetType: string): any | null {
  return (state.catalog?.assetTypes ?? []).find((t: any) => t.type === assetType) ?? null;
}

function normalizeAssetHintPath(path: string): string {
  return path.replace(/\[\d+\]/g, "[]");
}

function hintForPath(hints: any[] | undefined, path: string): any | null {
  const normalized = normalizeAssetHintPath(path);
  const topLevel = normalized.replace(/\[\]/g, "").split(".")[0];
  return (hints ?? []).find((hint: any) => hint.path === normalized || hint.path === topLevel)
    ?? null;
}

function assetHintForPath(assetDoc: any, path: string): any | null {
  const template = assetTemplate(assetDoc?.type ?? "");
  return hintForPath(assetDoc?.hints, path)
    ?? hintForPath(template?.hints, path)
    ?? hintForPath(template?.fields, path)
    ?? null;
}

function flattenAssetProperties(value: any, path = ""): Array<{ path: string; value: string }> {
  if (value == null || value === "") return [];
  if (Array.isArray(value)) {
    if (!value.length) return path ? [{ path, value: "[]" }] : [];
    return value.flatMap((item, index) => flattenAssetProperties(item, `${path}[${index}]`));
  }
  if (typeof value === "object") {
    const entries = Object.entries(value);
    if (!entries.length) return path ? [{ path, value: "{}" }] : [];
    return entries.flatMap(([key, child]) => flattenAssetProperties(child, path ? `${path}.${key}` : key));
  }
  return path ? [{ path, value: String(value) }] : [];
}

function formatJourneyPath(path: string): string {
  return path.replace(/\.(\d+)(?=\.|$)/g, "[$1]");
}

function flattenJourneyValues(value: any, path = ""): string[] {
  if (value == null || value === "") return [];
  if (Array.isArray(value)) {
    return value.flatMap((item, index) => flattenJourneyValues(item, `${path}[${index}]`));
  }
  if (typeof value === "object") {
    return Object.entries(value).flatMap(([key, child]) =>
      flattenJourneyValues(child, path ? `${path}.${key}` : key)
    );
  }
  return [`${formatJourneyPath(path)} = ${String(value)}`];
}

function renderProbeJourney(assetDoc: any): string {
  const props = assetDoc?.properties ?? {};
  const steps = Array.isArray(props.steps) ? props.steps : [];
  if (!steps.length) return "";
  const meta = [
    props.target ? `Target: ${props.target}` : "",
    props.type ? `Type: ${props.type}` : "",
    props.interval ? `Every ${props.interval}` : "",
    props.timeout ? `Timeout ${props.timeout}` : "",
    props.retries != null ? `${props.retries} retries` : "",
    props.enabled === false ? "Disabled" : "",
  ].filter(Boolean).map((fact) => `<span class="fact">${escapeHtml(fact)}</span>`).join("");

  const stepHtml = steps.map((step: any, index: number) => {
    const name = step?.name ? String(step.name) : `Step ${index + 1}`;
    const endpoint = step?.url
      ? String(step.url)
      : step?.address
        ? `${step.address}${step.port ? `:${step.port}` : ""}`
        : [step?.method, step?.path].filter(Boolean).join(" ");
    const rows: string[] = [];
    if (endpoint) {
      rows.push(`<div class="probe-journey__row"><span class="probe-journey__label">Request</span><code class="probe-journey__code">${escapeHtml(endpoint)}</code></div>`);
    }
    const statuses = Array.isArray(step?.expectStatus)
      ? step.expectStatus
      : step?.expectStatus != null
        ? [step.expectStatus]
        : [];
    if (statuses.length) {
      rows.push(`<div class="probe-journey__row"><span class="probe-journey__label">Expects</span>${statuses.map((status: any) => `<code class="probe-journey__code">${escapeHtml(String(status))}</code>`).join("")}</div>`);
    }
    if (step?.expectBody) {
      rows.push(`<div class="probe-journey__row"><span class="probe-journey__label">Response body</span><span class="probe-journey__value">${escapeHtml(String(step.expectBody))}</span></div>`);
    }
    const jsonFacts = flattenJourneyValues(step?.expectJson);
    if (jsonFacts.length) {
      rows.push(`<div class="probe-journey__row"><span class="probe-journey__label">Expected JSON</span>${jsonFacts.map((fact) => `<code class="probe-journey__code">${escapeHtml(fact)}</code>`).join("")}</div>`);
    }
    const captures = flattenJourneyValues(step?.capture);
    if (captures.length) {
      rows.push(`<div class="probe-journey__row"><span class="probe-journey__label">Capture</span>${captures.map((fact) => `<code class="probe-journey__code">${escapeHtml(fact)}</code>`).join("")}</div>`);
    }
    if (step?.body) {
      rows.push(`<div class="probe-journey__row"><span class="probe-journey__label">Request body</span><code class="probe-journey__code">${escapeHtml(truncate(String(step.body), 240))}</code></div>`);
    }
    const headers = step?.headers && typeof step.headers === "object" ? Object.entries(step.headers) : [];
    if (headers.length) {
      rows.push(`<div class="probe-journey__row"><span class="probe-journey__label">Headers</span>${headers.map(([key, value]) => `<code class="probe-journey__code">${escapeHtml(`${key}: ${String(value)}`)}</code>`).join("")}</div>`);
    }
    const options = ["type", "service", "grpcMethod", "timeout", "insecureSkipVerify"]
      .filter((key) => step?.[key] != null && step[key] !== "")
      .map((key) => `<code class="probe-journey__code">${escapeHtml(`${key}: ${String(step[key])}`)}</code>`)
      .join("");
    if (options) {
      rows.push(`<div class="probe-journey__row"><span class="probe-journey__label">Options</span>${options}</div>`);
    }
    return `<li class="probe-journey__step"><div class="probe-journey__step-head"><span class="probe-journey__index">${index + 1}</span><strong class="probe-journey__step-title">${escapeHtml(name)}</strong></div>${rows.join("")}</li>`;
  }).join("");

  const rawFacts = renderAssetPropertyFacts(assetDoc, { limit: Number.MAX_SAFE_INTEGER, truncateAt: 200 });
  return `<div class="probe-journey">
    <div class="probe-journey__meta">${meta}</div>
    <ol class="probe-journey__steps">${stepHtml}</ol>
    ${rawFacts ? `<details class="probe-journey__raw"><summary>Raw manifest properties</summary><div class="fact-row">${rawFacts}</div></details>` : ""}
  </div>`;
}

function renderAssetPropertiesBlock(assetDoc: any, options: { limit?: number; truncateAt?: number } = {}): string {
  const isProbe = String(assetDoc?.type ?? "").toLowerCase() === "probe";
  const hasSteps = isProbe && Array.isArray(assetDoc?.properties?.steps) && assetDoc.properties.steps.length > 0;
  if (hasSteps) return renderProbeJourney(assetDoc);
  return `<div class="fact-row">${renderAssetPropertyFacts(assetDoc, options)}</div>`;
}

function renderAssetPropertyFacts(assetDoc: any, options: { limit?: number; truncateAt?: number } = {}): string {
  const limit = options.limit ?? 16;
  const truncateAt = options.truncateAt ?? 48;
  const template = assetTemplate(assetDoc?.type ?? "");
  const fieldOrder = new Map<string, number>();
  (template?.fields ?? []).forEach((field: any, index: number) => {
    fieldOrder.set(field.path, index);
  });
  const entries = flattenAssetProperties(assetDoc?.properties ?? {})
    .sort((left, right) => {
      const leftPath = normalizeAssetHintPath(left.path);
      const rightPath = normalizeAssetHintPath(right.path);
      const leftTop = leftPath.replace(/\[\]/g, "").split(".")[0];
      const rightTop = rightPath.replace(/\[\]/g, "").split(".")[0];
      const leftOrder = fieldOrder.get(leftPath) ?? fieldOrder.get(leftTop) ?? Number.MAX_SAFE_INTEGER;
      const rightOrder = fieldOrder.get(rightPath) ?? fieldOrder.get(rightTop) ?? Number.MAX_SAFE_INTEGER;
      if (leftOrder !== rightOrder) return leftOrder - rightOrder;
      return left.path.localeCompare(right.path);
    });
  if (!entries.length) return "";
  const visible = entries.slice(0, limit);
  const facts = visible.map((entry) => {
    const hint = assetHintForPath(assetDoc, entry.path);
    const title = [entry.path, hint?.title, hint?.description].filter(Boolean).join(" - ");
    return `<span class="fact" title="${escapeAttr(title)}">${escapeHtml(`${entry.path}: ${truncate(entry.value, truncateAt)}`)}</span>`;
  }).join("");
  if (entries.length === visible.length) return facts;
  const hidden = entries.length - visible.length;
  return `${facts}<span class="fact" title="${hidden} more properties available">+${hidden} more</span>`;
}

function renderOutputFacts(outputs: Record<string, any>, hints: any[] = [], options: { limit?: number; truncateAt?: number } = {}): string {
  const entries = Object.entries(outputs ?? {});
  const limit = options.limit ?? entries.length;
  const truncateAt = options.truncateAt ?? Number.MAX_SAFE_INTEGER;
  const facts = entries.slice(0, limit).map(([key, value]) => {
    const hint = hintForPath(hints, `outputs.${key}`);
    const title = [`outputs.${key}`, hint?.title, hint?.description].filter(Boolean).join(" - ");
    return `<span class="fact" title="${escapeAttr(title)}">${escapeHtml(`${key}: ${truncate(String(value), truncateAt)}`)}</span>`;
  }).join("");
  if (entries.length <= limit) return facts;
  const hidden = entries.length - limit;
  return `${facts}<span class="fact" title="${hidden} more outputs available">+${hidden} more</span>`;
}

function assetCategory(assetType: string): string {
  return assetTemplate(assetType)?.category ?? "Other";
}
function assetTitle(assetType: string): string {
  return assetTemplate(assetType)?.title ?? humanize(assetType);
}
function assetIcon(assetType: string): string {
  return assetTemplate(assetType)?.icon ?? "⬡";
}
function assetAccent(assetType: string): string {
  return ASSET_ACCENTS[assetType] ?? ACCESSIBLE_NODE_COLORS.muted;
}
function categoryAccent(category: string): string {
  const map: Record<string, string> = {
    Compute: ACCESSIBLE_NODE_COLORS.runtime,
    Network: ACCESSIBLE_NODE_COLORS.traffic,
    Config: ACCESSIBLE_NODE_COLORS.config,
    Storage: ACCESSIBLE_NODE_COLORS.storage,
    Operations: ACCESSIBLE_NODE_COLORS.config,
    Other: ACCESSIBLE_NODE_COLORS.muted,
  };
  return map[category] ?? map.Other;
}

function summarizeIntentCategories(assets: any[]): { category: string; count: number }[] {
  const counts = new Map<string, number>();
  assets.forEach((a) => { const c = assetCategory(a.type); counts.set(c, (counts.get(c) ?? 0) + 1); });
  return [...counts.keys()].sort((a, b) => {
    const la = LIBRARY_SECTION_ORDER.indexOf(a), lb = LIBRARY_SECTION_ORDER.indexOf(b);
    if (la === -1 && lb === -1) return a.localeCompare(b);
    if (la === -1) return 1; if (lb === -1) return -1;
    return la - lb;
  }).map((c) => ({ category: c, count: counts.get(c)! }));
}

function groupAssetsByCategory(assets: any[]): { category: string; assets: any[] }[] {
  const grouped = new Map<string, any[]>();
  assets.forEach((a) => {
    const c = assetCategory(a.type);
    if (!grouped.has(c)) grouped.set(c, []);
    grouped.get(c)!.push(a);
  });
  return [...grouped.keys()].sort((a, b) => {
    const la = LIBRARY_SECTION_ORDER.indexOf(a), lb = LIBRARY_SECTION_ORDER.indexOf(b);
    if (la === -1 && lb === -1) return a.localeCompare(b);
    if (la === -1) return 1; if (lb === -1) return -1;
    return la - lb;
  }).map((c) => ({ category: c, assets: grouped.get(c)!.sort((a, b) => a.name.localeCompare(b.name)) }));
}

// ── Wire events ───────────────────────────────────────
function wireEvents(): void {
  document.querySelectorAll<HTMLElement>("[data-tab-target]").forEach((btn) => {
    btn.addEventListener("click", () => activatePanel(btn.dataset.tabTarget!, btn.dataset.openScope as PanelScope | undefined));
  });
  initScanPanel(handleError);
  initRegistryPanel(handleError);
  initUnmanagedPanel(handleError);
  initTrafficPanel(handleError);
  initRunbooksPanel(handleError);
  initSupplyChainPanel(handleError);
  document.getElementById("adoptScanButton")?.addEventListener("click", () => activatePanel("scanPanel"));
  initSetsPanel({
    getOverview: () => state.overview,
    getSelectedPartition: () => state.selectedPartition,
    getSelectedSet: () => state.selectedSet,
    onSelectPartition: (name: string) => {
      state.selectedSet = "";
      activatePanel("overviewPanel");
      selectPartition(name).catch(handleError);
    },
    onOpenSet: (id: string) => {
      state.selectedSet = id;
      if (id) {
        activatePanel("setPanel");
      } else {
        state.selectedPartition = "";
        activatePanel("overviewPanel");
      }
    },
    onOpenConnections: () => activatePanel("registryPanel"),
    onChanged: () => renderPageChrome(),
    onToast: toast,
    onError: handleError,
  });
  document.querySelectorAll<HTMLElement>("[data-adopt-tab]").forEach((btn) => {
    btn.addEventListener("click", () => activatePanel(btn.dataset.adoptTab ?? "unmanagedPanel"));
  });
  document.getElementById("assignmentCard")?.addEventListener("click", (event) => {
    const target = event.target as HTMLElement;
    const copy = target.closest<HTMLElement>("[data-copy]");
    if (copy) {
      const value = copy.dataset.copy ?? "";
      navigator.clipboard?.writeText(value).then(() => toast("Copied to clipboard", "success")).catch(() => toast("Could not copy", "error"));
      return;
    }
    const action = target.closest<HTMLElement>("[data-assignment-action]");
    if (action?.dataset.assignmentAction === "connections") {
      activatePanel("registryPanel");
    }
  });
  document.getElementById("refreshButton")?.addEventListener("click", () => refreshOverview(true).catch(handleError));
  document.getElementById("reconcileButton")?.addEventListener("click", reconcileSelected);
  const startNewPartition = () => {
    activatePanel("builderPanel", "new");
  };
  document.getElementById("overviewCreatePartitionButton")?.addEventListener("click", startNewPartition);
  document.getElementById("appGridSearch")?.addEventListener("input", renderAppGrid);
  document.getElementById("historyFilter")?.addEventListener("input", renderHistory);
  document.getElementById("historyGroupToggle")?.addEventListener("change", renderHistory);
  document.getElementById("historyApply")?.addEventListener("click", () => applyHistoryFilters().catch(handleError));
  document.getElementById("historyReset")?.addEventListener("click", () => resetHistoryFilters().catch(handleError));
  document.getElementById("refreshRolloutsButton")?.addEventListener("click", () => {
    ensureRolloutsLoaded(true).catch(handleError);
    scheduleRolloutsRefresh();
  });
  ["showContainEdges","showJoinEdges","showAssetEdges","showOutputEdges","showSemanticEdges","showUsesEdges","showInfrastructure"].forEach((id) => {
    document.getElementById(id)?.addEventListener("change", renderTopologyPanel);
  });
  document.getElementById("topologyZoomOut")?.addEventListener("click", () => changeTopologyZoom(-0.1));
  document.getElementById("topologyZoomIn")?.addEventListener("click", () => changeTopologyZoom(0.1));
  document.getElementById("topologyResetLayout")?.addEventListener("click", () => {
    state.topology.nodePositions = {};
    renderTopologyPanel();
  });
  document.addEventListener("click", (event) => {
    const target = event.target as HTMLElement;
    const badge = target.closest<HTMLElement>("[data-diagnostic-detail]");
    if (!badge) return;
    event.preventDefault();
    openDiagnosticsModal(
      badge.dataset.diagnosticTitle ?? "Status details",
      badge.dataset.diagnosticDetail ?? "No diagnostic details were provided.",
    );
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape") {
      closeDiagnosticsModal();
    }
  });
  ensureDiagnosticsModal();
  wireRefreshSlider();
}

function wireRefreshSlider(): void {
  const slider = document.getElementById("refreshSlider") as HTMLInputElement | null;
  const label = document.getElementById("refreshIntervalLabel");
  const popover = document.getElementById("refreshPopover");
  const trigger = document.getElementById("syncIndicator");

  if (!slider || !popover || !trigger) return;

  // Init slider position from state.
  const secs = Math.round(state.refreshIntervalMs / 1000);
  slider.value = String(Math.min(REFRESH_MAX_MS / 1000, Math.max(REFRESH_MIN_MS / 1000, secs)));
  if (label) label.textContent = `${slider.value}s`;

  function togglePopover(): void {
    const isOpen = !popover!.classList.contains("hidden");
    if (isOpen) {
      popover!.classList.add("hidden");
    } else {
      popover!.classList.remove("hidden");
    }
  }

  trigger.addEventListener("click", (e: Event) => {
    e.stopPropagation();
    togglePopover();
  });

  slider.addEventListener("input", () => {
    const val = Number(slider.value);
    if (label) label.textContent = `${val}s`;
  });

  slider.addEventListener("change", () => {
    const val = Number(slider.value);
    if (!Number.isFinite(val) || val < 1) return;
    state.refreshIntervalMs = val * 1000;
    try { localStorage.setItem(SAVED_INTERVAL_KEY, String(state.refreshIntervalMs)); } catch { /* ignore */ }
    // Restart the refresh loop with the new interval.
    scheduleNextOverviewRefresh();
  });

  // Close popover on outside click.
  document.addEventListener("click", (e: Event) => {
    if (popover.classList.contains("hidden")) return;
    const target = e.target as HTMLElement;
    if (!popover.contains(target) && target !== trigger) {
      popover.classList.add("hidden");
    }
  });
}

async function reconcileSelected(): Promise<void> {
  const partitionName = state.selectedPartition;
  if (!partitionName) { toast("Select a partition first.", "error"); return; }
  await fetchJSON(`/api/partitions/${encodeURIComponent(partitionName)}/reconcile`, { method: "POST" });
  armFastRefreshBurst();
  toast("Reconciliation requested.", "success");
  await refreshOverview(false);
  await selectPartition(partitionName, false);
}

function changeTopologyZoom(delta: number): void {
  const canvas = document.getElementById("topologyCanvas");
  const prev = clamp(state.topology.zoom, 0.4, 2.5);
  const next = clamp(Math.round((prev + delta) * 100) / 100, 0.4, 2.5);
  if (prev === next) return;
  const cx = canvas ? canvas.scrollLeft + canvas.clientWidth / 2 : 0;
  const cy = canvas ? canvas.scrollTop + canvas.clientHeight / 2 : 0;
  state.topology.zoom = next;
  renderTopologyPanel();
  if (canvas) {
    const ratio = next / prev;
    canvas.scrollLeft = Math.max(0, cx * ratio - canvas.clientWidth / 2);
    canvas.scrollTop = Math.max(0, cy * ratio - canvas.clientHeight / 2);
  }
  updateTopologyZoomControls();
}

function updateTopologyZoomControls(): void {
  const zoom = state.topology.zoom;
  const zoomOutBtn = document.getElementById("topologyZoomOut") as HTMLButtonElement | null;
  const zoomInBtn = document.getElementById("topologyZoomIn") as HTMLButtonElement | null;
  const zoomVal = document.getElementById("topologyZoomValue");
  if (zoomVal) zoomVal.textContent = `${Math.round(zoom * 100)}%`;
  if (zoomOutBtn) zoomOutBtn.disabled = zoom <= 0.4;
  if (zoomInBtn) zoomInBtn.disabled = zoom >= 2.5;
}

function clamp(v: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, v));
}

function handleError(error: any): void {
  toast(error?.message ?? "Unexpected error", "error");
}

// Load catalog on init
async function loadCatalog(): Promise<void> {
  try { state.catalog = await fetchJSON("/api/catalog"); } catch { /* optional */ }
}
loadCatalog();

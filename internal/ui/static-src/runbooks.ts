import { escapeAttr, escapeHtml, fetchJSON, formatDateTime, humanize, toast } from "./utils";

interface RunbookParameter {
  name: string;
  type?: string;
  required?: boolean;
  default?: string;
  values?: string[];
}

interface Runbook {
  version: number;
  id: string;
  name: string;
  description?: string;
  tenant?: string;
  partition?: string;
  parameters?: RunbookParameter[];
  steps: Array<{ id: string; action: string; retry?: number }>;
}

interface RunStepResult {
  stepId: string;
  state: string;
  output?: string;
  error?: string;
  attempts?: number;
}

interface Run {
  version: number;
  id: string;
  runbookId: string;
  tenant?: string;
  partition?: string;
  state: string;
  currentStep: number;
  parameters?: Record<string, string>;
  results?: RunStepResult[];
  approvedBy?: string;
  cancelledBy?: string;
  createdAt: string;
  updatedAt: string;
}

interface RunbooksResponse {
  generatedAt: string;
  runbooks: Runbook[];
  runs: Run[];
}

let library: RunbooksResponse | null = null;
let selectedRunbookID = "";
let filter = "";
let loading = false;
let errorHandler: (error: any) => void = () => {};
let timer: number | null = null;
const expandedRuns = new Set<string>();

export function initRunbooksPanel(onError: (error: any) => void): void {
  errorHandler = onError;
  document.getElementById("runbooksRefresh")?.addEventListener("click", () => {
    load(true).catch(errorHandler);
  });
  document.getElementById("runbookSearch")?.addEventListener("input", (event) => {
    filter = (event.target as HTMLInputElement).value.trim().toLowerCase();
    render();
  });
  document.getElementById("runbookList")?.addEventListener("click", (event) => {
    const button = (event.target as HTMLElement).closest<HTMLElement>("[data-runbook-select]");
    if (!button) return;
    selectedRunbookID = button.dataset.runbookSelect ?? "";
    render();
  });
  document.getElementById("runbookDetail")?.addEventListener("submit", (event) => {
    event.preventDefault();
    runSelected().catch(errorHandler);
  });
  document.getElementById("runbookRuns")?.addEventListener("click", (event) => {
    const approve = (event.target as HTMLElement).closest<HTMLElement>("[data-runbook-approve]");
    if (approve) {
      approveRun(approve.dataset.runbookApprove ?? "").catch(errorHandler);
      return;
    }
    const deny = (event.target as HTMLElement).closest<HTMLElement>("[data-runbook-deny]");
    if (deny) {
      stopRun(deny.dataset.runbookDeny ?? "", "deny").catch(errorHandler);
      return;
    }
    const cancel = (event.target as HTMLElement).closest<HTMLElement>("[data-runbook-cancel]");
    if (cancel) {
      stopRun(cancel.dataset.runbookCancel ?? "", "cancel").catch(errorHandler);
      return;
    }
    const toggle = (event.target as HTMLElement).closest<HTMLElement>("[data-runbook-expand]");
    if (!toggle) return;
    const runID = toggle.dataset.runbookExpand ?? "";
    if (expandedRuns.has(runID)) expandedRuns.delete(runID);
    else expandedRuns.add(runID);
    renderRuns();
  });
  if (timer === null) {
    timer = window.setInterval(() => {
      const panel = document.getElementById("runbooksPanel");
      if (panel && !panel.classList.contains("hidden") && !loading) {
        load(false).catch(() => undefined);
      }
    }, 15000);
  }
}

export async function renderRunbooksPanel(force = false): Promise<void> {
  const panel = document.getElementById("runbooksPanel");
  if (!panel || panel.classList.contains("hidden")) return;
  if (!library || force) {
    await load(force);
    return;
  }
  render();
}

async function load(force: boolean): Promise<void> {
  if (loading) return;
  loading = true;
  try {
    const data = (await fetchJSON("/api/runbooks")) as RunbooksResponse;
    library = data;
    if (!selectedRunbookID || !data.runbooks.some((rb) => rb.id === selectedRunbookID)) {
      selectedRunbookID = data.runbooks[0]?.id ?? "";
    }
    render();
  } catch (error) {
    if (force) toast(`Unable to load runbooks: ${(error as Error).message}`, "error");
    throw error;
  } finally {
    loading = false;
  }
}

function render(): void {
  if (!library) return;
  renderList();
  renderDetail();
  renderRuns();
  const summary = document.getElementById("runbooksSummary");
  if (summary) {
    const awaiting = library.runs.filter((run) => run.state === "awaiting_approval").length;
    summary.textContent = `${library.runbooks.length} runbooks · ${library.runs.length} recent runs${awaiting ? ` · ${awaiting} awaiting approval` : ""}`;
  }
}

function renderList(): void {
  const list = document.getElementById("runbookList");
  if (!list || !library) return;
  const runbooks = library.runbooks.filter((rb) => {
    if (!filter) return true;
    return `${rb.id} ${rb.name} ${rb.partition ?? ""}`.toLowerCase().includes(filter);
  });
  if (runbooks.length === 0) {
    list.innerHTML = `<p class="muted text-[13px] px-1 py-2">No runbooks${filter ? " match the search" : " yet"}. Add YAML under <code>/.runbooks/</code>.</p>`;
    return;
  }
  list.innerHTML = runbooks.map((rb) => {
    const active = rb.id === selectedRunbookID;
    const partition = rb.partition ? `<span class="pill">${escapeHtml(rb.partition)}</span>` : `<span class="pill">all partitions</span>`;
    const runs = library!.runs.filter((run) => run.runbookId === rb.id).length;
    return `
      <button type="button" data-runbook-select="${escapeAttr(rb.id)}"
        class="w-full text-left rounded-md border px-3 py-2 transition ${active ? "border-primary bg-primary/5" : "border-border hover:border-primary/60"}">
        <div class="flex items-center justify-between gap-2">
          <span class="font-semibold text-text-primary text-[13px]">${escapeHtml(rb.name)}</span>
          <span class="text-[11px] text-text-muted">${rb.steps.length} steps</span>
        </div>
        <div class="flex items-center gap-1.5 mt-1.5 flex-wrap">
          ${partition}
          <span class="pill">${runs} runs</span>
        </div>
        ${rb.description ? `<p class="text-[11.5px] text-text-secondary mt-1.5">${escapeHtml(rb.description)}</p>` : ""}
      </button>`;
  }).join("");
}

function renderDetail(): void {
  const detail = document.getElementById("runbookDetail");
  if (!detail || !library) return;
  const rb = library.runbooks.find((item) => item.id === selectedRunbookID);
  if (!rb) {
    detail.innerHTML = `<p class="muted text-[13px]">Select a runbook.</p>`;
    return;
  }
  const params = rb.parameters ?? [];
  const fields = params.length === 0
    ? `<p class="muted text-[12.5px]">This runbook has no parameters.</p>`
    : params.map((param) => {
      const required = param.required ? `<span class="text-critical"> *</span>` : "";
      const value = param.default ?? "";
      if (param.type === "enum") {
        const options = (param.values ?? []).map((v) => `<option value="${escapeAttr(v)}"${v === value ? " selected" : ""}>${escapeHtml(v)}</option>`).join("");
        return `<label class="grid gap-1 text-[12px] text-text-secondary">${escapeHtml(param.name)}${required}
          <select class="search-input" data-runbook-param="${escapeAttr(param.name)}">${options}</select></label>`;
      }
      if (param.type === "bool") {
        return `<label class="grid gap-1 text-[12px] text-text-secondary">${escapeHtml(param.name)}${required}
          <select class="search-input" data-runbook-param="${escapeAttr(param.name)}">
            <option value="false"${value === "false" ? " selected" : ""}>false</option>
            <option value="true"${value === "true" ? " selected" : ""}>true</option>
          </select></label>`;
      }
      return `<label class="grid gap-1 text-[12px] text-text-secondary">${escapeHtml(param.name)}${required}
        <input class="search-input" data-runbook-param="${escapeAttr(param.name)}" value="${escapeAttr(value)}"
          ${param.type === "int" ? 'inputmode="numeric"' : ""} placeholder="${escapeAttr(param.name)}"></label>`;
    }).join("");
  const steps = rb.steps.map((step, index) => `
    <li class="flex items-center gap-2 text-[12px]">
      <span class="text-text-muted w-5 text-right">${index + 1}</span>
      <span class="font-mono text-text-secondary">${escapeHtml(step.action)}</span>
      <span class="text-text-muted">${escapeHtml(step.id)}</span>
    </li>`).join("");
  detail.innerHTML = `
    <div class="flex items-start justify-between gap-3">
      <div>
        <h3 class="text-[15px] font-semibold text-text-primary">${escapeHtml(rb.name)}</h3>
        <p class="text-[12px] text-text-muted font-mono">${escapeHtml(rb.id)}</p>
      </div>
      <span class="pill">${rb.partition ? escapeHtml(rb.partition) : "global"}</span>
    </div>
    ${rb.description ? `<p class="text-[12.5px] text-text-secondary mt-2">${escapeHtml(rb.description)}</p>` : ""}
    <details class="mt-3">
      <summary class="text-[12px] text-text-secondary cursor-pointer">Steps (${rb.steps.length})</summary>
      <ol class="mt-2 grid gap-1">${steps}</ol>
    </details>
    <form id="runbookRunForm" class="grid gap-3 mt-4">
      ${fields}
      <button class="btn-primary justify-self-start" type="submit">Run</button>
    </form>`;
}

function renderRuns(): void {
  const container = document.getElementById("runbookRuns");
  if (!container || !library) return;
  const runs = library.runs.filter((run) => !filter || `${run.id} ${run.runbookId} ${run.state}`.toLowerCase().includes(filter));
  if (runs.length === 0) {
    container.innerHTML = `<p class="muted text-[13px] px-1 py-2">No runs recorded yet.</p>`;
    return;
  }
  container.innerHTML = `<div class="divide-y divide-border">${runs.map((run) => {
    const expanded = expandedRuns.has(run.id);
    const approve = run.state === "awaiting_approval"
      ? `<button class="btn-ghost" type="button" data-runbook-approve="${escapeAttr(run.id)}">Approve</button>
         <button class="btn-ghost" type="button" data-runbook-deny="${escapeAttr(run.id)}">Deny</button>`
      : "";
    const cancel = ["queued", "running", "awaiting_approval"].includes(run.state)
      ? `<button class="btn-ghost" type="button" data-runbook-cancel="${escapeAttr(run.id)}">Cancel</button>`
      : "";
    return `<div class="py-2">
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <button type="button" data-runbook-expand="${escapeAttr(run.id)}"
          class="font-mono text-[11.5px] text-text-secondary hover:text-text-primary" aria-expanded="${expanded}">
          ${expanded ? "▾" : "▸"} ${escapeHtml(run.id)}
        </button>
        <span class="text-text-primary">${escapeHtml(run.runbookId)}</span>
        ${run.partition ? `<span class="pill">${escapeHtml(run.partition)}</span>` : ""}
        ${stateBadge(run.state)}
        <span class="text-[11.5px] text-text-muted">${escapeHtml(formatDateTime(run.createdAt))}</span>
        ${run.approvedBy ? `<span class="text-[11.5px] text-text-muted">approved by ${escapeHtml(run.approvedBy)}</span>` : ""}
        <span class="ml-auto flex items-center gap-1.5">${approve}${cancel}</span>
      </div>
      ${expanded ? renderStepTimeline(run) : ""}
    </div>`;
  }).join("")}</div>`;
}

function renderStepTimeline(run: Run): string {
  const results = run.results ?? [];
  if (results.length === 0) {
    return `<p class="text-[11.5px] text-text-muted mt-2 ml-5">No steps have run yet.</p>`;
  }
  return `<ol class="mt-2 ml-5 grid gap-1.5">${results.map((result) => `
    <li class="flex items-start gap-2 text-[11.5px]">
      <span class="mt-1 inline-block w-1.5 h-1.5 rounded-full ${result.state === "succeeded" ? "bg-healthy" : result.state === "failed" ? "bg-critical" : "bg-warning"}"></span>
      <span class="font-mono text-text-secondary min-w-[90px]">${escapeHtml(result.stepId)}</span>
      <span class="text-text-muted">${escapeHtml(result.state)}${result.attempts && result.attempts > 1 ? ` · ${result.attempts} attempts` : ""}</span>
      ${result.output ? `<span class="text-text-secondary">${escapeHtml(result.output)}</span>` : ""}
      ${result.error ? `<span class="text-critical">${escapeHtml(result.error)}</span>` : ""}
    </li>`).join("")}</ol>
    ${run.parameters && Object.keys(run.parameters).length ? `<div class="mt-2 ml-5 text-[11px] text-text-muted">parameters: ${Object.entries(run.parameters).map(([key, value]) => `${escapeHtml(key)}=${escapeHtml(value)}`).join(" · ")}</div>` : ""}`;
}

function stateBadge(state: string): string {
  const cls = state === "succeeded" ? "badge-healthy"
    : state === "failed" || state === "timed_out" ? "badge-failing"
      : state === "awaiting_approval" ? "badge-attention"
        : state === "cancelled" ? "badge-neutral"
          : "badge-pending";
  return `<span class="badge ${cls}">${escapeHtml(humanize(state))}</span>`;
}

async function runSelected(): Promise<void> {
  const rb = library?.runbooks.find((item) => item.id === selectedRunbookID);
  if (!rb) return;
  const parameters: Record<string, string> = {};
  document.querySelectorAll<HTMLInputElement | HTMLSelectElement>("[data-runbook-param]").forEach((input) => {
    parameters[input.dataset.runbookParam ?? ""] = input.value;
  });
  const request = await fetchJSON(`/api/runbooks/${encodeURIComponent(rb.id)}/run`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ parameters }),
  });
  toast(`Queued ${request.runId}`, "success");
  await load(true);
}

async function stopRun(runID: string, action: "deny" | "cancel"): Promise<void> {
  if (!runID) return;
  await fetchJSON(`/api/runbooks/runs/${encodeURIComponent(runID)}/${action}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  toast(`Run ${runID} ${action === "deny" ? "denied" : "cancelled"}`, "success");
  await load(true);
}

async function approveRun(runID: string): Promise<void> {
  if (!runID) return;
  await fetchJSON(`/api/runbooks/runs/${encodeURIComponent(runID)}/approve`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  toast(`Approval queued for ${runID}`, "success");
  await load(true);
}

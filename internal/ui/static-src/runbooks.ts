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
    const button = (event.target as HTMLElement).closest<HTMLElement>("[data-runbook-approve]");
    if (!button) return;
    approveRun(button.dataset.runbookApprove ?? "").catch(errorHandler);
  });
  if (timer === null) {
    timer = window.setInterval(() => {
      const panel = document.getElementById("runbooksPanel");
      if (panel && !panel.classList.contains("hidden") && !loading) {
        load(false).catch(() => undefined);
      }
    }, 5000);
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
    list.innerHTML = `<p class="muted text-[13px] px-1 py-2">No runbooks${filter ? " match the search" : " yet"}. Add YAML under <code>/.pipelines/runbooks/</code>.</p>`;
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
  const table = document.getElementById("runbookRuns");
  if (!table || !library) return;
  const runs = library.runs.filter((run) => !filter || `${run.id} ${run.runbookId} ${run.state}`.toLowerCase().includes(filter));
  if (runs.length === 0) {
    table.innerHTML = `<p class="muted text-[13px] px-1 py-2">No runs recorded yet.</p>`;
    return;
  }
  table.innerHTML = `
    <table class="w-full text-[12.5px]">
      <thead><tr class="text-left text-text-muted text-[11px] uppercase tracking-wide">
        <th class="py-1.5 pr-3">Run</th><th class="py-1.5 pr-3">Runbook</th><th class="py-1.5 pr-3">State</th>
        <th class="py-1.5 pr-3">Started</th><th class="py-1.5 pr-3">Approved by</th><th class="py-1.5"></th>
      </tr></thead>
      <tbody>${runs.map((run) => {
        const approve = run.state === "awaiting_approval"
          ? `<button class="btn-ghost" type="button" data-runbook-approve="${escapeAttr(run.id)}">Approve</button>`
          : "";
        return `<tr class="border-t border-border align-top">
          <td class="py-2 pr-3 font-mono text-[11.5px] text-text-secondary">${escapeHtml(run.id)}</td>
          <td class="py-2 pr-3">${escapeHtml(run.runbookId)}${run.partition ? `<div class="text-[11px] text-text-muted">${escapeHtml(run.partition)}</div>` : ""}</td>
          <td class="py-2 pr-3">${stateBadge(run.state)}</td>
          <td class="py-2 pr-3 text-text-secondary">${escapeHtml(formatDateTime(run.createdAt))}</td>
          <td class="py-2 pr-3 text-text-secondary">${escapeHtml(run.approvedBy || "—")}</td>
          <td class="py-2 text-right">${approve}</td>
        </tr>`;
      }).join("")}</tbody>
    </table>`;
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

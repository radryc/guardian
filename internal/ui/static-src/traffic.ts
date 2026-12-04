import { fetchJSON, escapeHtml, formatDateTime, humanize, toast, truncate } from "./utils";

interface Listener {
  name?: string;
  protocol?: string;
  port?: number;
  tls?: boolean;
}

interface Backend {
  target: string;
  state?: string;
}

interface TrafficRecord {
  id: string;
  provider: string;
  kind: string;
  source: string;
  scope?: string;
  location?: string;
  name: string;
  status: string;
  detail?: string;
  endpoint?: string;
  listeners?: Listener[];
  backends?: Backend[];
  partition?: string;
  intent?: string;
  asset?: string;
  links?: Record<string, string>;
  updatedAt?: string;
  evidence?: string;
}

interface SourceStatus {
  source: string;
  ok: boolean;
  count: number;
  error?: string;
}

interface TrafficInventory {
  generatedAt: string;
  records: TrafficRecord[];
  sources: SourceStatus[];
  errors?: string[];
}

let errorHandler: (error: any) => void = () => undefined;
let inventory: TrafficInventory | null = null;
let loading = false;

export function initTrafficPanel(onError: (error: any) => void): void {
  errorHandler = onError;
  document.getElementById("trafficRefresh")?.addEventListener("click", () => {
    load(true).catch(errorHandler);
  });
  document.getElementById("trafficProviderFilter")?.addEventListener("change", () => {
    load(true).catch(errorHandler);
  });
  document.getElementById("trafficSourceFilter")?.addEventListener("change", () => {
    load(true).catch(errorHandler);
  });
  document.getElementById("trafficSearch")?.addEventListener("input", () => render());
  document.getElementById("trafficTable")?.addEventListener("click", (event) => {
    const target = (event.target as HTMLElement).closest<HTMLElement>("[data-traffic-action]");
    if (!target) return;
    const port = Number.parseInt(target.dataset.trafficPort ?? "", 10);
    runAction(target.dataset.trafficAction ?? "", port).catch(errorHandler);
  });
}

export async function renderTrafficPanel(force = false): Promise<void> {
  const panel = document.getElementById("trafficPanel");
  if (!panel || panel.classList.contains("hidden")) return;
  if (!inventory || force) {
    await load(false);
    return;
  }
  render();
}

async function load(force: boolean): Promise<void> {
  if (loading) return;
  loading = true;
  if (force || !inventory) {
    setTableHtml(`<div class="s-empty">Loading load balancers…</div>`);
  }
  const params = new URLSearchParams();
  const provider = selectValue("trafficProviderFilter");
  const source = selectValue("trafficSourceFilter");
  if (provider) params.set("provider", provider);
  if (source) params.set("source", source);
  try {
    inventory = await fetchJSON(`/api/traffic/loadbalancers${params.toString() ? `?${params}` : ""}`);
    render();
  } catch (error) {
    setTableHtml(`<div class="s-empty">Failed to load load balancers: ${escapeHtml(String(error))}</div>`);
    errorHandler(error);
  } finally {
    loading = false;
  }
}

function render(): void {
  if (!inventory) return;
  const query = inputValue("trafficSearch").toLowerCase();
  const records = inventory.records.filter((record) => {
    if (!query) return true;
    return [record.name, record.provider, record.scope, record.location, record.endpoint, record.partition, record.intent, record.asset]
      .filter(Boolean)
      .join(" ")
      .toLowerCase()
      .includes(query);
  });

  const summary = document.getElementById("trafficSummary");
  if (summary) {
    const sources = (inventory.sources ?? [])
      .filter((source) => source.count > 0)
      .map((source) => `${source.source} ${source.count}`)
      .join(" · ");
    summary.textContent = `${records.length} of ${inventory.records.length} load balancers${sources ? ` · ${sources}` : ""}`;
  }

  const warnings = [...(inventory.errors ?? [])].filter(Boolean);
  const warningHtml = warnings.length
    ? `<div class="rounded border border-warning/40 bg-warning/[0.06] px-3 py-2 mb-3 text-[12px] text-warning">${warnings.map(escapeHtml).join("<br>")}</div>`
    : "";

  if (!records.length) {
    setTableHtml(`${warningHtml}<div class="s-empty">No load balancers matched.</div>`);
    return;
  }

  const rows = records.map((record) => {
    const endpoint = record.endpoint
      ? `<span class="font-mono text-[11px]" title="${escapeHtml(record.endpoint)}">${escapeHtml(truncate(record.endpoint, 64))}</span>`
      : `<span class="text-text-muted">—</span>`;
    const listeners = (record.listeners ?? []).length
      ? record.listeners!
          .map((listener) => {
            const protocol = listener.protocol || "tcp";
            const port = listener.port ? `:${listener.port}` : "";
            return `${escapeHtml(protocol)}${port}${listener.tls ? " tls" : ""}`;
          })
          .join(", ")
      : `<span class="text-text-muted">—</span>`;
    const backends = (record.backends ?? []).length
      ? `<span title="${escapeHtml(record.backends!.map((backend) => backend.target).join(", "))}">${record.backends!.length} target${record.backends!.length === 1 ? "" : "s"}</span>`
      : `<span class="text-text-muted">—</span>`;
    const owner = record.partition
      ? `<span class="font-mono text-[11px]">${escapeHtml(record.partition)}${record.intent ? ` / ${escapeHtml(record.intent)}` : ""}${record.asset ? ` / ${escapeHtml(record.asset)}` : ""}</span>`
      : `<span class="text-text-muted">lb-edge</span>`;
    const detail = record.detail
      ? `<div class="text-[11px] text-text-muted mt-0.5">${escapeHtml(truncate(record.detail, 110))}</div>`
      : "";
    const name = record.links?.guardian
      ? `<a href="${escapeHtml(record.links.guardian)}" class="text-text-primary no-underline hover:underline">${escapeHtml(record.name)}</a>`
      : escapeHtml(record.name);
    const updated = record.updatedAt ? formatDateTime(record.updatedAt) : "—";
    const port = record.listeners?.[0]?.port ?? 0;
    const drained = record.status.toLowerCase() === "drained" || (record.detail ?? "").toLowerCase().includes("operator-drained");
    const actionCell = record.provider === "lb-edge" && port > 0
      ? `<button class="btn-ghost text-[11px] px-2 py-0.5" type="button" data-traffic-action="${drained ? "restore" : "drain"}" data-traffic-port="${port}">${drained ? "Restore" : "Drain"}</button>`
      : `<span class="text-text-muted">—</span>`;
    return `<tr>
      <td><span class="s-badge">${escapeHtml(record.provider)}</span></td>
      <td><strong>${name}</strong>${detail}</td>
      <td class="text-[12px]">${escapeHtml(humanize(record.kind))}</td>
      <td><span class="s-status ${statusClass(record.status)}">${escapeHtml(record.status || "Unknown")}</span></td>
      <td class="text-[12px]">${escapeHtml(humanize(record.source))}</td>
      <td>${endpoint}</td>
      <td class="text-[12px]">${listeners}</td>
      <td class="text-[12px]">${backends}</td>
      <td>${owner}</td>
      <td class="text-[12px] whitespace-nowrap">${updated}</td>
      <td>${actionCell}</td>
    </tr>`;
  });

  setTableHtml(`${warningHtml}<div class="s-table-wrap"><table class="s-table">
    <thead><tr>
      <th>Provider</th><th>Name</th><th>Kind</th><th>Status</th><th>Source</th><th>Endpoint</th><th>Listeners</th><th>Backends</th><th>Owner</th><th>Updated</th><th>Actions</th>
    </tr></thead>
    <tbody>${rows.join("")}</tbody>
  </table></div>`);
}

async function runAction(action: string, port: number): Promise<void> {
  if (!Number.isFinite(port) || port <= 0) return;
  let reason = "";
  if (action === "drain") {
    const entered = window.prompt(`Reason for draining port ${port} (optional):`, "maintenance");
    if (entered === null) return;
    reason = entered;
  }
  const response = await fetchJSON("/api/traffic/actions", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ provider: "lb-edge", action, port, reason }),
  });
  const status = response?.result?.status ?? "ok";
  toast(`lb-edge ${action} on port ${port}: ${status}`, "success");
  await load(true);
}

function statusClass(status: string): string {
  switch (status.toLowerCase()) {
    case "healthy":
    case "insync":
    case "in sync":
      return "s-status-healthy";
    case "drifted":
    case "failing":
      return "s-status-critical";
    case "degraded":
    case "progressing":
      return "s-status-warning";
    case "pending":
    case "registered":
      return "s-status-pending";
    default:
      return "s-status-unknown";
  }
}

function setTableHtml(html: string): void {
  const container = document.getElementById("trafficTable");
  if (container) container.innerHTML = html;
}

function selectValue(id: string): string {
  const element = document.getElementById(id) as HTMLSelectElement | null;
  return element?.value.trim() ?? "";
}

function inputValue(id: string): string {
  const element = document.getElementById(id) as HTMLInputElement | null;
  return element?.value.trim() ?? "";
}

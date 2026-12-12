import { escapeHtml, fetchJSON, formatDateTime, humanize, toast } from "./utils";

interface SupplyChainWaiver {
  cve: string;
  reason: string;
  expires?: string;
  approvedBy: string;
}

interface SupplyChainPolicy {
  version: number;
  mode: string;
  require: { sbom?: boolean; signature?: boolean; provenance?: boolean };
  vulnerabilities: { maxSeverity?: string; ignoreUnfixed?: boolean; allow?: SupplyChainWaiver[] };
  secrets?: { blockOnFind?: boolean };
}

interface SupplyChainVulnerability {
  id: string;
  severity: string;
  package: string;
  installedVersion?: string;
  fixedVersion?: string;
}

interface SupplyChainAttestation {
  version: number;
  tenant: string;
  repo: string;
  digest: string;
  sbom?: { digest?: string; format?: string };
  scan?: { imageDigest?: string; vulnerabilities?: SupplyChainVulnerability[] };
  signature?: string;
  provenance?: string;
  decision?: { mode?: string; result?: string; reasons?: string[]; blocked?: string[]; waived?: string[] };
  createdAt?: string;
}

let policy: SupplyChainPolicy | null = null;
let attestation: SupplyChainAttestation | null = null;
let attestationError = "";
let loading = false;
let errorHandler: (error: any) => void = () => {};

export function initSupplyChainPanel(onError: (error: any) => void): void {
  errorHandler = onError;
  document.getElementById("supplyChainRefresh")?.addEventListener("click", () => {
    loadPolicy(true).catch(errorHandler);
  });
  document.getElementById("supplyChainLookup")?.addEventListener("submit", (event) => {
    event.preventDefault();
    lookup().catch(errorHandler);
  });
  document.getElementById("supplyChainWaiverForm")?.addEventListener("submit", (event) => {
    event.preventDefault();
    addWaiver().catch(errorHandler);
  });
}

export async function renderSupplyChainPanel(force = false): Promise<void> {
  const panel = document.getElementById("supplyChainPanel");
  if (!panel || panel.classList.contains("hidden")) return;
  if (!policy || force) {
    await loadPolicy(force);
    return;
  }
  render();
}

async function loadPolicy(force: boolean): Promise<void> {
  if (loading) return;
  loading = true;
  try {
    policy = (await fetchJSON("/api/supplychain/policy")) as SupplyChainPolicy;
    render();
  } catch (error) {
    if (force) toast(`Unable to load supply-chain policy: ${(error as Error).message}`, "error");
    throw error;
  } finally {
    loading = false;
  }
}

async function lookup(): Promise<void> {
  const tenant = (document.getElementById("supplyChainTenant") as HTMLInputElement | null)?.value.trim() || "default";
  const repo = (document.getElementById("supplyChainRepo") as HTMLInputElement | null)?.value.trim() || "";
  const digest = (document.getElementById("supplyChainDigest") as HTMLInputElement | null)?.value.trim() || "";
  attestation = null;
  attestationError = "";
  if (!repo || !digest) {
    attestationError = "Repository and digest are required.";
    renderAttestation();
    return;
  }
  try {
    attestation = (await fetchJSON(
      `/api/supplychain/attestations?tenant=${encodeURIComponent(tenant)}&repo=${encodeURIComponent(repo)}&digest=${encodeURIComponent(digest)}`
    )) as SupplyChainAttestation;
  } catch (error) {
    attestationError = (error as Error).message;
  }
  renderAttestation();
}

async function addWaiver(): Promise<void> {
  const value = (id: string) => (document.getElementById(id) as HTMLInputElement | null)?.value.trim() || "";
  const waiver = {
    cve: value("supplyChainWaiverCve"),
    reason: value("supplyChainWaiverReason"),
    expires: value("supplyChainWaiverExpires"),
    approvedBy: value("supplyChainWaiverApprover"),
  };
  if (!waiver.cve || !waiver.reason || !waiver.approvedBy) {
    toast("CVE, reason, and approver are required", "error");
    return;
  }
  await fetchJSON("/api/supplychain/waivers", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(waiver),
  });
  toast(`Waiver ${waiver.cve} saved`, "success");
  await loadPolicy(true);
}

function render(): void {
  renderPolicy();
  renderAttestation();
}

function renderPolicy(): void {
  const summary = document.getElementById("supplyChainPolicySummary");
  const waivers = document.getElementById("supplyChainWaivers");
  if (!policy) {
    if (summary) summary.textContent = "Loading policy…";
    return;
  }
  const modeClass = policy.mode === "enforce" ? "badge-failing" : policy.mode === "warn" ? "badge-attention" : "badge-neutral";
  const require = policy.require ?? {};
  if (summary) {
    summary.innerHTML = `
      <div class="flex flex-wrap items-center gap-2">
        <span class="badge ${modeClass}">${escapeHtml(humanize(policy.mode || "report"))}</span>
        <span class="pill">max severity ${escapeHtml(policy.vulnerabilities?.maxSeverity || "high")}</span>
        <span class="pill">SBOM ${require.sbom ? "required" : "optional"}</span>
        <span class="pill">signature ${require.signature ? "required" : "optional"}</span>
        <span class="pill">provenance ${require.provenance ? "required" : "optional"}</span>
        ${policy.secrets?.blockOnFind ? `<span class="pill">secrets block</span>` : ""}
      </div>`;
  }
  if (!waivers) return;
  const list = policy.vulnerabilities?.allow ?? [];
  if (list.length === 0) {
    waivers.innerHTML = `<p class="muted text-[12.5px]">No active waivers.</p>`;
    return;
  }
  waivers.innerHTML = `<table class="w-full text-[12px]">
    <thead><tr class="text-left text-text-muted text-[10px] uppercase tracking-wide">
      <th class="py-1 pr-3">CVE</th><th class="py-1 pr-3">Expires</th><th class="py-1 pr-3">Approved by</th><th class="py-1">Reason</th>
    </tr></thead>
    <tbody>${list.map((waiver) => `<tr class="border-t border-border">
      <td class="py-1.5 pr-3 font-mono text-text-secondary">${escapeHtml(waiver.cve)}</td>
      <td class="py-1.5 pr-3">${escapeHtml(waiver.expires || "never")}</td>
      <td class="py-1.5 pr-3">${escapeHtml(waiver.approvedBy)}</td>
      <td class="py-1.5 text-text-secondary">${escapeHtml(waiver.reason)}</td>
    </tr>`).join("")}</tbody></table>`;
}

function renderAttestation(): void {
  const target = document.getElementById("supplyChainAttestation");
  if (!target) return;
  if (attestationError) {
    target.innerHTML = `<p class="text-[12.5px] text-critical">${escapeHtml(attestationError)}</p>`;
    return;
  }
  if (!attestation) {
    target.innerHTML = `<p class="muted text-[12.5px]">Enter a tenant, repository, and digest to inspect the attestation.</p>`;
    return;
  }
  const decision = attestation.decision ?? {};
  const resultClass = decision.result === "block" ? "badge-failing" : decision.result === "warn" ? "badge-attention" : "badge-healthy";
  const vulns = attestation.scan?.vulnerabilities ?? [];
  target.innerHTML = `
    <div class="space-y-2">
      <div class="flex flex-wrap items-center gap-2">
        <span class="badge ${resultClass}">${escapeHtml(decision.result || "unknown")}</span>
        <span class="pill">${escapeHtml(attestation.tenant)}</span>
        <span class="pill font-mono">${escapeHtml(attestation.digest)}</span>
      </div>
      <dl class="grid grid-cols-2 gap-x-3 gap-y-1 text-[12px]">
        <dt class="text-text-muted">Repository</dt><dd class="font-mono text-text-secondary">${escapeHtml(attestation.repo)}</dd>
        <dt class="text-text-muted">Signature</dt><dd class="text-text-secondary">${escapeHtml(attestation.signature || "none")}</dd>
        <dt class="text-text-muted">SBOM</dt><dd class="text-text-secondary">${escapeHtml(attestation.sbom?.format || "missing")}</dd>
        <dt class="text-text-muted">Created</dt><dd class="text-text-secondary">${escapeHtml(formatDateTime(attestation.createdAt))}</dd>
      </dl>
      ${decision.reasons?.length ? `<div class="text-[12px] text-warning">${escapeHtml(decision.reasons.join("; "))}</div>` : ""}
      <div>
        <div class="text-[11px] font-semibold uppercase tracking-wide text-text-muted mb-1">Vulnerabilities (${vulns.length})</div>
        ${vulns.length === 0 ? `<p class="muted text-[12px]">No findings recorded.</p>` : `<div class="max-h-48 overflow-y-auto"><table class="w-full text-[11.5px]">
          <thead><tr class="text-left text-text-muted text-[10px] uppercase tracking-wide">
            <th class="py-1 pr-2">CVE</th><th class="py-1 pr-2">Severity</th><th class="py-1 pr-2">Package</th><th class="py-1">Fixed</th>
          </tr></thead>
          <tbody>${vulns.map((vuln) => `<tr class="border-t border-border">
            <td class="py-1 pr-2 font-mono">${escapeHtml(vuln.id)}</td>
            <td class="py-1 pr-2">${escapeHtml(vuln.severity)}</td>
            <td class="py-1 pr-2">${escapeHtml(vuln.package)}</td>
            <td class="py-1">${escapeHtml(vuln.fixedVersion || "—")}</td>
          </tr>`).join("")}</tbody></table></div>`}
      </div>
    </div>`;
}

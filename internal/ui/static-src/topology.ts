import { escapeHtml, escapeAttr, truncate } from "./utils";

export interface TopologyOptions {
  canvas: HTMLElement;
  topology: any;
  zoom: number;
  savedPositions: Record<string, { x: number; y: number }>;
  selectedNodeId: string;
  filters: Record<string, boolean>;
  showInfrastructure: boolean;
  onSelectNode: (nodeId: string, positions: Record<string, { x: number; y: number }>) => void;
  onDragNode:   (nodeId: string, positions: Record<string, { x: number; y: number }>) => void;
}

// ── Visual constants ──────────────────────────────────
const NODE_COLORS = {
  partition: "#F0E442",
  intent:    "#CC79A7",
  runtime:   "#0072B2",
  config:    "#009E73",
  storage:   "#56B4E9",
  traffic:   "#D55E00",
  muted:     "#8B949E",
};

const STATUS_FILL: Record<string, string> = {
  healthy:          "#00C369",
  attention:        "#FCB519",
  failing:          "#EE5F54",
  pending:          "#00ADE4",
  drifted:          "#FCB519",
  "drifted-locked": "#F5A623",
  neutral:          "#566778",
};

// ── Node sizing (matches old app.ts) ─────────────────
function nw(node: any): number {
  if (node.kind === "partition") return 200;
  if (node.kind === "intent")   return 230;
  return 220;
}
function nh(node: any): number {
  return node.kind === "partition" ? 76 : 72;
}
function resourceFamily(node: any): string {
  const provider = String(node.meta?.provider ?? "");
  const resourceType = String(node.meta?.resourceType ?? node.meta?.cfnType ?? "");
  if (provider === "gcp") {
    if (resourceType.startsWith("run.googleapis.com/")) return "runtime";
    if (resourceType.startsWith("storage.googleapis.com/") || resourceType.startsWith("file.googleapis.com/")) return "storage";
    if (resourceType.startsWith("secretmanager.googleapis.com/")) return "config";
    if (resourceType.startsWith("sqladmin.googleapis.com/")) return "traffic";
    if (resourceType.startsWith("logging.googleapis.com/") || resourceType.startsWith("monitoring.googleapis.com/")) return "logs";
    if (resourceType.startsWith("compute.googleapis.com/") || resourceType.startsWith("servicenetworking.googleapis.com/")) return "infra";
    return "";
  }
  if (provider === "kubernetes") {
    switch (resourceType.toLowerCase()) {
      case "deployment": return "ecs";
      case "service", "ingress": return "elb";
      case "configmap", "secret", "serviceaccount": return "config";
      case "persistentvolumeclaim": return "storage";
      case "networkpolicy": return "infra";
      default: return "";
    }
  }
  if (resourceType.startsWith("AWS::ECS::")) return "ecs";
  if (resourceType.startsWith("AWS::ElasticLoadBalancingV2::")) return "elb";
  if (resourceType.startsWith("AWS::Lambda::")) return "lambda";
  if (resourceType.startsWith("AWS::SQS::") || resourceType.startsWith("AWS::SNS::") || resourceType.startsWith("AWS::Events::")) return "messaging";
  if (resourceType.startsWith("AWS::DynamoDB::") || resourceType.startsWith("AWS::S3::")) return "storage";
  if (resourceType.startsWith("AWS::Logs::")) return "logs";
  if (resourceType.startsWith("AWS::EC2::") || resourceType.startsWith("AWS::IAM::")) return "infra";
  return "";
}
function gcpShortType(resourceType: string): string {
  const raw = String(resourceType ?? "");
  const slash = raw.indexOf("/");
  if (slash < 0) return raw;
  const service = raw.slice(0, slash).replace(/\.googleapis\.com$/, "");
  return `${service} / ${raw.slice(slash + 1)}`;
}
function nAccent(node: any): string {
  if (node.kind === "partition") return NODE_COLORS.partition;
  if (node.kind === "intent")   return NODE_COLORS.intent;
  const family = resourceFamily(node);
  if (family === "ecs" || family === "lambda") return NODE_COLORS.runtime;
  if (family === "elb" || family === "messaging") return NODE_COLORS.traffic;
  if (family === "storage") return NODE_COLORS.storage;
  if (family === "logs") return NODE_COLORS.config;
  if (family === "infra") return NODE_COLORS.muted;
  const m: Record<string, string> = {
    Compute: NODE_COLORS.runtime,  Volume: NODE_COLORS.storage,
    Config:  NODE_COLORS.config,   ObjectStore: NODE_COLORS.storage,
    Database: NODE_COLORS.traffic, SQLDatabase: NODE_COLORS.traffic,
    LoadBalancer: NODE_COLORS.traffic, Observability: NODE_COLORS.config,
  };
  return m[node.assetType ?? ""] ?? NODE_COLORS.muted;
}
function nIcon(node: any): string {
  if (node.kind === "partition") return "◫";
  if (node.kind === "intent")   return "⊞";
  const family = resourceFamily(node);
  if (family === "ecs") return "▣";
  if (family === "elb") return "⇄";
  if (family === "lambda") return "λ";
  if (family === "messaging") return "✉";
  if (family === "storage") return "⛁";
  if (family === "logs") return "≡";
  if (family === "infra") return "⬡";
  const m: Record<string, string> = {
    Compute: "⧖", Volume: "⊠", Config: "≡", ObjectStore: "⬜",
    Database: "⫿", SQLDatabase: "⫿", LoadBalancer: "⊷", Observability: "◎",
  };
  return m[node.assetType ?? ""] ?? "⬡";
}
function nSubtitle(node: any): string {
  if (node.kind === "partition")
    return `${node.meta?.reconciliation ?? "manual"} reconcile · ${node.meta?.deletionPolicy ?? "orphan"} delete`;
  if (node.kind === "intent")
    return node.meta?.target ?? node.displayStatus ?? "Intent";
  const provider = String(node.meta?.provider ?? "");
  const resourceType = String(node.meta?.resourceType ?? node.meta?.cfnType ?? "");
  const physical = String(node.meta?.physicalId ?? node.meta?.resourceName ?? "");
  if (provider === "gcp") {
    const label = gcpShortType(resourceType);
    const resourceName = String(node.meta?.resourceName ?? physical ?? "");
    const shortName = resourceName.split("/").filter(Boolean).pop() ?? "";
    return shortName ? `${label} · ${truncate(shortName, 30)}` : label;
  }
  if (provider === "kubernetes") {
    const namespace = String(node.meta?.location ?? "");
    return namespace ? `${resourceType} · ${namespace}` : resourceType;
  }
  if (resourceType) {
    const short = resourceType.replace(/^AWS::/, "").replace(/::/g, " / ");
    return physical ? `${short} · ${truncate(physical, 38)}` : short;
  }
  return `${node.assetType ?? "Asset"} · ${node.displayStatus ?? "Asset"}`;
}
function nStatusFill(node: any): string {
  return STATUS_FILL[node.health ?? node.status ?? "neutral"] ?? STATUS_FILL.neutral;
}

// ── Hierarchical layout ───────────────────────────────
interface TopologyGroup {
  id: string;
  label: string;
  x: number;
  y: number;
  width: number;
  height: number;
}

interface LayoutMeasure {
  width: number;
  height: number;
}

// Vertical gap between sibling subtrees.
const V_GAP = 26;
// Horizontal offset from a card to the column of its contained children.
const CHILD_OFFSET = 300;
// Vertical gap between intents that share a DAG level.
const INTENT_GAP = 40;
// Small vertical stagger between DAG levels. Columns never share an x range, so
// levels are free to overlap vertically; the stagger only makes the left-to-
// right flow easier to follow.
const LEVEL_STEP = 50;
// Horizontal gap after a level's asset column before the next intent column.
const COLUMN_GAP = 110;
// Left edge of the first intent column (partition sits to its left).
const INTENT_X = 320;

function computePositions(
  nodes: any[],
  edges: any[],
  savedPositions: Record<string, { x: number; y: number }>
): { positions: Record<string, { x: number; y: number }>; groups: TopologyGroup[] } {
  const partition = nodes.find((n) => n.kind === "partition");
  const intents   = nodes.filter((n) => n.kind === "intent");
  const assets    = nodes.filter((n) => n.kind === "asset");
  const nodeByID  = new Map<string, any>(nodes.map((node) => [node.id, node]));

  const positions: Record<string, { x: number; y: number }> = {};
  const groups: TopologyGroup[] = [];

  // Build the containment tree. Parent links that point at nodes hidden from
  // view (for example infrastructure assets) fall back to the owning intent so
  // no asset is ever dropped from the layout.
  const childrenByParent = new Map<string, any[]>();
  const attach = (parentID: string, node: any) => {
    if (!childrenByParent.has(parentID)) childrenByParent.set(parentID, []);
    childrenByParent.get(parentID)!.push(node);
  };
  for (const asset of assets) {
    let parentID = String(asset.parentID ?? "");
    if (!nodeByID.has(parentID) || parentID === asset.id) {
      parentID = `intent:${asset.intent}`;
    }
    if (!nodeByID.has(parentID)) parentID = partition?.id ?? "";
    attach(parentID, asset);
  }

  // Measure each asset subtree bottom-up. A subtree occupies its own card plus
  // a column of children to the right; the height is the taller of the card and
  // the stacked children. This is what makes sibling intents unable to overlap:
  // every top-level band reserves its full descendant height.
  const measures = new Map<string, LayoutMeasure>();
  const measuring = new Set<string>();
  function measureAsset(node: any): LayoutMeasure {
    const cached = measures.get(node.id);
    if (cached) return cached;
    if (measuring.has(node.id)) return { width: nw(node), height: nh(node) };
    measuring.add(node.id);
    const children = childrenByParent.get(node.id) ?? [];
    let width = nw(node);
    let height = nh(node);
    if (children.length > 0) {
      let stackHeight = 0;
      let childWidth = 0;
      children.forEach((child, index) => {
        const m = measureAsset(child);
        stackHeight += m.height + (index > 0 ? V_GAP : 0);
        childWidth = Math.max(childWidth, m.width);
      });
      width = CHILD_OFFSET + childWidth;
      height = Math.max(nh(node), stackHeight);
    }
    measuring.delete(node.id);
    const result = { width, height };
    measures.set(node.id, result);
    return result;
  }
  for (const asset of assets) measureAsset(asset);

  // Each DAG level gets an intent column and an asset column. Asset columns are
  // measured first so the next intent column always starts beyond the widest
  // subtree, which is what previously caused intents (x=580) to sit on top of
  // level-1 assets (x=560).
  const levels = [...new Set(intents.map((intent) => Number(intent.level ?? 1)))]
    .sort((a, b) => a - b);
  interface LevelItem {
    intent: any;
    children: any[];
    height: number;
  }
  interface LevelLayout {
    intentX: number;
    assetX: number;
    items: LevelItem[];
  }
  const levelLayouts = new Map<number, LevelLayout>();
  let columnX = INTENT_X;
  for (const level of levels) {
    const levelIntents = intents.filter((intent) => Number(intent.level ?? 1) === level);
    const intentX = columnX;
    const assetX = intentX + CHILD_OFFSET;
    let widestAsset = 0;
    const items: LevelItem[] = levelIntents.map((intent) => {
      const children = childrenByParent.get(intent.id) ?? [];
      let stackHeight = 0;
      let stackWidth = 0;
      children.forEach((child, index) => {
        const m = measureAsset(child);
        stackHeight += m.height + (index > 0 ? V_GAP : 0);
        stackWidth = Math.max(stackWidth, m.width);
      });
      widestAsset = Math.max(widestAsset, stackWidth);
      return { intent, children, height: Math.max(nh(intent), stackHeight) };
    });
    levelLayouts.set(level, { intentX, assetX, items });
    columnX = assetX + widestAsset + COLUMN_GAP;
  }

  // Prefer ordering intents within a level by the average vertical position of
  // the intents that join into them. This keeps join edges short and reduces
  // crossings without affecting the no-overlap guarantee.
  const predecessors = new Map<string, string[]>();
  for (const edge of edges) {
    if (edge.kind !== "join" || !nodeByID.has(edge.from)) continue;
    if (!predecessors.has(edge.to)) predecessors.set(edge.to, []);
    predecessors.get(edge.to)!.push(edge.from);
  }

  const placed = new Set<string>();
  function placeAsset(node: any, x: number, y: number): void {
    if (placed.has(node.id)) return;
    placed.add(node.id);
    positions[node.id] = { x, y };
    const children = childrenByParent.get(node.id) ?? [];
    let childY = y;
    for (const child of children) {
      const m = measureAsset(child);
      placeAsset(child, x + CHILD_OFFSET, childY);
      childY += m.height + V_GAP;
    }
    if (children.length > 0) {
      const m = measureAsset(node);
      const groupType = String(node.meta?.resourceType ?? node.meta?.cfnType ?? "");
      groups.push({
        id: node.id,
        label: groupType
          ? groupType.replace(/^AWS::/, "").replace(/::/g, " ")
          : node.label,
        x: x - 14,
        y: y - 30,
        width: m.width + 28,
        height: m.height + 44,
      });
    }
  }

  levels.forEach((level, levelIndex) => {
    const layout = levelLayouts.get(level)!;
    const ordered = layout.items.slice().sort((a, b) => {
      const score = (item: LevelItem): number => {
        const preds = predecessors.get(item.intent.id) ?? [];
        const ys = preds
          .map((id) => positions[id]?.y)
          .filter((y): y is number => typeof y === "number");
        return ys.length ? ys.reduce((sum, y) => sum + y, 0) / ys.length : Number.MAX_SAFE_INTEGER;
      };
      return (score(a) - score(b)) || a.intent.label.localeCompare(b.intent.label);
    });

    let y = 70 + levelIndex * LEVEL_STEP;
    for (const item of ordered) {
      positions[item.intent.id] = { x: layout.intentX, y };
      let childY = y;
      for (const child of item.children) {
        const m = measureAsset(child);
        placeAsset(child, layout.assetX, childY);
        childY += m.height + V_GAP;
      }
      y += item.height + INTENT_GAP;
    }
  });

  // Assets with no resolvable intent (for example a partition-scoped asset)
  // still need a column of their own.
  let orphanY = 70;
  for (const asset of assets) {
    if (placed.has(asset.id)) continue;
    const m = measureAsset(asset);
    placeAsset(asset, columnX, orphanY);
    orphanY += m.height + V_GAP;
  }

  // Partition centered vertically on the intent column.
  if (partition) {
    const ys = intents
      .map((intent) => positions[intent.id]?.y)
      .filter((y): y is number => typeof y === "number");
    const minY = ys.length ? Math.min(...ys) : 70;
    const maxY = ys.length ? Math.max(...ys) : 70;
    positions[partition.id] = { x: 40, y: Math.round((minY + maxY) / 2) };
  }

  // Shift up so no node or group is above y=40.
  const minY = Math.min(
    ...Object.values(positions).map((p) => p.y),
    ...groups.map((group) => group.y),
    40
  );
  if (minY < 40) {
    const shift = 40 - minY;
    Object.values(positions).forEach((p) => { p.y += shift; });
    groups.forEach((group) => { group.y += shift; });
  }

  // Apply user-dragged overrides.
  Object.entries(savedPositions).forEach(([id, pos]) => {
    if (positions[id]) positions[id] = { x: pos.x, y: pos.y };
  });

  return { positions, groups };
}

// ── Cubic bezier between card nodes ──────────────────
function edgePath(
  from: { x: number; y: number }, to: { x: number; y: number },
  fromNode: any, toNode: any
): string {
  const sx = from.x + nw(fromNode),  sy = from.y + nh(fromNode) / 2;
  const ex = to.x,                   ey = to.y  + nh(toNode)   / 2;
  const delta = ex - sx;
  const dir   = delta >= 0 ? 1 : -1;
  const curve = Math.max(70, Math.abs(delta) / 2);
  return `M ${sx} ${sy} C ${sx + curve * dir} ${sy}, ${ex - curve * dir} ${ey}, ${ex} ${ey}`;
}

// ── Live edge redraw during drag ──────────────────────
function updateEdgePaths(
  svgEl: SVGSVGElement,
  positions: Record<string, { x: number; y: number }>,
  edges: any[],
  nodeMap: Map<string, any>
): void {
  svgEl.querySelectorAll<SVGPathElement>("path.topology-edge").forEach((el, i) => {
    const edge = edges[i];
    if (!edge) return;
    const from = positions[edge.from], to = positions[edge.to];
    const fn = nodeMap.get(edge.from), tn = nodeMap.get(edge.to);
    if (from && to && fn && tn) el.setAttribute("d", edgePath(from, to, fn, tn));
  });
}

// ── Main render ───────────────────────────────────────
export function renderTopology(opts: TopologyOptions): void {
  const { canvas, topology, zoom, savedPositions, selectedNodeId, filters, showInfrastructure, onSelectNode, onDragNode } = opts;

  if (!topology?.nodes?.length) {
    canvas.innerHTML = `<p class="empty-state" style="padding:24px">Select a partition to visualize its topology.</p>`;
    return;
  }

  let nodes: any[]  = topology.nodes;
  let edges: any[]  = topology.edges ?? [];
  if (!showInfrastructure) {
    const visible = new Set(
      nodes
        .filter((node) => node.kind !== "asset" || node.meta?.tier !== "infrastructure")
        .map((node) => node.id)
    );
    nodes = nodes.filter((node) => visible.has(node.id));
    edges = edges.filter((edge) => visible.has(edge.from) && visible.has(edge.to));
  }
  edges = edges.filter((edge: any) => (filters as any)[edge.kind] !== false);
  const nodeMap       = new Map<string, any>(nodes.map((n) => [n.id, n]));
  const { positions, groups } = computePositions(nodes, edges, savedPositions);
  const selectedNode  = nodeMap.get(selectedNodeId) ?? nodes.find((n) => n.kind === "intent") ?? nodes[0];

  let maxX = 400, maxY = 260;
  nodes.forEach((node) => {
    const pos = positions[node.id];
    if (!pos) return;
    maxX = Math.max(maxX, pos.x + nw(node));
    maxY = Math.max(maxY, pos.y + nh(node));
  });
  groups.forEach((group) => {
    maxX = Math.max(maxX, group.x + group.width);
    maxY = Math.max(maxY, group.y + group.height);
  });
  const width = maxX + 60, height = maxY + 60;

  const parts: string[] = [
    `<div class="topology-svg-frame">`,
    `<svg class="topology-svg" viewBox="0 0 ${width} ${height}" width="${Math.round(width * zoom)}" height="${Math.round(height * zoom)}" xmlns="http://www.w3.org/2000/svg">`,
    `<defs><filter id="ts"><feDropShadow dx="0" dy="6" stdDeviation="10" flood-color="rgba(0,0,0,0.28)"/></filter></defs>`,
  ];

  // Containment groups first, largest to smallest so nested groups sit on top.
  groups
    .slice()
    .sort((a, b) => b.width * b.height - a.width * a.height)
    .forEach((group) => {
      parts.push(`
        <g class="topology-group">
          <rect class="topology-group-box" x="${group.x}" y="${group.y}" width="${group.width}" height="${group.height}" rx="16" />
          <text class="topology-group-label" x="${group.x + 12}" y="${group.y + 18}">${escapeHtml(group.label)}</text>
        </g>
      `);
    });

  // Edges first (underneath nodes). Keep only the edges that actually get a
  // path so live redraw indexes stay aligned with the rendered DOM.
  const drawnEdges: any[] = [];
  edges.forEach((edge) => {
    const from = positions[edge.from], to = positions[edge.to];
    const fn = nodeMap.get(edge.from), tn = nodeMap.get(edge.to);
    if (!from || !to || !fn || !tn) return;
    drawnEdges.push(edge);
    parts.push(`<path class="topology-edge ${escapeAttr(edge.kind)}" d="${edgePath(from, to, fn, tn)}" />`);
    if (edge.label) {
      const sx = from.x + nw(fn), sy = from.y + nh(fn) / 2;
      const ex = to.x,            ey = to.y  + nh(tn) / 2;
      parts.push(`<text class="topology-edge-label" x="${(sx + ex) / 2}" y="${(sy + ey) / 2 - 10}">${escapeHtml(edge.label)}</text>`);
    }
  });

  // Nodes (card-based, matches old app.ts visual)
  nodes.forEach((node) => {
    const pos = positions[node.id];
    if (!pos) return;
    const accent   = nAccent(node);
    const selected = selectedNode?.id === node.id;
    const w = nw(node), h = nh(node);
    parts.push(`
      <g class="topology-node ${escapeAttr(node.kind)}${selected ? " selected" : ""}" data-node="${escapeAttr(node.id)}" transform="translate(${pos.x},${pos.y})">
        <rect class="topology-node-card" width="${w}" height="${h}" rx="12" filter="url(#ts)" />
        <rect class="topology-node-accent" width="4" height="${h}" rx="4" fill="${accent}" />
        <circle cx="18" cy="18" r="5.5" fill="${nStatusFill(node)}" />
        <text x="32" y="20" class="topology-node-title">${escapeHtml(`${nIcon(node)} ${node.label}`)}</text>
        <text x="32" y="38" class="topology-node-subtitle">${escapeHtml(nSubtitle(node))}</text>
        <text x="14" y="60" class="topology-node-description">${escapeHtml(truncate(node.description ?? "", 68))}</text>
      </g>
    `);
  });

  parts.push("</svg>", "</div>");
  canvas.innerHTML = parts.join("");

  const svgEl = canvas.querySelector<SVGSVGElement>("svg.topology-svg")!;

  // Wire drag + click for each node
  svgEl.querySelectorAll<SVGGElement>("[data-node]").forEach((group) => {
    const nodeId = group.dataset.node!;

    // Convert client coords to SVG user-space (accounts for zoom via screen CTM)
    function toSVG(cx: number, cy: number): { x: number; y: number } {
      const pt = svgEl.createSVGPoint();
      pt.x = cx; pt.y = cy;
      const ctm = svgEl.getScreenCTM();
      if (!ctm) return { x: cx, y: cy };
      const t = pt.matrixTransform(ctm.inverse());
      return { x: t.x, y: t.y };
    }

    let dragging = false, hasMoved = false;
    let startCX = 0, startCY = 0, startNX = 0, startNY = 0;

    group.addEventListener("pointerdown", (e: PointerEvent) => {
      if (e.button !== 0) return;
      dragging = true; hasMoved = false;
      startCX = e.clientX; startCY = e.clientY;
      const sp = positions[nodeId];
      startNX = sp ? sp.x : 0; startNY = sp ? sp.y : 0;
      group.setPointerCapture(e.pointerId);
      e.stopPropagation();
    });

    group.addEventListener("pointermove", (e: PointerEvent) => {
      if (!dragging) return;
      const origin = toSVG(startCX, startCY);
      const cur    = toSVG(e.clientX, e.clientY);
      const nx = startNX + (cur.x - origin.x);
      const ny = startNY + (cur.y - origin.y);
      if (!hasMoved && Math.abs(nx - startNX) < 3 && Math.abs(ny - startNY) < 3) return;
      hasMoved = true;
      positions[nodeId] = { x: nx, y: ny };
      group.setAttribute("transform", `translate(${nx},${ny})`);
      group.classList.add("dragging");
      updateEdgePaths(svgEl, positions, drawnEdges, nodeMap);
      onDragNode(nodeId, { ...positions });
      e.stopPropagation();
    });

    group.addEventListener("pointerup", (e: PointerEvent) => {
      if (!dragging) return;
      dragging = false;
      group.releasePointerCapture(e.pointerId);
      group.classList.remove("dragging");
      if (hasMoved) onDragNode(nodeId, { ...positions });
      e.stopPropagation();
    });

    group.addEventListener("click", (e: MouseEvent) => {
      if (hasMoved) { e.stopPropagation(); e.preventDefault(); return; }
      onSelectNode(nodeId, { ...positions });
    });
  });
}

// ── Legend ────────────────────────────────────────────
export function renderTopologyLegend(container: HTMLElement): void {
  if (!container) return;
  container.innerHTML = `
    <div class="topology-legend-group">
      <div class="topology-legend-heading">Nodes</div>
      ${[
        { label: "Partition", color: NODE_COLORS.partition },
        { label: "Intent",    color: NODE_COLORS.intent    },
        { label: "Compute",   color: NODE_COLORS.runtime   },
        { label: "Config",    color: NODE_COLORS.config    },
        { label: "Storage",   color: NODE_COLORS.storage   },
        { label: "Network",   color: NODE_COLORS.traffic   },
      ].map((item) => `
        <div class="topology-legend-item">
          <span class="topology-legend-swatch" style="--legend-color:${item.color}"></span>
          <span>${escapeHtml(item.label)}</span>
        </div>
      `).join("")}
    </div>
    <div class="topology-legend-group">
      <div class="topology-legend-heading">Edges</div>
      ${[
        { cls: "contains",  label: "Containment" },
        { cls: "join",      label: "Intent join"  },
        { cls: "routesTo",  label: "Route"        },
        { cls: "triggers",  label: "Trigger"      },
        { cls: "uses",      label: "Uses"         },
        { cls: "logsTo",    label: "Logs"         },
        { cls: "network",   label: "Network"      },
        { cls: "dependsOn", label: "Asset dep."   },
        { cls: "outputRef", label: "Output ref"   },
      ].map((item) => `
        <div class="topology-legend-item">
          <span class="topology-edge-swatch ${escapeAttr(item.cls)}"></span>
          <span>${escapeHtml(item.label)}</span>
        </div>
      `).join("")}
    </div>
  `;
}

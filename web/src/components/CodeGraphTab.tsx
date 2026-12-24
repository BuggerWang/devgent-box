import { useEffect, useMemo, useRef, useState } from 'react';
import { AnimatePresence, motion, useReducedMotion } from 'motion/react';
import {
  AlertTriangle,
  ChevronRight,
  ChevronsDownUp,
  ChevronsUpDown,
  Database,
  FileCode2,
  Folder,
  FolderOpen,
  GitFork,
  History,
  Info,
  Layers,
  Moon,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  PanelRightClose,
  PanelRightOpen,
  RotateCcw,
  Search,
  Sparkles,
  Sun,
  X,
} from 'lucide-react';
import {
  api,
  type CodeEdgeLink,
  type CodeFileCatalog,
  type CodeFileDetail,
  type CodeFileSummary,
  type CodeGraphOverview,
  type CodeModuleEdge,
  type CodeModuleNode,
  type CodeSearchResult,
} from '../lib/api';
import { AetherSelect, AppTooltip, EASE_OUT_EXPO, SegmentedTabs } from './Primitives';
import { AnimatedNumber, SlidingPill } from './MotionCraft';
import {
  CodeIntelligenceWorkbench,
  ConstraintListPanel,
  formatWhyReason,
} from './CodeIntelligenceWorkbench';
import { CodeFileViewer, type CodeJumpTarget } from './CodeFileViewer';

type CenterStageMode = 'code' | 'graph' | 'modules' | 'tools' | 'table';
type GraphLens = 'architecture' | 'ego';
type ToolSubMode = 'pack' | 'trace';
type InspectorTab = 'structure' | 'impact';

const evidenceLabels: Record<string, string> = {
  import: '导入',
  package: '同包',
  basename: '文件名',
  unique_symbol_reference: '符号调用',
  call: '符号调用',
};

const skipLabels: Record<string, string> = {
  directories: '忽略目录',
  unsupported: '排除格式',
  oversized: '超过 384 KiB',
  binary: '二进制文件',
  empty_or_special: '空/特殊文件',
  symlink: '符号链接',
};

function formatEvidence(kinds?: string[]) {
  if (!kinds || kinds.length === 0) return '依赖';
  return kinds.map((k) => evidenceLabels[k] ?? k).join(' · ');
}

function matchKindText(mt: string) {
  switch (mt) {
    case 'symbol':
      return { text: '符号', cls: 'text-emerald-400 bg-emerald-500/10' };
    case 'path':
      return { text: '路径', cls: 'text-indigo-400 bg-indigo-500/10' };
    default:
      return { text: '全文', cls: 'text-amber-400 bg-amber-500/10' };
  }
}

function langTagMeta(path: string, language?: string): { tag: string; cls: string; dot: string } {
  const lower = path.toLowerCase();
  const lang = (language || '').toLowerCase();
  if (lower.endsWith('.go') || lang === 'go') {
    return { tag: 'GO', cls: 'text-cyan-400', dot: '#06b6d4' };
  }
  if (lower.endsWith('.tsx')) {
    return { tag: 'TSX', cls: 'text-sky-400', dot: '#38bdf8' };
  }
  if (lower.endsWith('.ts') || lang === 'typescript') {
    return { tag: 'TS', cls: 'text-sky-400', dot: '#0284c7' };
  }
  if (lower.endsWith('.jsx') || lower.endsWith('.js') || lang === 'javascript') {
    return { tag: 'JS', cls: 'text-amber-400', dot: '#f59e0b' };
  }
  if (lower.endsWith('.vue') || lang === 'vue') {
    return { tag: 'VUE', cls: 'text-emerald-400', dot: '#10b981' };
  }
  if (lower.endsWith('.py') || lang === 'python') {
    return { tag: 'PY', cls: 'text-amber-400', dot: '#eab308' };
  }
  if (lower.endsWith('.rs') || lang === 'rust') {
    return { tag: 'RS', cls: 'text-rose-400', dot: '#f97316' };
  }
  if (lower.endsWith('.java') || lang === 'java') {
    return { tag: 'JV', cls: 'text-rose-400', dot: '#ef4444' };
  }
  if (lower.endsWith('.sql') || lang === 'sql') {
    return { tag: 'SQL', cls: 'text-violet-400', dot: '#8b5cf6' };
  }
  if (lower.endsWith('.css') || lower.endsWith('.scss')) {
    return { tag: 'CSS', cls: 'text-indigo-400', dot: '#6366f1' };
  }
  if (lower.endsWith('.md')) {
    return { tag: 'MD', cls: 'text-[var(--text-muted)]', dot: '#94a3b8' };
  }
  const ext = lower.includes('.') ? lower.split('.').pop() || 'FILE' : lang || 'FILE';
  return { tag: ext.slice(0, 3).toUpperCase(), cls: 'text-[var(--text-muted)]', dot: '#94a3b8' };
}

function symbolBadgeMeta(kind: string): { label: string; cls: string } {
  const k = kind.toLowerCase();
  if (k === 'function' || k === 'func') {
    return { label: 'fn', cls: 'bg-sky-500/12 text-sky-400' };
  }
  if (k === 'method') {
    return { label: 'mth', cls: 'bg-indigo-500/12 text-indigo-400' };
  }
  if (k === 'struct' || k === 'class') {
    return { label: k === 'class' ? 'cls' : 'str', cls: 'bg-amber-500/12 text-amber-400' };
  }
  if (k === 'interface') {
    return { label: 'ifc', cls: 'bg-emerald-500/12 text-emerald-400' };
  }
  if (k === 'type') {
    return { label: 'typ', cls: 'bg-violet-500/12 text-violet-400' };
  }
  return { label: k.slice(0, 3), cls: 'bg-[var(--bg-elevated)] text-[var(--text-muted)]' };
}

interface RawDirNode {
  name: string;
  fullPath: string;
  dirs: Map<string, RawDirNode>;
  files: CodeFileSummary[];
  fileCount: number;
}

interface TreeDirNode {
  name: string;
  fullPath: string;
  dirs: TreeDirNode[];
  files: CodeFileSummary[];
  fileCount: number;
}

function buildCompactFileTree(files: CodeFileSummary[]): TreeDirNode[] {
  const root: RawDirNode = { name: '', fullPath: '', dirs: new Map(), files: [], fileCount: 0 };

  for (const f of files) {
    const clean = f.path.replace(/^\/+/, '');
    const parts = clean.split('/');
    let cur = root;
    cur.fileCount++;
    for (let i = 0; i < parts.length - 1; i++) {
      const seg = parts[i];
      const nextPath = cur.fullPath ? `${cur.fullPath}/${seg}` : seg;
      let child = cur.dirs.get(seg);
      if (!child) {
        child = { name: seg, fullPath: nextPath, dirs: new Map(), files: [], fileCount: 0 };
        cur.dirs.set(seg, child);
      }
      child.fileCount++;
      cur = child;
    }
    cur.files.push(f);
  }

  // Convert and compact single-child empty intermediate folders (like VS Code compactFolders)
  const finalizeDir = (node: RawDirNode): TreeDirNode => {
    let cur = node;
    let displayName = node.name;
    while (cur.files.length === 0 && cur.dirs.size === 1) {
      const onlyChild = Array.from(cur.dirs.values())[0];
      displayName = displayName ? `${displayName}/${onlyChild.name}` : onlyChild.name;
      cur = onlyChild;
    }
    const childDirs = Array.from(cur.dirs.values())
      .map(finalizeDir)
      .sort((a, b) => a.name.localeCompare(b.name));
    const childFiles = [...cur.files].sort((a, b) => a.path.localeCompare(b.path));
    return {
      name: displayName,
      fullPath: cur.fullPath,
      dirs: childDirs,
      files: childFiles,
      fileCount: cur.fileCount,
    };
  };

  const topDirs = Array.from(root.dirs.values())
    .map(finalizeDir)
    .sort((a, b) => a.name.localeCompare(b.name));

  if (root.files.length > 0) {
    topDirs.push({
      name: '(根目录)',
      fullPath: '__root__',
      dirs: [],
      files: [...root.files].sort((a, b) => a.path.localeCompare(b.path)),
      fileCount: root.files.length,
    });
  }
  return topDirs;
}

function collectAllDirPaths(nodes: TreeDirNode[], maxDepth = 99, depth = 0, out: string[] = []): string[] {
  if (depth >= maxDepth) return out;
  for (const d of nodes) {
    out.push(d.fullPath);
    collectAllDirPaths(d.dirs, maxDepth, depth + 1, out);
  }
  return out;
}

function splitFilePath(p: string): { dir: string; base: string } {
  const idx = p.lastIndexOf('/');
  if (idx < 0) return { dir: '', base: p };
  return { dir: p.slice(0, idx + 1), base: p.slice(idx + 1) };
}

function truncateMiddle(str: string, maxLen: number): string {
  if (str.length <= maxLen) return str;
  const keep = Math.max(4, Math.floor((maxLen - 1) / 2));
  return `${str.slice(0, keep)}…${str.slice(str.length - keep)}`;
}

// --- Interactive Module Architecture Topology Graph (Deterministic Layered SVG DAG) ---
function ModuleTopologyCanvas({
  modules,
  edges,
  activeModule,
  selectedFilePath,
  zoom,
  onSelectModule,
  onInspectTopFile,
}: {
  modules: CodeModuleNode[];
  edges: CodeModuleEdge[];
  activeModule: string;
  selectedFilePath: string;
  zoom: number;
  onSelectModule: (modName: string) => void;
  onInspectTopFile: (path: string, switchToEgo?: boolean) => void;
}) {
  const [hoveredMod, setHoveredMod] = useState<string>('');

  const layout = useMemo(() => {
    const visibleMods = modules.slice(0, 18);
    const modSet = new Set(visibleMods.map((m) => m.name));
    const validEdges = edges.filter((e) => modSet.has(e.from) && modSet.has(e.to) && e.from !== e.to);

    const inWeight = new Map<string, number>();
    const outWeight = new Map<string, number>();
    for (const m of visibleMods) {
      inWeight.set(m.name, 0);
      outWeight.set(m.name, 0);
    }
    for (const e of validEdges) {
      outWeight.set(e.from, (outWeight.get(e.from) || 0) + e.weight);
      inWeight.set(e.to, (inWeight.get(e.to) || 0) + e.weight);
    }

    // Assign 3 clean architectural tiers:
    // Col 0: Entrypoints / UI / Handlers (mostly callers: out > in * 1.25 or in === 0 && out > 0)
    // Col 1: Orchestration / Domain Services (balanced callers & callees)
    // Col 2: Core Engines / Store / Shared Utilities (mostly callees: in > out * 1.25 or out === 0 && in > 0)
    const cols: CodeModuleNode[][] = [[], [], []];
    for (const m of visibleMods) {
      const iw = inWeight.get(m.name) || 0;
      const ow = outWeight.get(m.name) || 0;
      const lower = m.name.toLowerCase();
      if (
        (iw === 0 && ow > 0) ||
        ow > iw * 1.35 ||
        lower.startsWith('cmd/') ||
        lower.includes('/pages')
      ) {
        cols[0].push(m);
      } else if (
        (ow === 0 && iw > 0) ||
        iw > ow * 1.35 ||
        lower.includes('store') ||
        lower.includes('vault') ||
        lower.includes('util') ||
        lower.includes('policy') ||
        lower.includes('config') ||
        lower.endsWith('/lib')
      ) {
        cols[2].push(m);
      } else {
        cols[1].push(m);
      }
    }

    // Rebalance if one column is empty or overly tall
    for (let c = 0; c < 3; c++) {
      cols[c].sort((a, b) => b.centrality - a.centrality || b.files - a.files);
    }
    if (cols[0].length === 0 && cols[1].length > 2) {
      cols[0].push(cols[1].shift()!);
    }
    if (cols[2].length === 0 && cols[1].length > 2) {
      cols[2].push(cols[1].pop()!);
    }

    const nonEmptyCols = cols.filter((c) => c.length > 0);
    const colTitles =
      nonEmptyCols.length === 3
        ? ['入口与视图层', '领域编排层', '基础引擎与存储层']
        : nonEmptyCols.length === 2
          ? ['上层调用模块', '核心基础模块']
          : ['仓库模块拓扑'];

    const cardW = 196;
    const cardH = 62;
    const gapX = 96;
    const gapY = 18;
    const padX = 36;
    const padY = 54;

    const maxRows = Math.max(1, ...nonEmptyCols.map((c) => c.length));
    const width = padX * 2 + nonEmptyCols.length * cardW + Math.max(0, nonEmptyCols.length - 1) * gapX;
    const height = Math.max(320, padY + maxRows * cardH + Math.max(0, maxRows - 1) * gapY + 32);

    const posMap = new Map<
      string,
      { x: number; y: number; colIdx: number; mod: CodeModuleNode; inW: number; outW: number }
    >();

    nonEmptyCols.forEach((col, ci) => {
      const colH = col.length * cardH + Math.max(0, col.length - 1) * gapY;
      const startY = padY + Math.max(0, (height - padY - 24 - colH) / 2);
      const x = padX + ci * (cardW + gapX);
      col.forEach((m, ri) => {
        const y = startY + ri * (cardH + gapY);
        posMap.set(m.name, {
          x,
          y,
          colIdx: ci,
          mod: m,
          inW: inWeight.get(m.name) || 0,
          outW: outWeight.get(m.name) || 0,
        });
      });
    });

    const maxEdgeW = Math.max(1, ...validEdges.map((e) => e.weight));
    return { nonEmptyCols, colTitles, posMap, validEdges, width, height, cardW, cardH, gapX, padX, maxEdgeW };
  }, [modules, edges]);

  const focusMod = hoveredMod || activeModule || (selectedFilePath ? modules.find((m) => selectedFilePath.startsWith(m.name + '/'))?.name || '' : '');

  if (modules.length === 0) {
    return (
      <div className="h-full flex items-center justify-center text-[13px] text-[var(--text-muted)]">
        暂无可视化的模块结构
      </div>
    );
  }

  return (
    <div className="w-full h-full overflow-auto pt-12 px-3 pb-4 flex items-start justify-center">
      <svg
        width={Math.round(layout.width * zoom)}
        height={Math.round(layout.height * zoom)}
        viewBox={`0 0 ${layout.width} ${layout.height}`}
        className="select-none shrink-0"
      >
        <defs>
          <marker id="cg-arrow-neutral" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
            <path d="M 1 2 L 8 5 L 1 8 z" fill="var(--text-muted)" fillOpacity="0.55" />
          </marker>
          <marker id="cg-arrow-out" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6.5" markerHeight="6.5" orient="auto-start-reverse">
            <path d="M 1 1.5 L 8.5 5 L 1 8.5 z" fill="var(--accent-indigo)" />
          </marker>
          <marker id="cg-arrow-in" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6.5" markerHeight="6.5" orient="auto-start-reverse">
            <path d="M 1 1.5 L 8.5 5 L 1 8.5 z" fill="var(--accent-emerald)" />
          </marker>
        </defs>

        {/* Architectural Tier Column Headers */}
        {layout.colTitles.map((title, ci) => {
          const x = layout.padX + ci * (layout.cardW + layout.gapX);
          return (
            <g key={title}>
              <rect
                x={x}
                y={12}
                width={layout.cardW}
                height={24}
                rx={6}
                fill="var(--bg-surface-solid)"
                stroke="var(--border-subtle)"
              />
              <text
                x={x + layout.cardW / 2}
                y={28}
                textAnchor="middle"
                fill="var(--text-muted)"
                fontSize="11.5"
                fontWeight="600"
              >
                {title}
              </text>
            </g>
          );
        })}

        {/* Directed Dependency Bezier Edges */}
        {layout.validEdges.map((ed) => {
          const src = layout.posMap.get(ed.from);
          const dst = layout.posMap.get(ed.to);
          if (!src || !dst) return null;

          const isOutgoing = focusMod === ed.from;
          const isIncoming = focusMod === ed.to;
          const dimmed = Boolean(focusMod) && !isOutgoing && !isIncoming;

          const forward = src.x <= dst.x;
          const sameCol = src.x === dst.x;

          let x1 = src.x + layout.cardW;
          let y1 = src.y + layout.cardH / 2;
          let x2 = dst.x;
          let y2 = dst.y + layout.cardH / 2;
          let pathD = '';

          if (sameCol) {
            x1 = src.x + layout.cardW;
            x2 = dst.x + layout.cardW;
            const bend = 34 + Math.min(26, Math.abs(y2 - y1) * 0.14);
            pathD = `M ${x1} ${y1} C ${x1 + bend} ${y1}, ${x2 + bend} ${y2}, ${x2} ${y2}`;
          } else if (forward) {
            const dx = Math.max(42, (x2 - x1) * 0.52);
            pathD = `M ${x1} ${y1} C ${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`;
          } else {
            x1 = src.x;
            x2 = dst.x + layout.cardW;
            const dx = Math.max(42, (x1 - x2) * 0.45);
            pathD = `M ${x1} ${y1 - 8} C ${x1 - dx} ${y1 - 24}, ${x2 + dx} ${y2 - 24}, ${x2} ${y2 - 8}`;
          }

          const stroke = isOutgoing
            ? 'var(--accent-indigo)'
            : isIncoming
              ? 'var(--accent-emerald)'
              : 'var(--border-bright)';
          const marker = isOutgoing
            ? 'url(#cg-arrow-out)'
            : isIncoming
              ? 'url(#cg-arrow-in)'
              : 'url(#cg-arrow-neutral)';
          const sw = 1.2 + (ed.weight / layout.maxEdgeW) * 1.8;
          const mx = (x1 + x2) / 2 + (sameCol ? 28 : 0);
          const my = (y1 + y2) / 2;

          return (
            <g
              key={`${ed.from}->${ed.to}`}
              opacity={dimmed ? 0.14 : isOutgoing || isIncoming ? 0.98 : 0.6}
              style={{ transition: 'opacity 180ms ease' }}
            >
              <path
                d={pathD}
                fill="none"
                stroke={stroke}
                strokeWidth={isOutgoing || isIncoming ? sw + 0.45 : sw}
                strokeOpacity={isOutgoing || isIncoming ? 0.42 : 1}
                markerEnd={marker}
              />
              {(isOutgoing || isIncoming) && (
                <path
                  d={pathD}
                  fill="none"
                  stroke={stroke}
                  strokeWidth={sw + 0.85}
                  strokeLinecap="round"
                  className="cg-edge-flow"
                />
              )}
              {(isOutgoing || isIncoming || ed.weight >= 3) && !dimmed && (
                <g transform={`translate(${mx}, ${my})`}>
                  <rect
                    x={-14}
                    y={-8}
                    width={28}
                    height={16}
                    rx={5}
                    fill="var(--bg-surface-solid)"
                    stroke={stroke}
                    strokeWidth="1"
                  />
                  <text
                    x={0}
                    y={3.5}
                    textAnchor="middle"
                    fill={isOutgoing || isIncoming ? 'var(--text-main)' : 'var(--text-muted)'}
                    fontSize="9.5"
                    className="font-code"
                  >
                    ×{ed.weight}
                  </text>
                </g>
              )}
            </g>
          );
        })}

        {/* Module Cards */}
        {Array.from(layout.posMap.values()).map(({ x, y, mod, inW, outW }) => {
          const isSelected = activeModule === mod.name;
          const isHovered = hoveredMod === mod.name;
          const isNeighbor =
            Boolean(focusMod) &&
            focusMod !== mod.name &&
            layout.validEdges.some(
              (e) => (e.from === focusMod && e.to === mod.name) || (e.to === focusMod && e.from === mod.name)
            );
          const dimmed = Boolean(focusMod) && focusMod !== mod.name && !isNeighbor;
          const topLang = Object.entries(mod.languages || {}).sort((a, b) => b[1] - a[1])[0]?.[0] || '';
          const langMeta = langTagMeta(mod.top_files[0] || mod.name, topLang);

          return (
            <g
              key={mod.name}
              transform={`translate(${x}, ${y})`}
              opacity={dimmed ? 0.34 : 1}
              style={{ transition: 'opacity 180ms ease' }}
              onMouseEnter={() => setHoveredMod(mod.name)}
              onMouseLeave={() => setHoveredMod('')}
              onClick={() => {
                onSelectModule(isSelected ? '' : mod.name);
                if (mod.top_files[0]) {
                  onInspectTopFile(mod.top_files[0], false);
                }
              }}
              onDoubleClick={() => {
                if (mod.top_files[0]) {
                  onInspectTopFile(mod.top_files[0], true);
                }
              }}
              className="cursor-pointer"
            >
              <rect
                width={layout.cardW}
                height={layout.cardH}
                rx={10}
                fill="var(--bg-surface-solid)"
                stroke={
                  isSelected || isHovered
                    ? 'var(--accent-primary)'
                    : isNeighbor
                      ? 'var(--border-bright)'
                      : 'var(--border-subtle)'
                }
                strokeWidth={isSelected || isHovered ? 1.8 : 1.1}
                className={isSelected || isHovered ? 'cg-node-glow' : 'cg-card-shadow'}
                style={{ transition: 'stroke 160ms ease, stroke-width 160ms ease' }}
              />
              {/* Left Semantic Language Color Strip */}
              <rect x={0.5} y={10} width={3.2} height={layout.cardH - 20} rx={1.6} fill={langMeta.dot} />

              <text
                x={13}
                y={23}
                fill="var(--text-main)"
                fontSize="12.5"
                fontWeight="600"
                className="font-code"
              >
                {truncateMiddle(mod.name, 22)}
              </text>

              <text x={13} y={44} fill="var(--text-muted)" fontSize="11" className="font-mono-num">
                {mod.files} 文件 · {mod.symbols} 符号
              </text>

              <text
                x={layout.cardW - 11}
                y={44}
                textAnchor="end"
                fill="var(--text-sub)"
                fontSize="10.5"
                className="font-code"
              >
                ←{inW} →{outW}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

// --- Interactive Single-File Ego Dependency Graph (Callers -> Focal File -> Imports) ---
function FileEgoGraphCanvas({
  fileDetail,
  incomingEdges,
  outgoingEdges,
  zoom,
  onSelectFile,
}: {
  fileDetail: CodeFileDetail | null;
  incomingEdges: CodeEdgeLink[];
  outgoingEdges: CodeEdgeLink[];
  zoom: number;
  onSelectFile: (path: string) => void;
}) {
  const [hoveredPath, setHoveredPath] = useState<string>('');

  if (!fileDetail) {
    return (
      <div className="h-full flex flex-col items-center justify-center text-center text-[13px] text-[var(--text-muted)] p-6">
        <GitFork className="w-7 h-7 opacity-40 mb-2" />
        在左侧代码目录中点击任意文件，即可渲染上下游调用与依赖拓扑图
      </div>
    );
  }

  const callers = incomingEdges.slice(0, 10);
  const imports = outgoingEdges.slice(0, 10);
  const extraCallers = Math.max(0, incomingEdges.length - callers.length);
  const extraImports = Math.max(0, outgoingEdges.length - imports.length);

  const nodeW = 204;
  const nodeH = 48;
  const centerW = 236;
  const centerH = 84;
  const gapY = 12;
  const gapX = 86;
  const padX = 28;
  const padY = 48;

  const maxSide = Math.max(1, callers.length + (extraCallers > 0 ? 1 : 0), imports.length + (extraImports > 0 ? 1 : 0));
  const width = padX * 2 + nodeW * 2 + centerW + gapX * 2;
  const height = Math.max(300, padY + maxSide * nodeH + Math.max(0, maxSide - 1) * gapY + 28);

  const leftX = padX;
  const centerX = padX + nodeW + gapX;
  const rightX = centerX + centerW + gapX;
  const centerY = padY + (height - padY - 20 - centerH) / 2;

  const leftTotalRows = callers.length + (extraCallers > 0 ? 1 : 0);
  const leftStartY =
    padY + Math.max(0, (height - padY - 20 - (leftTotalRows * nodeH + Math.max(0, leftTotalRows - 1) * gapY)) / 2);

  const rightTotalRows = imports.length + (extraImports > 0 ? 1 : 0);
  const rightStartY =
    padY + Math.max(0, (height - padY - 20 - (rightTotalRows * nodeH + Math.max(0, rightTotalRows - 1) * gapY)) / 2);

  const focalParts = splitFilePath(fileDetail.path);
  const focalLang = langTagMeta(fileDetail.path, fileDetail.language);

  return (
    <div className="w-full h-full overflow-auto pt-12 px-3 pb-4 flex items-start justify-center">
      <svg
        width={Math.round(width * zoom)}
        height={Math.round(height * zoom)}
        viewBox={`0 0 ${width} ${height}`}
        className="select-none shrink-0"
      >
        <defs>
          <marker id="ego-arrow-in" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto">
            <path d="M 1 1.5 L 8.5 5 L 1 8.5 z" fill="var(--accent-emerald)" />
          </marker>
          <marker id="ego-arrow-out" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto">
            <path d="M 1 1.5 L 8.5 5 L 1 8.5 z" fill="var(--accent-indigo)" />
          </marker>
        </defs>

        {/* Column Labels */}
        <text x={leftX + nodeW / 2} y={24} textAnchor="middle" fill="var(--text-muted)" fontSize="11.5" fontWeight="600">
          上游被引用方 ({incomingEdges.length})
        </text>
        <text x={centerX + centerW / 2} y={24} textAnchor="middle" fill="var(--text-main)" fontSize="11.5" fontWeight="600">
          当前焦点文件
        </text>
        <text x={rightX + nodeW / 2} y={24} textAnchor="middle" fill="var(--text-muted)" fontSize="11.5" fontWeight="600">
          下游依赖文件 ({outgoingEdges.length})
        </text>

        {/* Edges from Callers -> Focal */}
        {callers.map((ed, idx) => {
          const ny = leftStartY + idx * (nodeH + gapY);
          const x1 = leftX + nodeW;
          const y1 = ny + nodeH / 2;
          const x2 = centerX;
          const y2 = centerY + centerH / 2;
          const isCall = ed.kinds?.includes('unique_symbol_reference') || ed.kinds?.includes('call');
          const pathD = `M ${x1} ${y1} C ${x1 + 42} ${y1}, ${x2 - 42} ${y2}, ${x2} ${y2}`;
          const active = hoveredPath === ed.path;
          const dimmed = Boolean(hoveredPath) && !active;
          return (
            <g
              key={`in-edge-${ed.path}`}
              opacity={dimmed ? 0.2 : 1}
              style={{ transition: 'opacity 160ms ease' }}
            >
              <path
                d={pathD}
                fill="none"
                stroke="var(--accent-emerald)"
                strokeOpacity={active ? 0.55 : 0.36}
                strokeWidth={active ? 2 : 1.5}
                strokeDasharray={isCall ? '4 3' : undefined}
                markerEnd="url(#ego-arrow-in)"
              />
              <path
                d={pathD}
                fill="none"
                stroke="var(--accent-emerald)"
                strokeOpacity={active ? 0.98 : 0.72}
                strokeWidth={active ? 2.2 : 1.4}
                strokeLinecap="round"
                className={active ? 'cg-edge-flow' : 'cg-edge-flow-slow'}
              />
            </g>
          );
        })}

        {/* Edges from Focal -> Outgoing Imports */}
        {imports.map((ed, idx) => {
          const ny = rightStartY + idx * (nodeH + gapY);
          const x1 = centerX + centerW;
          const y1 = centerY + centerH / 2;
          const x2 = rightX;
          const y2 = ny + nodeH / 2;
          const isCall = ed.kinds?.includes('unique_symbol_reference') || ed.kinds?.includes('call');
          const pathD = `M ${x1} ${y1} C ${x1 + 42} ${y1}, ${x2 - 42} ${y2}, ${x2} ${y2}`;
          const active = hoveredPath === ed.path;
          const dimmed = Boolean(hoveredPath) && !active;
          return (
            <g
              key={`out-edge-${ed.path}`}
              opacity={dimmed ? 0.2 : 1}
              style={{ transition: 'opacity 160ms ease' }}
            >
              <path
                d={pathD}
                fill="none"
                stroke="var(--accent-indigo)"
                strokeOpacity={active ? 0.55 : 0.36}
                strokeWidth={active ? 2 : 1.5}
                strokeDasharray={isCall ? '4 3' : undefined}
                markerEnd="url(#ego-arrow-out)"
              />
              <path
                d={pathD}
                fill="none"
                stroke="var(--accent-indigo)"
                strokeOpacity={active ? 0.98 : 0.72}
                strokeWidth={active ? 2.2 : 1.4}
                strokeLinecap="round"
                className={active ? 'cg-edge-flow' : 'cg-edge-flow-slow'}
              />
            </g>
          );
        })}

        {/* Caller Nodes */}
        {callers.length === 0 ? (
          <g transform={`translate(${leftX}, ${centerY + 18})`}>
            <rect
              width={nodeW}
              height={nodeH}
              rx={9}
              fill="var(--bg-surface-solid)"
              stroke="var(--border-subtle)"
              strokeDasharray="4 3"
            />
            <text x={nodeW / 2} y={28} textAnchor="middle" fill="var(--text-muted)" fontSize="11.5">
              无直接上游引用（入口层）
            </text>
          </g>
        ) : (
          callers.map((ed, idx) => {
            const ny = leftStartY + idx * (nodeH + gapY);
            const sp = splitFilePath(ed.path);
            const lm = langTagMeta(ed.path);
            const active = hoveredPath === ed.path;
            const dimmed = Boolean(hoveredPath) && !active;
            return (
              <g
                key={`caller-${ed.path}`}
                transform={`translate(${leftX}, ${ny})`}
                opacity={dimmed ? 0.45 : 1}
                style={{ transition: 'opacity 160ms ease' }}
                onMouseEnter={() => setHoveredPath(ed.path)}
                onMouseLeave={() => setHoveredPath('')}
                onClick={() => onSelectFile(ed.path)}
                className="cursor-pointer"
              >
                <rect
                  width={nodeW}
                  height={nodeH}
                  rx={9}
                  fill="var(--bg-surface-solid)"
                  stroke={active ? 'var(--accent-emerald)' : 'var(--border-subtle)'}
                  strokeWidth={active ? 1.6 : 1.1}
                  className="cg-card-shadow"
                  style={{ transition: 'stroke 150ms ease' }}
                />
                <circle cx={12} cy={17} r={3} fill={lm.dot} />
                <text x={20} y={20} fill="var(--text-main)" fontSize="12" fontWeight="600" className="font-code">
                  {truncateMiddle(sp.base, 21)}
                </text>
                <text x={12} y={36} fill="var(--text-muted)" fontSize="10.5" className="font-code">
                  {truncateMiddle(sp.dir || '(root)', 18)}
                </text>
                <text x={nodeW - 9} y={36} textAnchor="end" fill="var(--accent-emerald)" fontSize="10">
                  {formatEvidence(ed.kinds)}
                </text>
              </g>
            );
          })
        )}

        {extraCallers > 0 && (
          <g transform={`translate(${leftX}, ${leftStartY + callers.length * (nodeH + gapY)})`}>
            <rect width={nodeW} height={34} rx={8} fill="var(--bg-surface-solid)" stroke="var(--border-subtle)" />
            <text x={nodeW / 2} y={21} textAnchor="middle" fill="var(--text-muted)" fontSize="11">
              其余 +{extraCallers} 个引用见右侧面板
            </text>
          </g>
        )}

        {/* Center Focal File Card */}
        <g transform={`translate(${centerX}, ${centerY})`}>
          <rect
            width={centerW}
            height={centerH}
            rx={12}
            fill="var(--bg-surface-solid)"
            stroke="var(--accent-primary)"
            strokeWidth="2"
            className="cg-node-glow"
          />
          <rect x={0.5} y={14} width={4} height={centerH - 28} rx={2} fill={focalLang.dot} />
          <text x={15} y={26} fill="var(--text-main)" fontSize="13.5" fontWeight="700" className="font-code">
            {truncateMiddle(focalParts.base, 23)}
          </text>
          <text x={15} y={45} fill="var(--text-muted)" fontSize="11" className="font-code">
            {truncateMiddle(focalParts.dir || '(仓库根目录)', 28)}
          </text>
          <text x={15} y={66} fill="var(--text-sub)" fontSize="11" className="font-mono-num">
            {fileDetail.lines} 行 · {fileDetail.symbols.length} 符号 · 权重 {fileDetail.rank}
          </text>
        </g>

        {/* Outgoing Import Nodes */}
        {imports.length === 0 ? (
          <g transform={`translate(${rightX}, ${centerY + 18})`}>
            <rect
              width={nodeW}
              height={nodeH}
              rx={9}
              fill="var(--bg-surface-solid)"
              stroke="var(--border-subtle)"
              strokeDasharray="4 3"
            />
            <text x={nodeW / 2} y={28} textAnchor="middle" fill="var(--text-muted)" fontSize="11.5">
              无仓库内文件依赖（基础层）
            </text>
          </g>
        ) : (
          imports.map((ed, idx) => {
            const ny = rightStartY + idx * (nodeH + gapY);
            const sp = splitFilePath(ed.path);
            const lm = langTagMeta(ed.path);
            const active = hoveredPath === ed.path;
            const dimmed = Boolean(hoveredPath) && !active;
            return (
              <g
                key={`imp-${ed.path}`}
                transform={`translate(${rightX}, ${ny})`}
                opacity={dimmed ? 0.45 : 1}
                style={{ transition: 'opacity 160ms ease' }}
                onMouseEnter={() => setHoveredPath(ed.path)}
                onMouseLeave={() => setHoveredPath('')}
                onClick={() => onSelectFile(ed.path)}
                className="cursor-pointer"
              >
                <rect
                  width={nodeW}
                  height={nodeH}
                  rx={9}
                  fill="var(--bg-surface-solid)"
                  stroke={active ? 'var(--accent-indigo)' : 'var(--border-subtle)'}
                  strokeWidth={active ? 1.6 : 1.1}
                  className="cg-card-shadow"
                  style={{ transition: 'stroke 150ms ease' }}
                />
                <circle cx={12} cy={17} r={3} fill={lm.dot} />
                <text x={20} y={20} fill="var(--text-main)" fontSize="12" fontWeight="600" className="font-code">
                  {truncateMiddle(sp.base, 21)}
                </text>
                <text x={12} y={36} fill="var(--text-muted)" fontSize="10.5" className="font-code">
                  {truncateMiddle(sp.dir || '(root)', 18)}
                </text>
                <text x={nodeW - 9} y={36} textAnchor="end" fill="var(--accent-indigo)" fontSize="10">
                  {formatEvidence(ed.kinds)}
                </text>
              </g>
            );
          })
        )}

        {extraImports > 0 && (
          <g transform={`translate(${rightX}, ${rightStartY + imports.length * (nodeH + gapY)})`}>
            <rect width={nodeW} height={34} rx={8} fill="var(--bg-surface-solid)" stroke="var(--border-subtle)" />
            <text x={nodeW / 2} y={21} textAnchor="middle" fill="var(--text-muted)" fontSize="11">
              其余 +{extraImports} 个依赖见右侧面板
            </text>
          </g>
        )}
      </svg>
    </div>
  );
}

export function CodeGraphTab({
  workspaceId,
  cgOverview,
  cgLoading,
  cgIndexing,
  onReindex,
  searchQuery,
  setSearchQuery,
  searchLang,
  setSearchLang,
  activeModule,
  setActiveModule,
  searchResult,
  searching,
  searchError,
  languageEntries,
  selectedFilePath,
  fileDetail,
  loadingFileDetail,
  onSelectFile,
  onOpenFileHistory,
  initialFile,
  leadingSlot,
}: {
  workspaceId: string;
  cgOverview: CodeGraphOverview | null;
  cgLoading: boolean;
  cgIndexing: boolean;
  onReindex: (force?: boolean) => void;
  searchQuery: string;
  setSearchQuery: (q: string) => void;
  searchLang: string;
  setSearchLang: (lang: string) => void;
  activeModule: string;
  setActiveModule: (mod: string) => void;
  searchResult: CodeSearchResult | null;
  searching: boolean;
  searchError: string;
  languageEntries: [string, number][];
  selectedFilePath: string;
  fileDetail: CodeFileDetail | null;
  loadingFileDetail: boolean;
  onSelectFile: (path: string) => void;
  onOpenFileHistory: (path: string) => void;
  initialFile?: { path: string; nonce: number } | null;
  leadingSlot?: React.ReactNode;
}) {
  const reduced = useReducedMotion();
  const [centerMode, setCenterMode] = useState<CenterStageMode>('graph');
  const [codeJump, setCodeJump] = useState<CodeJumpTarget | null>(null);
  const [graphLens, setGraphLens] = useState<GraphLens>('architecture');
  const [graphZoom, setGraphZoom] = useState<number>(1);
  const [toolSubMode, setToolSubMode] = useState<ToolSubMode>('pack');
  const [inspectorTab, setInspectorTab] = useState<InspectorTab>('structure');
  const [showIndexMeta, setShowIndexMeta] = useState(false);
  const indexPopoverRef = useRef<HTMLDivElement>(null);

  // Contrasted Left Code Directory Explorer & Progressive Right Inspector state
  const [treeOpen, setTreeOpen] = useState(true);
  const [allDirsExpanded, setAllDirsExpanded] = useState(false);
  const [inspectorOpen, setInspectorOpen] = useState<boolean>(
    () => localStorage.getItem('devgent-code-inspector') === '1'
  );
  const [darkTree, setDarkTree] = useState<boolean>(() => localStorage.getItem('devgent-dark-code-tree') === '1');
  const [catalog, setCatalog] = useState<CodeFileCatalog | null>(null);
  const [treeFilter, setTreeFilter] = useState('');
  const [expandedDirs, setExpandedDirs] = useState<Record<string, boolean>>({});

  // Progressive disclosure inside lists
  const [expandedModule, setExpandedModule] = useState<string>('');
  const [symbolFilter, setSymbolFilter] = useState('');
  const [showAllSymbols, setShowAllSymbols] = useState(false);
  const [showAllCallers, setShowAllCallers] = useState(false);
  const [showAllImports, setShowAllImports] = useState(false);

  useEffect(() => {
    localStorage.setItem('devgent-dark-code-tree', darkTree ? '1' : '0');
  }, [darkTree]);

  useEffect(() => {
    localStorage.setItem('devgent-code-inspector', inspectorOpen ? '1' : '0');
  }, [inspectorOpen]);

  useEffect(() => {
    if (!showIndexMeta) return;
    const onDown = (e: MouseEvent) => {
      if (indexPopoverRef.current && !indexPopoverRef.current.contains(e.target as Node)) {
        setShowIndexMeta(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setShowIndexMeta(false);
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [showIndexMeta]);

  // Load full indexed file catalog for the directory explorer whenever overview refreshes
  useEffect(() => {
    if (!workspaceId || !cgOverview || cgOverview.indexed_files === 0) {
      setCatalog(null);
      return;
    }
    let alive = true;
    api
      .codeGraphFiles(workspaceId, false)
      .then((res) => {
        if (!alive) return;
        setCatalog(res);
      })
      .catch(() => {
        if (!alive) return;
        setCatalog(null);
      });
    return () => {
      alive = false;
    };
  }, [workspaceId, cgOverview?.indexed_at, cgOverview?.indexed_files]);

  // Fallback to overview hubs + module top_files if catalog hasn't arrived yet
  const allIndexedFiles = useMemo<CodeFileSummary[]>(() => {
    if (catalog?.files?.length) return catalog.files;
    if (!cgOverview) return [];
    const map = new Map<string, CodeFileSummary>();
    for (const h of cgOverview.top_hubs) map.set(h.path, h);
    for (const m of cgOverview.modules) {
      for (const fp of m.top_files) {
        if (!map.has(fp)) {
          map.set(fp, {
            path: fp,
            module: m.name,
            language: Object.keys(m.languages || {})[0] || '',
            lines: 0,
            symbol_count: 0,
            in_degree: 0,
            out_degree: 0,
            rank: 0,
          });
        }
      }
    }
    return Array.from(map.values()).sort((a, b) => a.path.localeCompare(b.path));
  }, [catalog, cgOverview]);

  const directoryFilteredFiles = useMemo(() => {
    const q = treeFilter.trim().toLowerCase();
    return allIndexedFiles.filter((f) => {
      if (searchLang && f.language !== searchLang) return false;
      if (activeModule && f.module !== activeModule) return false;
      if (q && !f.path.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [allIndexedFiles, treeFilter, searchLang, activeModule]);

  const treeNodes = useMemo(() => buildCompactFileTree(directoryFilteredFiles), [directoryFilteredFiles]);

  // Initialize top-level directories expanded when tree first loads
  useEffect(() => {
    if (treeNodes.length === 0) return;
    setExpandedDirs((prev) => {
      if (Object.keys(prev).length > 0) return prev;
      const next: Record<string, boolean> = {};
      for (const d of collectAllDirPaths(treeNodes, 2)) {
        next[d] = true;
      }
      return next;
    });
  }, [treeNodes]);

  // Auto-reveal ancestor directories whenever selectedFilePath changes
  useEffect(() => {
    setSymbolFilter('');
    setShowAllSymbols(false);
    setShowAllCallers(false);
    setShowAllImports(false);
    if (!selectedFilePath) return;
    const parts = selectedFilePath.split('/');
    if (parts.length <= 1) {
      setExpandedDirs((prev) => ({ ...prev, __root__: true }));
      return;
    }
    setExpandedDirs((prev) => {
      const next = { ...prev };
      let acc = '';
      for (let i = 0; i < parts.length - 1; i++) {
        acc = acc ? `${acc}/${parts[i]}` : parts[i];
        next[acc] = true;
      }
      return next;
    });
  }, [selectedFilePath]);

  const toggleAllDirs = (expand: boolean) => {
    if (!expand) {
      setExpandedDirs({});
      return;
    }
    const next: Record<string, boolean> = {};
    for (const p of collectAllDirPaths(treeNodes, 99)) {
      next[p] = true;
    }
    setExpandedDirs(next);
  };

  const filteredModules = useMemo(() => {
    const mods = cgOverview?.modules ?? [];
    return mods.filter((m) => !searchLang || (m.languages && m.languages[searchLang] > 0));
  }, [cgOverview, searchLang]);

  const filteredHubs = useMemo(() => {
    const hubs = cgOverview?.top_hubs ?? [];
    return hubs.filter(
      (h) => (!searchLang || h.language === searchLang) && (!activeModule || h.module === activeModule)
    );
  }, [cgOverview, searchLang, activeModule]);

  const filteredSymbols = useMemo(() => {
    const syms = fileDetail?.symbols ?? [];
    const q = symbolFilter.trim().toLowerCase();
    if (!q) return syms;
    return syms.filter((s) => s.name.toLowerCase().includes(q) || s.kind.toLowerCase().includes(q));
  }, [fileDetail, symbolFilter]);

  const incomingEdges: CodeEdgeLink[] = useMemo(() => {
    if (!fileDetail) return [];
    if (fileDetail.incoming_details?.length) return fileDetail.incoming_details;
    return fileDetail.imported_by.map((fp) => ({
      path: fp,
      kinds: fileDetail.incoming_evidence?.[fp] ?? [],
      confidence: 0,
      tier: '',
    }));
  }, [fileDetail]);

  const outgoingEdges: CodeEdgeLink[] = useMemo(() => {
    if (!fileDetail) return [];
    if (fileDetail.outgoing_details?.length) return fileDetail.outgoing_details;
    return fileDetail.imports.map((fp) => ({
      path: fp,
      kinds: fileDetail.outgoing_evidence?.[fp] ?? [],
      confidence: 0,
      tier: '',
    }));
  }, [fileDetail]);

  const statusMeta = searchResult || cgOverview;
  const isSearching = searchQuery.trim().length > 0;
  const staleConstraintCount = (fileDetail?.constraints ?? []).filter((c) => c.stale).length;
  const isFilteringTree = treeFilter.trim().length > 0;

  const openFileInCodePreview = (path: string, line?: number, endLine?: number) => {
    onSelectFile(path);
    setSearchQuery('');
    setCenterMode('code');
    if (line && line > 0) {
      setCodeJump({ line, endLine, nonce: Date.now() });
    } else {
      setCodeJump(null);
    }
  };

  const handleTreeFileClick = (path: string) => {
    if (centerMode === 'graph') {
      onSelectFile(path);
      setSearchQuery('');
      setGraphLens('ego');
      return;
    }
    openFileInCodePreview(path);
  };

  useEffect(() => {
    if (initialFile?.path) {
      openFileInCodePreview(initialFile.path);
    }
  }, [initialFile?.nonce]);

  const renderTreeDir = (dir: TreeDirNode, depth: number) => {
    const isExpanded = isFilteringTree || Boolean(expandedDirs[dir.fullPath]);
    return (
      <div key={dir.fullPath}>
        <button
          type="button"
          onClick={() => {
            setExpandedDirs((prev) => ({
              ...prev,
              [dir.fullPath]: !isExpanded,
            }));
            if (centerMode === 'graph' && cgOverview?.modules?.some((m) => m.name === dir.fullPath)) {
              setGraphLens('architecture');
            }
          }}
          style={{ paddingLeft: `${8 + depth * 13}px` }}
          className="w-full pr-2.5 py-1 text-left flex items-center justify-between gap-1.5 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
        >
          <span className="min-w-0 flex items-center gap-1.5">
            <ChevronRight
              className={`w-3.5 h-3.5 text-[var(--text-muted)] shrink-0 transition-transform duration-150 ${
                isExpanded ? 'rotate-90 text-[var(--accent-primary)]' : ''
              }`}
            />
            {isExpanded ? (
              <FolderOpen className="w-3.5 h-3.5 text-[var(--accent-primary)] opacity-85 shrink-0" />
            ) : (
              <Folder className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
            )}
            <span className="font-code text-[12.5px] font-medium truncate">{dir.name}</span>
          </span>
          <span className="text-[11px] font-mono-num text-[var(--text-muted)] shrink-0">{dir.fileCount}</span>
        </button>

        {isExpanded && (
          <div className="relative group/branch">
            <span
              aria-hidden="true"
              style={{ left: `${14 + depth * 13}px` }}
              className="pointer-events-none absolute top-0.5 bottom-1 w-px bg-[var(--border-subtle)] group-hover/branch:bg-[var(--border-bright)] transition-colors"
            />
            {dir.dirs.map((sub) => renderTreeDir(sub, depth + 1))}
            {dir.files.map((f) => {
              const active = selectedFilePath === f.path;
              const baseName = f.path.includes('/') ? f.path.slice(f.path.lastIndexOf('/') + 1) : f.path;
              const lm = langTagMeta(f.path, f.language);
              return (
                <button
                  key={f.path}
                  type="button"
                  onClick={() => handleTreeFileClick(f.path)}
                  title={`${f.path} (${f.lines} 行 · ${f.symbol_count} 符号 · 被引 ${f.in_degree})`}
                  style={{ paddingLeft: `${22 + depth * 13}px` }}
                  className={`w-full pr-2.5 py-1 text-left flex items-center justify-between gap-1.5 rounded-md transition-colors cursor-pointer ${
                    active
                      ? 'bg-[var(--bg-surface-solid)] text-[var(--text-main)] font-medium shadow-[0_1px_2px_rgba(0,0,0,0.08)] ring-1 ring-[var(--accent-border)]'
                      : 'text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                  }`}
                >
                  <span className="min-w-0 flex items-center gap-1.5">
                    <span className={`font-code text-[9.5px] font-semibold w-6 shrink-0 ${lm.cls}`}>{lm.tag}</span>
                    <span className="font-code text-[12.5px] truncate">{baseName}</span>
                  </span>
                  {f.in_degree >= 2 && (
                    <span className="text-[10.5px] font-mono-num text-[var(--text-muted)] shrink-0">
                      ←{f.in_degree}
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        )}
      </div>
    );
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-2.5 overflow-hidden">
      {/* Compact Top Command Bar (30px precision instrument grid, flush-left aligned with 3-pane workbench) */}
      <div className="shrink-0 flex flex-wrap items-center gap-2 px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)]">
        {leadingSlot && (
          <>
            {leadingSlot}
            <span className="h-4 w-[1px] bg-[var(--border-subtle)] mx-0.5 shrink-0" />
          </>
        )}

        <div className="relative flex-1 min-w-[200px]">
          <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="搜索符号、文件或关键词..."
            className="field-input w-full h-[30px] pl-8 pr-8 py-0 text-[12.5px] font-code"
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => setSearchQuery('')}
              aria-label="清空搜索"
              className="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--text-muted)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          )}
        </div>

        {languageEntries.length > 0 && (
          <AetherSelect
            size="sm"
            ariaLabel="按语言筛选"
            value={searchLang}
            onChange={setSearchLang}
            menuMinWidth={160}
            options={[
              { value: '', label: '全部语言' },
              ...languageEntries.map(([lang, cnt]) => ({
                value: lang,
                label: lang,
                badge: String(cnt),
              })),
            ]}
          />
        )}

        {activeModule && (
          <button
            type="button"
            onClick={() => setActiveModule('')}
            className="px-2 py-1 rounded-lg bg-[var(--accent-soft)] border border-[var(--accent-border)] text-[var(--accent-primary)] text-[12px] font-code flex items-center gap-1.5 cursor-pointer"
          >
            <span>模块: {activeModule}</span>
            <X className="w-3 h-3" />
          </button>
        )}

        <div ref={indexPopoverRef} className="relative flex items-center gap-1 ml-auto shrink-0">
          {cgOverview && (
            <button
              type="button"
              onClick={() => setShowIndexMeta((v) => !v)}
              title="查看 AST 索引基线、Commit 版本与跳过统计"
              className={`h-[30px] px-2.5 rounded-lg border text-[11.5px] font-mono-num inline-flex items-center gap-1.5 transition-colors cursor-pointer ${
                statusMeta?.truncated
                  ? 'border-amber-500/40 bg-amber-500/10 text-amber-400'
                  : showIndexMeta
                    ? 'border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--text-main)]'
                    : 'border-transparent hover:border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
              }`}
            >
              <span className={`w-1.5 h-1.5 rounded-full ${statusMeta?.truncated ? 'bg-amber-400' : 'bg-emerald-500'}`} />
              <span>{cgOverview.indexed_files.toLocaleString()} 文件</span>
            </button>
          )}
          <AppTooltip content="增量更新 AST 索引（按住 Shift 点击全量重建）" side="bottom">
            <button
              type="button"
              disabled={cgIndexing}
              onClick={(e) => onReindex(e.shiftKey)}
              className="btn-press h-[30px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--accent-border)] bg-[var(--bg-subtle)]/60 hover:bg-[var(--accent-soft)] text-[var(--text-sub)] hover:text-[var(--accent-primary)] text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer disabled:opacity-60"
            >
              <Sparkles className={`w-3.5 h-3.5 ${cgIndexing ? 'animate-spin text-[var(--accent-primary)]' : ''}`} />
              <span>{cgIndexing ? '索引中' : '索引'}</span>
            </button>
          </AppTooltip>

          {showIndexMeta && cgOverview && (
            <div className="absolute right-0 top-full mt-1.5 z-40 w-80 p-3 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] shadow-[0_14px_38px_rgba(0,0,0,0.28)] space-y-2.5 text-[12px]">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-[var(--text-main)]">AST 图谱索引状态</span>
                {statusMeta?.revision && (
                  <span className="px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] font-code text-[11px] text-[var(--accent-primary)]">
                    {statusMeta.revision.slice(0, 8)}
                  </span>
                )}
              </div>
              <div className="grid grid-cols-2 gap-1.5 font-mono-num text-[11.5px] text-[var(--text-sub)]">
                <div className="px-2 py-1.5 rounded-lg bg-[var(--bg-subtle)]/70">文件: <strong className="text-[var(--text-main)]">{cgOverview.indexed_files}</strong></div>
                <div className="px-2 py-1.5 rounded-lg bg-[var(--bg-subtle)]/70">符号: <strong className="text-[var(--text-main)]">{cgOverview.total_symbols}</strong></div>
                <div className="px-2 py-1.5 rounded-lg bg-[var(--bg-subtle)]/70">代码行: <strong className="text-[var(--text-main)]">{cgOverview.total_lines.toLocaleString()}</strong></div>
                <div className="px-2 py-1.5 rounded-lg bg-[var(--bg-subtle)]/70">依赖边: <strong className="text-[var(--text-main)]">{cgOverview.total_edges}</strong></div>
              </div>
              {statusMeta?.checked_at && (
                <div className="text-[11.5px] font-mono-num text-[var(--text-muted)]">
                  检查于 {new Date(statusMeta.checked_at).toLocaleString()}
                </div>
              )}
              {statusMeta?.skipped && Object.keys(statusMeta.skipped).length > 0 && (
                <div className="flex flex-wrap gap-1.5 pt-1 border-t border-[var(--border-subtle)]">
                  {Object.entries(statusMeta.skipped).map(([k, count]) => (
                    <span key={k} className="px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] text-[10.5px] font-mono-num text-[var(--text-muted)]">
                      {skipLabels[k] ?? k} {count}
                    </span>
                  ))}
                </div>
              )}
              <div className="pt-1.5 border-t border-[var(--border-subtle)] flex items-center gap-2">
                <button
                  type="button"
                  disabled={cgIndexing}
                  onClick={() => {
                    setShowIndexMeta(false);
                    onReindex(false);
                  }}
                  className="flex-1 py-1.5 rounded-lg bg-[var(--accent-soft)] text-[var(--accent-primary)] font-medium hover:brightness-110 transition cursor-pointer"
                >
                  增量扫描
                </button>
                <button
                  type="button"
                  disabled={cgIndexing}
                  onClick={() => {
                    setShowIndexMeta(false);
                    onReindex(true);
                  }}
                  className="flex-1 py-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] transition cursor-pointer"
                >
                  全量重建
                </button>
              </div>
            </div>
          )}
        </div>
      </div>

      {/* Unified 3-Pane IDE Workbench: [Contrasted Directory Tree] | [Visual Graph & Tools] | [File Inspector] */}
      <div className="flex-1 min-h-0 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)] flex flex-col lg:flex-row overflow-hidden">
        {/* PANE 1: High-Contrast Code Directory Explorer Rail */}
        {treeOpen && (
          <aside
            className={`w-full lg:w-[252px] xl:w-[272px] max-h-[240px] lg:max-h-none shrink-0 bg-[var(--bg-tree)] border-b lg:border-b-0 lg:border-r border-[var(--border-subtle)] flex flex-col overflow-hidden ${
              darkTree ? 'dark-code-tree' : ''
            }`}
          >
            <div className="shrink-0 px-3 h-9 border-b border-[var(--border-subtle)]/80 flex items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 min-w-0">
                <FolderOpen className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />
                <span className="text-[12.5px] font-semibold text-[var(--text-main)] truncate">目录</span>
                <span className="text-[11px] font-mono-num text-[var(--text-muted)]">
                  {directoryFilteredFiles.length}
                </span>
              </div>

              <div className="flex items-center gap-0.5 shrink-0">
                <AppTooltip content={allDirsExpanded ? '折叠全部目录' : '展开全部目录'} side="bottom">
                  <button
                    type="button"
                    onClick={() => {
                      const next = !allDirsExpanded;
                      setAllDirsExpanded(next);
                      toggleAllDirs(next);
                    }}
                    className="p-1 rounded text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                  >
                    {allDirsExpanded ? (
                      <ChevronsDownUp className="w-3.5 h-3.5" />
                    ) : (
                      <ChevronsUpDown className="w-3.5 h-3.5" />
                    )}
                  </button>
                </AppTooltip>
                <AppTooltip
                  content={darkTree ? '切换为浅色目录' : '切换为深色目录'}
                  side="bottom"
                >
                  <button
                    type="button"
                    onClick={() => setDarkTree((v) => !v)}
                    className={`p-1 rounded transition-colors cursor-pointer ${
                      darkTree
                        ? 'text-amber-300 bg-white/10'
                        : 'text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                    }`}
                  >
                    {darkTree ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
                  </button>
                </AppTooltip>
                <AppTooltip content="收起左侧目录" side="bottom">
                  <button
                    type="button"
                    onClick={() => setTreeOpen(false)}
                    className="p-1 rounded text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                  >
                    <PanelLeftClose className="w-3.5 h-3.5" />
                  </button>
                </AppTooltip>
              </div>
            </div>

            {allIndexedFiles.length > 6 && (
              <div className="shrink-0 px-2.5 py-1.5 border-b border-[var(--border-subtle)]/70">
                <div className="relative">
                  <Search className="w-3 h-3 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    value={treeFilter}
                    onChange={(e) => setTreeFilter(e.target.value)}
                    placeholder="过滤目录或文件名..."
                    className="w-full pl-7 pr-6 py-1 rounded-md border border-[var(--border-subtle)] bg-[var(--input-bg)] text-[12px] font-code text-[var(--text-main)] placeholder:text-[var(--text-muted)] outline-none focus:border-[var(--accent-primary)]"
                  />
                  {treeFilter && (
                    <button
                      type="button"
                      onClick={() => setTreeFilter('')}
                      className="absolute right-2 top-1/2 -translate-y-1/2 text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                    >
                      <X className="w-3 h-3" />
                    </button>
                  )}
                </div>
              </div>
            )}

            <div className="flex-1 min-h-0 overflow-y-auto p-1.5 space-y-0.5">
              {treeNodes.length === 0 ? (
                <div className="py-8 text-center text-[12px] text-[var(--text-muted)]">
                  {cgOverview?.indexed_files ? '无匹配目录文件' : '等待索引建立...'}
                </div>
              ) : (
                treeNodes.map((node) => renderTreeDir(node, 0))
              )}
            </div>
          </aside>
        )}

        {/* PANE 2: Center Visual Graph / Modules / Context Tools Stage */}
        <div className="flex-1 min-w-0 flex flex-col min-h-0 overflow-hidden bg-[var(--bg-surface-solid)]">
          {isSearching ? (
            <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
              <div className="shrink-0 px-4 py-2 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-[13px]">
                  <span className="font-semibold text-[var(--text-main)]">检索结果</span>
                  <span className="font-mono-num text-[12px] text-[var(--text-muted)]">
                    {searching ? '检索中...' : `${searchResult?.total_hits ?? 0} 条命中`}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => {
                    setSearchQuery('');
                    setCenterMode('tools');
                    setToolSubMode('pack');
                  }}
                  className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                >
                  打包此上下文 →
                </button>
              </div>

              {searchResult?.suggested_keywords && searchResult.suggested_keywords.length > 0 && (
                <div className="shrink-0 px-4 py-1.5 border-b border-[var(--border-subtle)]/70 bg-[var(--bg-subtle)] flex items-center gap-2 flex-wrap text-[12px]">
                  <span className="text-[var(--text-muted)]">关联词</span>
                  {searchResult.suggested_keywords.map((kw) => (
                    <button
                      key={kw}
                      type="button"
                      onClick={() => setSearchQuery(kw)}
                      className="font-code text-[12px] px-1.5 py-0.5 rounded bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] text-[var(--text-sub)] hover:text-[var(--accent-primary)] transition-colors cursor-pointer"
                    >
                      {kw}
                    </button>
                  ))}
                </div>
              )}

              <div className="flex-1 min-h-0 overflow-y-auto divide-y divide-[var(--border-subtle)]/65">
                {searchError ? (
                  <div role="alert" className="p-5 text-[13px] text-rose-400">
                    {searchError}
                  </div>
                ) : !searching && (searchResult?.hits.length ?? 0) === 0 ? (
                  <div className="py-16 text-center text-[13px] text-[var(--text-muted)]">
                    未找到与「{searchQuery}」匹配的符号或代码片段
                  </div>
                ) : (
                  (searchResult?.hits ?? []).map((hit, idx) => {
                    const mk = matchKindText(hit.match_type);
                    const active = selectedFilePath === hit.path;
                    return (
                      <button
                        key={`${hit.path}:${hit.line}:${idx}`}
                        type="button"
                        onClick={() => openFileInCodePreview(hit.path, hit.line, hit.end_line)}
                        className={`w-full text-left px-4 py-2.5 transition-colors cursor-pointer space-y-1.5 ${
                          active ? 'bg-[var(--accent-soft)]/50' : 'hover:bg-[var(--bg-hover)]'
                        }`}
                      >
                        <div className="flex items-center justify-between gap-3">
                          <div className="min-w-0 flex items-center gap-2">
                            <span className={`text-[11px] font-medium px-1.5 py-0.2 rounded shrink-0 ${mk.cls}`}>
                              {mk.text}
                            </span>
                            {hit.symbol && (
                              <span className="font-code text-[12.5px] font-semibold text-[var(--text-main)] truncate">
                                {hit.symbol}
                              </span>
                            )}
                            <span className="font-code text-[12px] text-[var(--text-muted)] truncate">
                              {hit.path}:{hit.line}
                              {hit.end_line && hit.end_line > hit.line ? `–${hit.end_line}` : ''}
                            </span>
                          </div>
                          <span className="font-mono-num text-[11.5px] text-[var(--text-muted)] shrink-0">
                            {hit.confidence ? `${Math.round(hit.confidence * 100)}%` : hit.language}
                          </span>
                        </div>

                        {hit.why_matched && hit.why_matched.length > 0 && (
                          <div className="text-[11.5px] text-[var(--text-muted)] truncate">
                            {hit.why_matched.map(formatWhyReason).join(' · ')}
                          </div>
                        )}

                        {hit.snippet && (
                          <div className="font-code text-[12px] text-[var(--text-sub)] sunken-well rounded-md px-2.5 py-1.5 truncate">
                            {hit.snippet}
                          </div>
                        )}
                      </button>
                    );
                  })
                )}
              </div>
            </div>
          ) : (
            <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
              <div className="shrink-0 px-3 h-10 border-b border-[var(--border-subtle)]/80 bg-[var(--bg-surface-solid)] flex items-center justify-between gap-2 overflow-x-auto no-scrollbar">
                <div className="flex items-center gap-2 min-w-0">
                  {!treeOpen && (
                    <AppTooltip content="展开左侧代码目录" side="bottom">
                      <button
                        type="button"
                        onClick={() => setTreeOpen(true)}
                        className="p-1.5 rounded-lg text-[var(--text-sub)] hover:text-[var(--accent-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer shrink-0"
                      >
                        <PanelLeftOpen className="w-3.5 h-3.5" />
                      </button>
                    </AppTooltip>
                  )}
                  <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)]">
                    {(
                      [
                        { id: 'code' as CenterStageMode, label: '源码', icon: FileCode2 },
                        { id: 'graph' as CenterStageMode, label: '图谱', icon: Network },
                        { id: 'modules' as CenterStageMode, label: '模块', badge: filteredModules.length, icon: Layers },
                        { id: 'tools' as CenterStageMode, label: '上下文', icon: GitFork },
                        { id: 'table' as CenterStageMode, label: '库表', icon: Database },
                      ]
                    ).map((item) => {
                      const Icon = item.icon;
                      const active = centerMode === item.id;
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onClick={() => setCenterMode(item.id)}
                          className={`relative px-2.5 py-1 rounded-md text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer shrink-0 ${
                            active ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                          }`}
                        >
                          {active && (
                            <SlidingPill
                              layoutId="codegraph-stage-pill"
                              className="bg-[var(--bg-surface-solid)] border border-[var(--pill-active-border)] shadow-xs"
                            />
                          )}
                          <Icon className={`relative z-10 w-3.5 h-3.5 ${active ? 'text-[var(--accent-primary)]' : ''}`} />
                          <span className="relative z-10">{item.label}</span>
                          {item.badge !== undefined && item.badge > 0 && (
                            <span className="relative z-10 text-[10.5px] font-mono-num opacity-70">{item.badge}</span>
                          )}
                        </button>
                      );
                    })}
                  </div>
                </div>

                <div className="flex items-center gap-2 shrink-0">
                  {cgOverview && (centerMode === 'graph' || centerMode === 'modules') && (
                    <span className="text-[11.5px] font-mono-num text-[var(--text-muted)] hidden xl:inline">
                      {cgOverview.total_lines.toLocaleString()} 行 · {cgOverview.total_edges} 边
                    </span>
                  )}
                  <AppTooltip content={inspectorOpen ? '收起文件检查器' : '展开符号大纲与影响分析'} side="bottom">
                    <button
                      type="button"
                      onClick={() => setInspectorOpen((v) => !v)}
                      className={`h-[28px] px-2.5 rounded-lg border text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer ${
                        inspectorOpen
                          ? 'border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                          : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)]'
                      }`}
                    >
                      {inspectorOpen ? (
                        <PanelRightClose className="w-3.5 h-3.5" />
                      ) : (
                        <PanelRightOpen className="w-3.5 h-3.5" />
                      )}
                      <span>检查器</span>
                      {fileDetail && (fileDetail.symbols.length + incomingEdges.length + outgoingEdges.length > 0 || staleConstraintCount > 0) && (
                        <span
                          className={`text-[10.5px] font-mono-num px-1.5 py-0.2 rounded-full ${
                            staleConstraintCount > 0
                              ? 'bg-amber-500/15 text-amber-500'
                              : 'bg-[var(--bg-subtle)] text-[var(--text-muted)]'
                          }`}
                        >
                          {fileDetail.symbols.length + incomingEdges.length + outgoingEdges.length}
                        </span>
                      )}
                    </button>
                  </AppTooltip>
                </div>
              </div>

              <div className="flex-1 min-h-0 overflow-hidden flex flex-col">
                {cgLoading && !cgOverview ? (
                  <div className="p-4 space-y-2.5">
                    <div className="h-12 rounded-xl shimmer-skeleton" />
                    <div className="h-44 rounded-xl shimmer-skeleton" />
                  </div>
                ) : !cgOverview || cgOverview.indexed_files === 0 ? (
                  <div className="flex-1 flex flex-col items-center justify-center py-16 text-center space-y-3">
                    <Network className="w-8 h-8 text-[var(--text-muted)] opacity-50" />
                    <div className="text-[13.5px] text-[var(--text-sub)]">尚未建立代码图谱索引</div>
                    <button
                      type="button"
                      onClick={() => onReindex(true)}
                      className="btn-press cta-primary px-4 py-1.5 rounded-lg text-[13px] cursor-pointer"
                    >
                      立即解析多语言 AST 图谱
                    </button>
                  </div>
                ) : centerMode === 'code' ? (
                  <CodeFileViewer
                    workspaceId={workspaceId}
                    filePath={selectedFilePath}
                    jumpTarget={codeJump}
                  />
                ) : centerMode === 'graph' ? (
                  <div className="relative flex-1 min-h-0 flex flex-col overflow-hidden graph-canvas-bg">
                    {/* Figma / Supabase Style Floating Frosted-Glass Canvas HUD */}
                    <div className="pointer-events-none absolute top-2.5 inset-x-3 z-20 flex items-center justify-between gap-2 flex-wrap">
                      <div className="pointer-events-auto inline-flex items-center p-0.5 rounded-full border border-[var(--border-subtle)]/90 bg-[var(--bg-surface-solid)]/85 backdrop-blur-md shadow-[0_2px_10px_rgba(0,0,0,0.08)]">
                        <button
                          type="button"
                          onClick={() => setGraphLens('architecture')}
                          className={`relative px-2.5 py-1 rounded-full text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer ${
                            graphLens === 'architecture'
                              ? 'text-[var(--accent-primary)] font-semibold'
                              : 'text-[var(--text-sub)] hover:text-[var(--text-main)]'
                          }`}
                        >
                          {graphLens === 'architecture' && (
                            <SlidingPill layoutId="cg-lens-pill" className="bg-[var(--accent-soft)] !rounded-full" />
                          )}
                          <Layers className="relative z-10 w-3 h-3" />
                          <span className="relative z-10">模块架构拓扑</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => setGraphLens('ego')}
                          className={`relative px-2.5 py-1 rounded-full text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer ${
                            graphLens === 'ego'
                              ? 'text-[var(--accent-primary)] font-semibold'
                              : 'text-[var(--text-sub)] hover:text-[var(--text-main)]'
                          }`}
                        >
                          {graphLens === 'ego' && (
                            <SlidingPill layoutId="cg-lens-pill" className="bg-[var(--accent-soft)] !rounded-full" />
                          )}
                          <GitFork className="relative z-10 w-3 h-3" />
                          <span className="relative z-10">文件上下游链路</span>
                        </button>
                      </div>

                      <div className="pointer-events-auto inline-flex items-center gap-2.5 px-2.5 py-1 rounded-full border border-[var(--border-subtle)]/90 bg-[var(--bg-surface-solid)]/85 backdrop-blur-md shadow-[0_2px_10px_rgba(0,0,0,0.08)]">
                        <div className="hidden sm:flex items-center gap-2.5 text-[11.5px] text-[var(--text-muted)]">
                          <span className="inline-flex items-center gap-1">
                            <span className="w-2 h-0.5 bg-emerald-500 inline-block rounded" /> 上游
                          </span>
                          <span className="inline-flex items-center gap-1">
                            <span className="w-2 h-0.5 bg-indigo-500 inline-block rounded" /> 下游
                          </span>
                          <span className="h-3 w-[1px] bg-[var(--border-subtle)]" />
                        </div>
                        <div className="inline-flex items-center gap-1 text-[11.5px] font-mono-num">
                          <button
                            type="button"
                            onClick={() => setGraphZoom((z) => Math.max(0.7, Math.round((z - 0.12) * 100) / 100))}
                            className="w-5 h-5 rounded-full hover:bg-[var(--bg-hover)] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center justify-center cursor-pointer"
                            title="缩小"
                          >
                            −
                          </button>
                          <span className="min-w-[38px] text-center text-[var(--text-sub)]">
                            <AnimatedNumber value={Math.round(graphZoom * 100)} />%
                          </span>
                          <button
                            type="button"
                            onClick={() => setGraphZoom((z) => Math.min(1.45, Math.round((z + 0.12) * 100) / 100))}
                            className="w-5 h-5 rounded-full hover:bg-[var(--bg-hover)] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center justify-center cursor-pointer"
                            title="放大"
                          >
                            +
                          </button>
                          {graphZoom !== 1 && (
                            <button
                              type="button"
                              onClick={() => setGraphZoom(1)}
                              className="w-5 h-5 rounded-full hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-main)] flex items-center justify-center cursor-pointer"
                              title="重置缩放"
                            >
                              <RotateCcw className="w-3 h-3" />
                            </button>
                          )}
                        </div>
                      </div>
                    </div>

                    <div className="flex-1 min-h-0 overflow-hidden">
                      <AnimatePresence mode="wait" initial={false}>
                        {graphLens === 'architecture' ? (
                          <motion.div
                            key="lens-architecture"
                            initial={reduced ? false : { opacity: 0, scale: 0.985 }}
                            animate={{ opacity: 1, scale: 1 }}
                            exit={reduced ? undefined : { opacity: 0, scale: 0.985 }}
                            transition={{ duration: 0.16, ease: EASE_OUT_EXPO }}
                            className="w-full h-full"
                          >
                            <ModuleTopologyCanvas
                              modules={filteredModules}
                              edges={cgOverview.module_edges ?? []}
                              activeModule={activeModule}
                              selectedFilePath={selectedFilePath}
                              zoom={graphZoom}
                              onSelectModule={setActiveModule}
                              onInspectTopFile={(fp, toEgo) => {
                                onSelectFile(fp);
                                if (toEgo) setGraphLens('ego');
                              }}
                            />
                          </motion.div>
                        ) : (
                          <motion.div
                            key={`lens-ego-${fileDetail?.path || 'none'}`}
                            initial={reduced ? false : { opacity: 0, scale: 0.985 }}
                            animate={{ opacity: 1, scale: 1 }}
                            exit={reduced ? undefined : { opacity: 0, scale: 0.985 }}
                            transition={{ duration: 0.16, ease: EASE_OUT_EXPO }}
                            className="w-full h-full"
                          >
                            <FileEgoGraphCanvas
                              fileDetail={fileDetail}
                              incomingEdges={incomingEdges}
                              outgoingEdges={outgoingEdges}
                              zoom={graphZoom}
                              onSelectFile={onSelectFile}
                            />
                          </motion.div>
                        )}
                      </AnimatePresence>
                    </div>
                  </div>
                ) : centerMode === 'modules' ? (
                  <div className="flex-1 min-h-0 overflow-y-auto divide-y divide-[var(--border-subtle)]/65">
                    {/* Section A: Architectural Modules */}
                    <div className="px-4 py-1.5 text-[11.5px] font-medium text-[var(--text-muted)] bg-[var(--bg-subtle)] flex items-center justify-between">
                      <span>模块职责与耦合度</span>
                      <span className="font-mono-num">文件 · 符号 · 依赖 / 被引</span>
                    </div>
                    {filteredModules.map((mod) => {
                      const isExpanded = expandedModule === mod.name;
                      const isFiltered = activeModule === mod.name;
                      const totalCoupling = mod.depends_on.length + mod.used_by.length;
                      const outPct = totalCoupling > 0 ? Math.round((mod.depends_on.length / totalCoupling) * 100) : 0;
                      const inPct = totalCoupling > 0 ? 100 - outPct : 0;
                      return (
                        <div key={mod.name} className={isFiltered ? 'bg-[var(--accent-soft)]/30' : ''}>
                          <button
                            type="button"
                            onClick={() => setExpandedModule(isExpanded ? '' : mod.name)}
                            className="w-full px-4 py-2.5 text-left hover:bg-[var(--bg-hover)] transition-colors flex items-center justify-between gap-3 cursor-pointer"
                          >
                            <div className="min-w-0 flex items-center gap-2">
                              <ChevronRight
                                className={`w-3.5 h-3.5 shrink-0 transition-transform duration-150 ${
                                  isExpanded
                                    ? 'rotate-90 text-[var(--accent-primary)]'
                                    : 'text-[var(--text-muted)]'
                                }`}
                              />
                              <span className="font-code text-[12.5px] font-medium text-[var(--text-main)] truncate">
                                {mod.name}
                              </span>
                            </div>
                            <div className="shrink-0 flex items-center gap-4 text-[12px] font-mono-num text-[var(--text-muted)]">
                              <span>
                                {mod.files} 文件 · {mod.symbols} 符号
                              </span>
                              <div className="hidden sm:flex flex-col items-end gap-1 w-24">
                                <span className="text-[11.5px]">
                                  <span className="text-indigo-400">→{mod.depends_on.length}</span>
                                  <span className="mx-1 opacity-50">·</span>
                                  <span className="text-emerald-500">←{mod.used_by.length}</span>
                                </span>
                                <div className="w-16 h-[2.5px] rounded-full bg-[var(--bg-elevated)] overflow-hidden flex">
                                  {outPct > 0 && <span className="h-full bg-indigo-400/85" style={{ width: `${outPct}%` }} />}
                                  {inPct > 0 && <span className="h-full bg-emerald-500/85" style={{ width: `${inPct}%` }} />}
                                </div>
                              </div>
                            </div>
                          </button>

                          <AnimatePresence initial={false}>
                          {isExpanded && (
                            <motion.div
                              initial={reduced ? false : { height: 0, opacity: 0 }}
                              animate={{ height: 'auto', opacity: 1 }}
                              exit={reduced ? undefined : { height: 0, opacity: 0 }}
                              transition={{ duration: 0.18, ease: EASE_OUT_EXPO }}
                              className="overflow-hidden"
                            >
                            <div className="px-4 pb-3 pt-1.5 pl-9 space-y-2 bg-[var(--bg-subtle)]">
                              <div className="flex flex-wrap items-center justify-between gap-2 text-[12px]">
                                <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[var(--text-sub)] font-code">
                                  {mod.depends_on.length > 0 && (
                                    <span>依赖：{mod.depends_on.slice(0, 5).join('、')}</span>
                                  )}
                                  {mod.used_by.length > 0 && (
                                    <span className="text-emerald-400">
                                      被引：{mod.used_by.slice(0, 5).join('、')}
                                    </span>
                                  )}
                                </div>
                                <button
                                  type="button"
                                  onClick={() => setActiveModule(isFiltered ? '' : mod.name)}
                                  className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer shrink-0"
                                >
                                  {isFiltered ? '取消限定' : '在目录树中限定此模块'}
                                </button>
                              </div>

                              {mod.top_files.length > 0 && (
                                <div className="divide-y divide-[var(--border-subtle)]/60 rounded-lg border border-[var(--border-subtle)] overflow-hidden bg-[var(--bg-surface-solid)]">
                                  {mod.top_files.slice(0, 6).map((fp) => {
                                    const active = selectedFilePath === fp;
                                    return (
                                      <button
                                        key={fp}
                                        type="button"
                                        onClick={() => onSelectFile(fp)}
                                        className={`w-full px-3 py-1.5 text-left font-code text-[12px] transition-colors flex items-center justify-between gap-2 cursor-pointer ${
                                          active
                                            ? 'bg-[var(--accent-soft)] text-[var(--accent-primary)] font-medium'
                                            : 'text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                                        }`}
                                      >
                                        <span className="truncate">{fp}</span>
                                        <span className="text-[11.5px] text-[var(--text-muted)] shrink-0">检视 →</span>
                                      </button>
                                    );
                                  })}
                                </div>
                              )}
                            </div>
                            </motion.div>
                          )}
                          </AnimatePresence>
                        </div>
                      );
                    })}

                    {/* Section B: Top PageRank Core Hubs */}
                    <div className="px-4 py-1.5 text-[11.5px] font-medium text-[var(--text-muted)] bg-[var(--bg-subtle)] flex items-center justify-between">
                      <span>核心结构枢纽（PageRank 中心度 Top 20）</span>
                      <span className="font-mono-num">符号 · 被引用 / 依赖</span>
                    </div>
                    {filteredHubs.slice(0, 20).map((hub) => {
                      const active = selectedFilePath === hub.path;
                      const lm = langTagMeta(hub.path, hub.language);
                      return (
                        <button
                          key={hub.path}
                          type="button"
                          onClick={() => onSelectFile(hub.path)}
                          className={`w-full px-4 py-2 text-left flex items-center justify-between gap-3 transition-colors cursor-pointer ${
                            active ? 'bg-[var(--accent-soft)]/45' : 'hover:bg-[var(--bg-hover)]'
                          }`}
                        >
                          <div className="min-w-0 flex items-center gap-2">
                            <span className={`font-code text-[10px] font-semibold w-6 shrink-0 ${lm.cls}`}>
                              {lm.tag}
                            </span>
                            <div className="min-w-0">
                              <div className="font-code text-[12.5px] text-[var(--text-main)] truncate">{hub.path}</div>
                              <div className="text-[11px] text-[var(--text-muted)] font-code">{hub.module}</div>
                            </div>
                          </div>
                          <div className="shrink-0 flex items-center gap-3 text-[12px] font-mono-num text-[var(--text-sub)]">
                            <span>{hub.symbol_count} 符号</span>
                            <span className="w-18 text-right text-[var(--text-muted)]">
                              ←{hub.in_degree} / →{hub.out_degree}
                            </span>
                          </div>
                        </button>
                      );
                    })}
                  </div>
                ) : centerMode === 'tools' ? (
                  <div className="flex-1 min-h-0 overflow-y-auto p-4 space-y-4">
                    <div className="flex items-center justify-between gap-2">
                      <SegmentedTabs
                        value={toolSubMode}
                        onChange={setToolSubMode}
                        items={[
                          { id: 'pack', label: 'Token 预算上下文包' },
                          { id: 'trace', label: '依赖 / 调用链追踪' },
                        ]}
                      />
                    </div>
                    <CodeIntelligenceWorkbench
                      workspaceId={workspaceId}
                      mode={toolSubMode}
                      selectedFilePath={selectedFilePath}
                      fileDetail={fileDetail}
                      initialQuery={searchQuery}
                      onSelectFile={onSelectFile}
                      onConstraintChanged={() => {
                        if (selectedFilePath) onSelectFile(selectedFilePath);
                      }}
                    />
                  </div>
                ) : (
                  <div className="flex-1 min-h-0 overflow-y-auto p-4">
                    <CodeIntelligenceWorkbench
                      workspaceId={workspaceId}
                      mode="table"
                      selectedFilePath={selectedFilePath}
                      fileDetail={fileDetail}
                      initialQuery={searchQuery}
                      onSelectFile={onSelectFile}
                      onConstraintChanged={() => {
                        if (selectedFilePath) onSelectFile(selectedFilePath);
                      }}
                    />
                  </div>
                )}
              </div>
            </div>
          )}
        </div>

        {/* PANE 3: Progressive On-Demand Single-File Inspector (Collapsed by Default for Canvas Breathing Room) */}
        <AnimatePresence initial={false}>
          {inspectorOpen && (
            <motion.aside
              key="code-inspector-pane"
              initial={reduced ? { opacity: 1 } : { opacity: 0, width: 0 }}
              animate={{ opacity: 1, width: 328 }}
              exit={reduced ? { opacity: 0 } : { opacity: 0, width: 0 }}
              transition={{ duration: 0.2, ease: EASE_OUT_EXPO }}
              className="shrink-0 border-t lg:border-t-0 lg:border-l border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] flex flex-col min-h-0 overflow-hidden"
            >
              {/* Unified Single-Row Inspector Header (Zero Duplicate File Bars) */}
              <div className="shrink-0 px-3 h-10 border-b border-[var(--border-subtle)]/80 flex items-center justify-between gap-2">
                <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)]">
                  {(
                    [
                      { id: 'structure' as InspectorTab, label: '结构' },
                      { id: 'impact' as InspectorTab, label: '影响' },
                    ]
                  ).map((t) => {
                    const active = inspectorTab === t.id;
                    return (
                      <button
                        key={t.id}
                        type="button"
                        onClick={() => setInspectorTab(t.id)}
                        className={`relative px-2.5 py-0.5 rounded-md text-[12px] font-medium transition-colors cursor-pointer ${
                          active ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                        }`}
                      >
                        {active && (
                          <SlidingPill
                            layoutId="code-inspector-tab"
                            className="bg-[var(--bg-surface-solid)] border border-[var(--pill-active-border)] shadow-xs"
                          />
                        )}
                        <span className="relative z-10">{t.label}</span>
                      </button>
                    );
                  })}
                </div>

                <div className="flex items-center gap-1 shrink-0">
                  {fileDetail && (
                    <>
                      <AppTooltip content="在画布中查看该文件依赖拓扑" side="bottom">
                        <button
                          type="button"
                          onClick={() => {
                            setSearchQuery('');
                            setCenterMode('graph');
                            setGraphLens('ego');
                          }}
                          className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--accent-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                        >
                          <GitFork className="w-3.5 h-3.5" />
                        </button>
                      </AppTooltip>
                      <AppTooltip content="查看文件提交历史" side="bottom">
                        <button
                          type="button"
                          onClick={() => onOpenFileHistory(fileDetail.path)}
                          className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--accent-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                        >
                          <History className="w-3.5 h-3.5" />
                        </button>
                      </AppTooltip>
                    </>
                  )}
                  <AppTooltip content="收起检查器" side="bottom">
                    <button
                      type="button"
                      onClick={() => setInspectorOpen(false)}
                      className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                    >
                      <X className="w-3.5 h-3.5" />
                    </button>
                  </AppTooltip>
                </div>
              </div>

              <div className="flex-1 min-h-0 overflow-y-auto p-3.5 space-y-4">
                {loadingFileDetail ? (
                  <div className="space-y-2.5">
                    <div className="h-8 rounded-lg shimmer-skeleton" />
                    <div className="h-24 rounded-lg shimmer-skeleton" />
                  </div>
                ) : !fileDetail ? (
                  <div className="h-full flex flex-col items-center justify-center text-center text-[12.5px] text-[var(--text-muted)] py-12">
                    <FileCode2 className="w-6 h-6 opacity-40 mb-2" />
                    选择文件查看结构与影响
                  </div>
                ) : inspectorTab === 'impact' ? (
                  <CodeIntelligenceWorkbench
                    workspaceId={workspaceId}
                    mode="impact"
                    selectedFilePath={selectedFilePath}
                    fileDetail={fileDetail}
                    initialQuery={searchQuery}
                    onSelectFile={onSelectFile}
                    onConstraintChanged={() => onSelectFile(fileDetail.path)}
                  />
                ) : (
                  <>
                    {/* Compact Single-Line Metric Strip */}
                    <div className="px-2.5 py-2 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)]/80 space-y-1">
                      <div className="font-code text-[12px] font-medium text-[var(--text-main)] truncate" title={fileDetail.path}>
                        {splitFilePath(fileDetail.path).base}
                      </div>
                      <div className="text-[11px] font-mono-num text-[var(--text-muted)] flex items-center gap-2 flex-wrap">
                        <span>{fileDetail.language}</span>
                        <span>·</span>
                        <span>{fileDetail.lines} 行</span>
                        <span>·</span>
                        <span>{fileDetail.symbols.length} 符号</span>
                        <span>·</span>
                        <span>被引 {incomingEdges.length}</span>
                        <span>·</span>
                        <span>依赖 {outgoingEdges.length}</span>
                      </div>
                    </div>

                    {staleConstraintCount > 0 && (
                      <div className="px-3 py-2 rounded-lg bg-amber-500/10 border border-amber-500/30 text-[12px] text-amber-400 flex items-center gap-1.5">
                        <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
                        有 {staleConstraintCount} 条架构规则已漂移，修改前请复核
                      </div>
                    )}

                    {/* Progressive Disclosure: Only Show Non-Empty AST / Dependency Sections */}
                    {fileDetail.symbols.length > 0 && (
                      <section className="space-y-1.5">
                        <div className="flex items-center justify-between gap-2">
                          <h3 className="text-[12px] font-semibold text-[var(--text-sub)]">
                            符号大纲{' '}
                            <span className="font-mono-num font-normal text-[var(--text-muted)]">
                              ({fileDetail.symbols.length})
                            </span>
                          </h3>
                          {fileDetail.symbols.length > 8 && (
                            <input
                              value={symbolFilter}
                              onChange={(e) => setSymbolFilter(e.target.value)}
                              placeholder="过滤..."
                              className="w-24 px-2 py-0.5 rounded-md bg-[var(--input-bg)] border border-[var(--border-subtle)] text-[11.5px] font-code text-[var(--text-main)] outline-none focus:border-[var(--accent-primary)]"
                            />
                          )}
                        </div>
                        <div className="divide-y divide-[var(--border-subtle)]/55 rounded-lg border border-[var(--border-subtle)] overflow-hidden bg-[var(--bg-subtle)]/40">
                          {(showAllSymbols ? filteredSymbols : filteredSymbols.slice(0, 10)).map((sym, idx) => {
                            const sb = symbolBadgeMeta(sym.kind);
                            return (
                              <button
                                key={`${sym.name}-${sym.line}-${idx}`}
                                type="button"
                                onClick={() => openFileInCodePreview(fileDetail.path, sym.line, sym.end_line)}
                                title={`跳转到第 ${sym.line} 行`}
                                className="w-full text-left px-2.5 py-1.5 space-y-0.5 hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                              >
                                <div className="flex items-center justify-between gap-2">
                                  <div className="min-w-0 flex items-center gap-1.5">
                                    <span
                                      className={`font-code text-[10px] font-semibold px-1.5 py-0.2 rounded shrink-0 ${sb.cls}`}
                                    >
                                      {sb.label}
                                    </span>
                                    <span className="font-code text-[12px] font-medium text-[var(--text-main)] truncate">
                                      {sym.name}
                                    </span>
                                  </div>
                                  <span className="font-mono-num text-[10.5px] text-[var(--text-muted)] shrink-0">
                                    L{sym.line}
                                  </span>
                                </div>
                              </button>
                            );
                          })}
                        </div>
                        {filteredSymbols.length > 10 && (
                          <button
                            type="button"
                            onClick={() => setShowAllSymbols((v) => !v)}
                            className="text-[11.5px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                          >
                            {showAllSymbols ? '收起' : `展开全部 ${filteredSymbols.length} 个符号`}
                          </button>
                        )}
                      </section>
                    )}

                    {incomingEdges.length > 0 && (
                      <section className="space-y-1.5">
                        <div className="flex items-center justify-between gap-2">
                          <h3 className="text-[12px] font-semibold text-[var(--text-sub)]">
                            上游被引用{' '}
                            <span className="font-mono-num font-normal text-[var(--text-muted)]">
                              ({incomingEdges.length})
                            </span>
                          </h3>
                          <button
                            type="button"
                            onClick={() => setInspectorTab('impact')}
                            className="text-[11.5px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                          >
                            影响分析 →
                          </button>
                        </div>
                        <div className="divide-y divide-[var(--border-subtle)]/55 rounded-lg border border-[var(--border-subtle)]/80 overflow-hidden">
                          {(showAllCallers ? incomingEdges : incomingEdges.slice(0, 6)).map((edge) => (
                            <button
                              key={edge.path}
                              type="button"
                              onClick={() => onSelectFile(edge.path)}
                              className="w-full px-2.5 py-1.5 text-left hover:bg-[var(--bg-hover)] transition-colors flex items-baseline justify-between gap-2 cursor-pointer"
                            >
                              <span className="font-code text-[12px] text-[var(--text-main)] truncate">{edge.path}</span>
                              <span className="font-mono-num text-[10.5px] text-[var(--text-muted)] shrink-0">
                                {formatEvidence(edge.kinds)}
                              </span>
                            </button>
                          ))}
                        </div>
                        {incomingEdges.length > 6 && (
                          <button
                            type="button"
                            onClick={() => setShowAllCallers((v) => !v)}
                            className="text-[11.5px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                          >
                            {showAllCallers ? '收起' : `其余 ${incomingEdges.length - 6} 个引用`}
                          </button>
                        )}
                      </section>
                    )}

                    {outgoingEdges.length > 0 && (
                      <section className="space-y-1.5">
                        <h3 className="text-[12px] font-semibold text-[var(--text-sub)]">
                          下游依赖{' '}
                          <span className="font-mono-num font-normal text-[var(--text-muted)]">
                            ({outgoingEdges.length})
                          </span>
                        </h3>
                        <div className="divide-y divide-[var(--border-subtle)]/55 rounded-lg border border-[var(--border-subtle)]/80 overflow-hidden">
                          {(showAllImports ? outgoingEdges : outgoingEdges.slice(0, 6)).map((edge) => (
                            <button
                              key={edge.path}
                              type="button"
                              onClick={() => onSelectFile(edge.path)}
                              className="w-full px-2.5 py-1.5 text-left hover:bg-[var(--bg-hover)] transition-colors flex items-baseline justify-between gap-2 cursor-pointer"
                            >
                              <span className="font-code text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] truncate">
                                {edge.path}
                              </span>
                              <span className="font-mono-num text-[10.5px] text-[var(--text-muted)] shrink-0">
                                {formatEvidence(edge.kinds)}
                              </span>
                            </button>
                          ))}
                        </div>
                        {outgoingEdges.length > 6 && (
                          <button
                            type="button"
                            onClick={() => setShowAllImports((v) => !v)}
                            className="text-[11.5px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                          >
                            {showAllImports ? '收起' : `其余 ${outgoingEdges.length - 6} 个依赖`}
                          </button>
                        )}
                      </section>
                    )}

                    {fileDetail.symbols.length === 0 && incomingEdges.length === 0 && outgoingEdges.length === 0 && (
                      <div className="py-4 text-center text-[12px] text-[var(--text-muted)]">
                        当前文件无 AST 符号或仓库内依赖边
                      </div>
                    )}

                    <ConstraintListPanel
                      workspaceId={workspaceId}
                      target={fileDetail.path}
                      targetType="file"
                      constraints={fileDetail.constraints ?? []}
                      onChanged={() => onSelectFile(fileDetail.path)}
                    />
                  </>
                )}
              </div>
            </motion.aside>
          )}
        </AnimatePresence>
      </div>
    </div>
  );
}

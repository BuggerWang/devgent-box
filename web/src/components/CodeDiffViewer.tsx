import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronRight,
  Columns2,
  FileCode2,
  History,
  Network,
  Rows2,
  ChevronsDownUp,
  ChevronsUpDown,
} from 'lucide-react';
import type { DiffFile, DiffHunk, DiffLine, StructuredDiff } from '../lib/api';
import { useToast } from './Primitives';
import { AnimatedNumber, MorphCopyIcon, SlidingPill } from './MotionCraft';

interface WordSegment {
  text: string;
  changed: boolean;
}

interface SplitRow {
  left?: DiffLine;
  right?: DiffLine;
  leftSegs?: WordSegment[];
  rightSegs?: WordSegment[];
}

// Fast word-level inline diff between two paired lines (del vs add).
// Splits by identifiers, numbers, whitespace, and punctuation so code edits highlight exact tokens.
function computeInlineWordDiff(oldText: string, newText: string): { left: WordSegment[]; right: WordSegment[] } {
  if (oldText === newText) {
    return {
      left: [{ text: oldText, changed: false }],
      right: [{ text: newText, changed: false }],
    };
  }
  // Guardrail for very long minified lines
  if (oldText.length > 420 || newText.length > 420) {
    return {
      left: [{ text: oldText, changed: true }],
      right: [{ text: newText, changed: true }],
    };
  }

  const tokenize = (s: string) => s.match(/([A-Za-z0-9_]+|\s+|[^\w\s])/g) ?? [];
  const a = tokenize(oldText);
  const b = tokenize(newText);

  // Trim common prefix & suffix first for speed
  let pre = 0;
  const minLen = Math.min(a.length, b.length);
  while (pre < minLen && a[pre] === b[pre]) pre++;

  let suf = 0;
  while (suf < minLen - pre && a[a.length - 1 - suf] === b[b.length - 1 - suf]) suf++;

  const aMid = a.slice(pre, a.length - suf);
  const bMid = b.slice(pre, b.length - suf);

  const prefixText = a.slice(0, pre).join('');
  const suffixText = suf > 0 ? a.slice(a.length - suf).join('') : '';

  const mergeSegs = (segs: WordSegment[]) => {
    const out: WordSegment[] = [];
    for (const s of segs) {
      if (!s.text) continue;
      const last = out[out.length - 1];
      if (last && last.changed === s.changed) {
        last.text += s.text;
      } else {
        out.push({ ...s });
      }
    }
    return out;
  };

  if (aMid.length * bMid.length > 4500) {
    return {
      left: mergeSegs([
        { text: prefixText, changed: false },
        { text: aMid.join(''), changed: true },
        { text: suffixText, changed: false },
      ]),
      right: mergeSegs([
        { text: prefixText, changed: false },
        { text: bMid.join(''), changed: true },
        { text: suffixText, changed: false },
      ]),
    };
  }

  // Standard LCS over middle tokens
  const m = aMid.length;
  const n = bMid.length;
  const dp: number[][] = Array.from({ length: m + 1 }, () => new Array<number>(n + 1).fill(0));
  for (let i = m - 1; i >= 0; i--) {
    for (let j = n - 1; j >= 0; j--) {
      if (aMid[i] === bMid[j]) {
        dp[i][j] = dp[i + 1][j + 1] + 1;
      } else {
        dp[i][j] = dp[i + 1][j] >= dp[i][j + 1] ? dp[i + 1][j] : dp[i][j + 1];
      }
    }
  }

  const leftMid: WordSegment[] = [];
  const rightMid: WordSegment[] = [];
  let i = 0;
  let j = 0;
  while (i < m && j < n) {
    if (aMid[i] === bMid[j]) {
      leftMid.push({ text: aMid[i], changed: false });
      rightMid.push({ text: bMid[j], changed: false });
      i++;
      j++;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      leftMid.push({ text: aMid[i], changed: true });
      i++;
    } else {
      rightMid.push({ text: bMid[j], changed: true });
      j++;
    }
  }
  while (i < m) {
    leftMid.push({ text: aMid[i++], changed: true });
  }
  while (j < n) {
    rightMid.push({ text: bMid[j++], changed: true });
  }

  return {
    left: mergeSegs([{ text: prefixText, changed: false }, ...leftMid, { text: suffixText, changed: false }]),
    right: mergeSegs([{ text: prefixText, changed: false }, ...rightMid, { text: suffixText, changed: false }]),
  };
}

// Convert hunk lines into paired split rows (and compute inline word diffs for 1-to-1 del/add pairs)
function buildSplitRows(hunk: DiffHunk): SplitRow[] {
  const rows: SplitRow[] = [];
  const lines = hunk.lines;
  let i = 0;
  while (i < lines.length) {
    const ln = lines[i];
    if (ln.kind === 'ctx') {
      rows.push({ left: ln, right: ln });
      i++;
      continue;
    }
    const dels: DiffLine[] = [];
    const adds: DiffLine[] = [];
    while (i < lines.length && lines[i].kind === 'del') {
      dels.push(lines[i++]);
    }
    while (i < lines.length && lines[i].kind === 'add') {
      adds.push(lines[i++]);
    }
    const count = Math.max(dels.length, adds.length);
    for (let k = 0; k < count; k++) {
      const left = dels[k];
      const right = adds[k];
      if (left && right) {
        const wd = computeInlineWordDiff(left.text, right.text);
        rows.push({ left, right, leftSegs: wd.left, rightSegs: wd.right });
      } else {
        rows.push({ left, right });
      }
    }
  }
  return rows;
}

// Also compute inline word diff hints for Unified mode (pair consecutive del/add runs of matching index)
function buildUnifiedWordHints(hunk: DiffHunk): Map<number, WordSegment[]> {
  const map = new Map<number, WordSegment[]>();
  const lines = hunk.lines;
  let i = 0;
  while (i < lines.length) {
    if (lines[i].kind === 'ctx') {
      i++;
      continue;
    }
    const delStart = i;
    while (i < lines.length && lines[i].kind === 'del') i++;
    const delCount = i - delStart;
    const addStart = i;
    while (i < lines.length && lines[i].kind === 'add') i++;
    const addCount = i - addStart;
    const pairs = Math.min(delCount, addCount);
    for (let k = 0; k < pairs; k++) {
      const wd = computeInlineWordDiff(lines[delStart + k].text, lines[addStart + k].text);
      map.set(delStart + k, wd.left);
      map.set(addStart + k, wd.right);
    }
  }
  return map;
}

function statusMeta(status: DiffFile['status']) {
  switch (status) {
    case 'added':
      return { code: 'A', label: '新增', cls: 'bg-emerald-500/15 text-emerald-500 border-emerald-500/30' };
    case 'deleted':
      return { code: 'D', label: '删除', cls: 'bg-rose-500/15 text-rose-500 border-rose-500/30' };
    case 'renamed':
      return { code: 'R', label: '重命名', cls: 'bg-indigo-500/15 text-indigo-400 border-indigo-500/30' };
    default:
      return { code: 'M', label: '修改', cls: 'bg-amber-500/15 text-amber-500 border-amber-500/30' };
  }
}

function splitPath(p: string) {
  const idx = p.lastIndexOf('/');
  if (idx < 0) return { dir: '', base: p };
  return { dir: p.slice(0, idx + 1), base: p.slice(idx + 1) };
}

function renderSegments(segs: WordSegment[] | undefined, fallback: string, wordBgVar: string) {
  if (!segs) return fallback || ' ';
  return segs.map((s, idx) =>
    s.changed ? (
      <mark
        key={idx}
        className="rounded-[3px] px-[1px] text-inherit"
        style={{ background: wordBgVar }}
      >
        {s.text}
      </mark>
    ) : (
      <span key={idx}>{s.text}</span>
    )
  );
}

export function CodeDiffViewer({
  diff,
  loading = false,
  emptyText = '暂无代码改动',
  defaultMode = 'split',
  onInspectFileHistory,
  onInspectFileGraph,
}: {
  diff: StructuredDiff | null;
  loading?: boolean;
  emptyText?: string;
  defaultMode?: 'split' | 'unified';
  onInspectFileHistory?: (filePath: string) => void;
  onInspectFileGraph?: (filePath: string) => void;
}) {
  const toast = useToast();
  const [mode, setMode] = useState<'split' | 'unified'>(defaultMode);
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [copiedPathKey, setCopiedPathKey] = useState('');
  const fileRefs = useRef<Record<string, HTMLDivElement | null>>({});

  const files = diff?.files ?? [];

  // Auto-collapse very large diffs (> 15 files) beyond the first 6 files to keep rendering snappy
  useEffect(() => {
    if (!diff) return;
    const init: Record<string, boolean> = {};
    if (diff.files.length > 15) {
      diff.files.forEach((f, idx) => {
        if (idx >= 6) init[f.new_path || f.old_path] = true;
      });
    }
    setCollapsed(init);
  }, [diff?.hash, diff?.title, diff?.files.length]);

  const allCollapsed = useMemo(
    () => files.length > 0 && files.every((f) => collapsed[f.new_path || f.old_path]),
    [files, collapsed]
  );

  const toggleAll = () => {
    const next: Record<string, boolean> = {};
    const target = !allCollapsed;
    for (const f of files) {
      next[f.new_path || f.old_path] = target;
    }
    setCollapsed(next);
  };

  const jumpToFile = (pathKey: string) => {
    setCollapsed((prev) => ({ ...prev, [pathKey]: false }));
    requestAnimationFrame(() => {
      fileRefs.current[pathKey]?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
  };

  if (loading) {
    return (
      <div className="h-full flex flex-col gap-3 p-4">
        <div className="h-9 rounded-xl shimmer-skeleton" />
        <div className="h-28 rounded-xl shimmer-skeleton" />
        <div className="flex-1 rounded-xl shimmer-skeleton" />
      </div>
    );
  }

  if (!diff || files.length === 0) {
    return (
      <div className="h-full flex flex-col items-center justify-center gap-2 text-[var(--text-muted)] p-8 text-center">
        <FileCode2 className="w-8 h-8 opacity-40" />
        <div className="text-[13.5px]">{emptyText}</div>
      </div>
    );
  }

  return (
    <div className="h-full min-h-0 flex flex-col overflow-hidden">
      {/* Top Diff Summary & View Controls */}
      <div className="shrink-0 px-4 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-wrap items-center justify-between gap-2.5">
        <div className="min-w-0 flex items-center gap-2.5 flex-wrap">
          {diff.hash && (
            <span className="font-code text-[12px] px-2 py-0.5 rounded-md bg-[var(--bg-elevated)] border border-[var(--border-subtle)] text-[var(--accent-primary)] font-medium">
              {diff.hash}
            </span>
          )}
          {diff.title && (
            <span className="text-[13.5px] font-semibold text-[var(--text-main)] truncate max-w-[380px]" title={diff.title}>
              {diff.title}
            </span>
          )}
          {(diff.author || diff.date) && (
            <span className="text-[12px] text-[var(--text-muted)] font-mono-num">
              {diff.author}
              {diff.author && diff.date ? ' · ' : ''}
              {diff.date ? diff.date.slice(0, 10) : ''}
            </span>
          )}
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <div className="flex items-center gap-2 px-2.5 py-1 rounded-lg bg-[var(--bg-elevated)]/70 border border-[var(--border-subtle)] text-[12px] font-mono-num">
            <span className="text-[var(--text-sub)]">
              <AnimatedNumber value={diff.total_files} /> 文件
            </span>
            <span className="text-emerald-500 font-semibold">
              +<AnimatedNumber value={diff.total_added} />
            </span>
            <span className="text-rose-500 font-semibold">
              -<AnimatedNumber value={diff.total_deleted} />
            </span>
          </div>

          <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--pill-bg)] border border-[var(--border-subtle)]">
            <button
              type="button"
              onClick={() => setMode('split')}
              className={`relative px-2.5 py-1 rounded-md text-[12px] font-medium flex items-center gap-1 transition-colors cursor-pointer ${
                mode === 'split'
                  ? 'text-[var(--text-main)]'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
              }`}
              title="左右分栏对比"
            >
              {mode === 'split' && (
                <SlidingPill layoutId="diff-view-mode-pill" className="bg-[var(--bg-surface)] shadow-xs" />
              )}
              <Columns2 className="relative z-10 w-3.5 h-3.5" />
              <span className="relative z-10">分栏</span>
            </button>
            <button
              type="button"
              onClick={() => setMode('unified')}
              className={`relative px-2.5 py-1 rounded-md text-[12px] font-medium flex items-center gap-1 transition-colors cursor-pointer ${
                mode === 'unified'
                  ? 'text-[var(--text-main)]'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
              }`}
              title="单栏统一视图"
            >
              {mode === 'unified' && (
                <SlidingPill layoutId="diff-view-mode-pill" className="bg-[var(--bg-surface)] shadow-xs" />
              )}
              <Rows2 className="relative z-10 w-3.5 h-3.5" />
              <span className="relative z-10">统一</span>
            </button>
          </div>

          {files.length > 1 && (
            <button
              type="button"
              onClick={toggleAll}
              className="btn-press p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer"
              title={allCollapsed ? '全部展开' : '全部折叠'}
            >
              {allCollapsed ? <ChevronsUpDown className="w-3.5 h-3.5" /> : <ChevronsDownUp className="w-3.5 h-3.5" />}
            </button>
          )}
        </div>
      </div>

      {/* Quick File Jump Strip */}
      {files.length > 1 && (
        <div className="shrink-0 px-4 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-base)]/40 flex items-center gap-1.5 overflow-x-auto">
          {files.map((f) => {
            const key = f.new_path || f.old_path;
            const st = statusMeta(f.status);
            const { base } = splitPath(key);
            return (
              <button
                key={key}
                type="button"
                onClick={() => jumpToFile(key)}
                title={key}
                className="shrink-0 inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)] text-[11.5px] transition cursor-pointer"
              >
                <span className={`font-code text-[10px] font-bold px-1 rounded border ${st.cls}`}>{st.code}</span>
                <span className="font-code text-[var(--text-main)] max-w-[160px] truncate">{base}</span>
                <span className="font-mono-num text-[10.5px] text-emerald-500">+{f.additions}</span>
                {f.deletions > 0 && <span className="font-mono-num text-[10.5px] text-rose-500">-{f.deletions}</span>}
              </button>
            );
          })}
        </div>
      )}

      {/* Scrollable Per-File Diff Cards */}
      <div className="flex-1 min-h-0 overflow-y-auto p-3.5 space-y-3 bg-[var(--bg-base)]/35">
        {diff.truncated && (
          <div className="px-3.5 py-2 rounded-xl border border-amber-500/30 bg-amber-500/10 text-amber-500 text-[12px]">
            改动内容较大，已按安全上限截断尾部预览。
          </div>
        )}

        {files.map((file) => {
          const key = file.new_path || file.old_path;
          const isCollapsed = !!collapsed[key];
          const st = statusMeta(file.status);
          const { dir, base } = splitPath(key);

          return (
            <div
              key={key}
              ref={(el) => {
                fileRefs.current[key] = el;
              }}
              className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] overflow-hidden shadow-xs"
            >
              {/* File Card Header */}
              <div className="px-3 py-2 bg-[var(--bg-elevated)]/65 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
                <button
                  type="button"
                  onClick={() => setCollapsed((p) => ({ ...p, [key]: !p[key] }))}
                  className="min-w-0 flex-1 flex items-center gap-2 text-left cursor-pointer"
                >
                  <ChevronRight
                    className={`w-3.5 h-3.5 text-[var(--text-muted)] shrink-0 transition-transform duration-150 ${
                      isCollapsed ? '' : 'rotate-90'
                    }`}
                  />
                  <span className={`font-code text-[10.5px] font-bold px-1.5 py-0.5 rounded border shrink-0 ${st.cls}`}>
                    {st.code}
                  </span>
                  <span className="font-code text-[12.5px] truncate">
                    {file.status === 'renamed' && file.old_path !== file.new_path ? (
                      <>
                        <span className="text-[var(--text-muted)]">{file.old_path}</span>
                        <span className="mx-1.5 text-[var(--accent-primary)]">→</span>
                        <span className="text-[var(--text-main)] font-medium">{file.new_path}</span>
                      </>
                    ) : (
                      <>
                        <span className="text-[var(--text-muted)]">{dir}</span>
                        <span className="text-[var(--text-main)] font-semibold">{base}</span>
                      </>
                    )}
                  </span>
                  {file.untracked && (
                    <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-emerald-500/12 text-emerald-500 shrink-0">
                      未跟踪
                    </span>
                  )}
                  {file.binary && (
                    <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-[var(--bg-surface)] text-[var(--text-muted)] shrink-0">
                      二进制
                    </span>
                  )}
                </button>

                <div className="flex items-center gap-1.5 shrink-0">
                  <span className="font-mono-num text-[11.5px] text-emerald-500 font-medium">+{file.additions}</span>
                  <span className="font-mono-num text-[11.5px] text-rose-500 font-medium">-{file.deletions}</span>

                  <button
                    type="button"
                    onClick={() => {
                      navigator.clipboard?.writeText(key);
                      setCopiedPathKey(key);
                      setTimeout(() => setCopiedPathKey((cur) => (cur === key ? '' : cur)), 1400);
                      toast('已复制文件路径');
                    }}
                    className="p-1 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                    title="复制路径"
                  >
                    <MorphCopyIcon copied={copiedPathKey === key} className="w-3.5 h-3.5" />
                  </button>

                  {onInspectFileGraph && file.status !== 'deleted' && (
                    <button
                      type="button"
                      onClick={() => onInspectFileGraph(key)}
                      className="px-1.5 py-0.5 rounded-md hover:bg-[var(--bg-hover)] text-[11px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] flex items-center gap-1 cursor-pointer"
                      title="在代码图谱中查看符号与依赖"
                    >
                      <Network className="w-3 h-3" />
                      图谱
                    </button>
                  )}

                  {onInspectFileHistory && !file.untracked && (
                    <button
                      type="button"
                      onClick={() => onInspectFileHistory(key)}
                      className="px-1.5 py-0.5 rounded-md hover:bg-[var(--bg-hover)] text-[11px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] flex items-center gap-1 cursor-pointer"
                      title="查看该文件的提交演化历史"
                    >
                      <History className="w-3 h-3" />
                      历史
                    </button>
                  )}
                </div>
              </div>

              {/* File Body */}
              {!isCollapsed && (
                file.binary ? (
                  <div className="px-4 py-4 text-[12.5px] text-[var(--text-muted)] font-code">
                    二进制文件改动（已跳过文本对比）
                  </div>
                ) : file.hunks.length === 0 ? (
                  <div className="px-4 py-3 text-[12px] text-[var(--text-muted)] font-code">
                    仅权限变更或空文件
                  </div>
                ) : mode === 'split' ? (
                  <SplitDiffTable hunks={file.hunks} />
                ) : (
                  <UnifiedDiffTable hunks={file.hunks} />
                )
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

function SplitDiffTable({ hunks }: { hunks: DiffHunk[] }) {
  return (
    <div className="overflow-x-auto font-code text-[12px] leading-[1.55]">
      <table className="w-full border-collapse table-fixed min-w-[680px]">
        <colgroup>
          <col className="w-[46px]" />
          <col className="w-[calc(50%-46px)]" />
          <col className="w-[46px]" />
          <col className="w-[calc(50%-46px)]" />
        </colgroup>
        <tbody>
          {hunks.map((hunk, hIdx) => {
            const rows = buildSplitRows(hunk);
            return [
              <tr key={`h-${hIdx}`} style={{ background: 'var(--diff-hunk-bg)' }}>
                <td colSpan={4} className="px-3 py-1 text-[11px] text-[var(--accent-indigo)] border-y border-[var(--border-subtle)]/60 select-none">
                  {hunk.header}
                </td>
              </tr>,
              ...rows.map((row, rIdx) => {
                const lDel = row.left?.kind === 'del';
                const rAdd = row.right?.kind === 'add';
                return (
                  <tr key={`r-${hIdx}-${rIdx}`} className="align-top">
                    {/* Left Gutter */}
                    <td
                      className="px-2 py-[1px] text-right select-none text-[11px] text-[var(--text-muted)] border-r border-[var(--border-subtle)]/50"
                      style={{
                        background: lDel ? 'var(--diff-del-gutter)' : !row.left ? 'var(--diff-empty-bg)' : undefined,
                      }}
                    >
                      {row.left?.old_line ?? ''}
                    </td>
                    {/* Left Code */}
                    <td
                      className="px-2.5 py-[1px] whitespace-pre-wrap break-all border-r border-[var(--border-subtle)]"
                      style={{
                        background: lDel ? 'var(--diff-del-bg)' : !row.left ? 'var(--diff-empty-bg)' : undefined,
                      }}
                    >
                      {row.left ? (
                        <span className="text-[var(--text-main)]">
                          {lDel && (
                            <span className="inline-block w-3.5 select-none font-bold" style={{ color: 'var(--diff-del-sign)' }}>
                              -
                            </span>
                          )}
                          {renderSegments(row.leftSegs, row.left.text, 'var(--diff-del-word)')}
                        </span>
                      ) : (
                        ' '
                      )}
                    </td>
                    {/* Right Gutter */}
                    <td
                      className="px-2 py-[1px] text-right select-none text-[11px] text-[var(--text-muted)] border-r border-[var(--border-subtle)]/50"
                      style={{
                        background: rAdd ? 'var(--diff-add-gutter)' : !row.right ? 'var(--diff-empty-bg)' : undefined,
                      }}
                    >
                      {row.right?.new_line ?? ''}
                    </td>
                    {/* Right Code */}
                    <td
                      className="px-2.5 py-[1px] whitespace-pre-wrap break-all"
                      style={{
                        background: rAdd ? 'var(--diff-add-bg)' : !row.right ? 'var(--diff-empty-bg)' : undefined,
                      }}
                    >
                      {row.right ? (
                        <span className="text-[var(--text-main)]">
                          {rAdd && (
                            <span className="inline-block w-3.5 select-none font-bold" style={{ color: 'var(--diff-add-sign)' }}>
                              +
                            </span>
                          )}
                          {renderSegments(row.rightSegs, row.right.text, 'var(--diff-add-word)')}
                        </span>
                      ) : (
                        ' '
                      )}
                    </td>
                  </tr>
                );
              }),
            ];
          })}
        </tbody>
      </table>
    </div>
  );
}

function UnifiedDiffTable({ hunks }: { hunks: DiffHunk[] }) {
  return (
    <div className="overflow-x-auto font-code text-[12px] leading-[1.58]">
      <table className="w-full border-collapse">
        <tbody>
          {hunks.map((hunk, hIdx) => {
            const wordHints = buildUnifiedWordHints(hunk);
            return [
              <tr key={`uh-${hIdx}`} style={{ background: 'var(--diff-hunk-bg)' }}>
                <td colSpan={4} className="px-3 py-1 text-[11px] text-[var(--accent-indigo)] border-y border-[var(--border-subtle)]/60 select-none">
                  {hunk.header}
                </td>
              </tr>,
              ...hunk.lines.map((ln, lIdx) => {
                const isAdd = ln.kind === 'add';
                const isDel = ln.kind === 'del';
                const gutterBg = isAdd ? 'var(--diff-add-gutter)' : isDel ? 'var(--diff-del-gutter)' : undefined;
                const rowBg = isAdd ? 'var(--diff-add-bg)' : isDel ? 'var(--diff-del-bg)' : undefined;
                const segs = wordHints.get(lIdx);
                return (
                  <tr key={`ul-${hIdx}-${lIdx}`} className="align-top">
                    <td
                      className="w-[44px] px-2 py-[1px] text-right select-none text-[11px] text-[var(--text-muted)] border-r border-[var(--border-subtle)]/40"
                      style={{ background: gutterBg }}
                    >
                      {ln.old_line ?? ''}
                    </td>
                    <td
                      className="w-[44px] px-2 py-[1px] text-right select-none text-[11px] text-[var(--text-muted)] border-r border-[var(--border-subtle)]/60"
                      style={{ background: gutterBg }}
                    >
                      {ln.new_line ?? ''}
                    </td>
                    <td
                      className="w-[22px] text-center select-none font-bold py-[1px]"
                      style={{
                        background: rowBg,
                        color: isAdd ? 'var(--diff-add-sign)' : isDel ? 'var(--diff-del-sign)' : 'transparent',
                      }}
                    >
                      {isAdd ? '+' : isDel ? '-' : ' '}
                    </td>
                    <td
                      className="pr-3 py-[1px] whitespace-pre-wrap break-all text-[var(--text-main)]"
                      style={{ background: rowBg }}
                    >
                      {renderSegments(segs, ln.text, isAdd ? 'var(--diff-add-word)' : 'var(--diff-del-word)')}
                    </td>
                  </tr>
                );
              }),
            ];
          })}
        </tbody>
      </table>
    </div>
  );
}

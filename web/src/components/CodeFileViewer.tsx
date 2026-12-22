import { useEffect, useMemo, useRef, useState } from 'react';
import { Marked } from 'marked';
import DOMPurify from 'dompurify';
import hljs from 'highlight.js/lib/common';
import dockerfile from 'highlight.js/lib/languages/dockerfile';
import protobuf from 'highlight.js/lib/languages/protobuf';
import nginx from 'highlight.js/lib/languages/nginx';
import powershell from 'highlight.js/lib/languages/powershell';
import dart from 'highlight.js/lib/languages/dart';
import scala from 'highlight.js/lib/languages/scala';
import {
  AlertTriangle,
  BookOpen,
  ChevronDown,
  ChevronUp,
  Code2,
  ExternalLink,
  FileCode2,
  FileWarning,
  Moon,
  RotateCcw,
  Search,
  Sun,
  WrapText,
  X,
} from 'lucide-react';
import { api, type CodeFileContent } from '../lib/api';
import { AppTooltip, useToast } from './Primitives';
import { MorphCopyIcon, SlidingPill } from './MotionCraft';

let extraRegistered = false;
function ensureExtraLanguages() {
  if (extraRegistered) return;
  extraRegistered = true;
  hljs.registerLanguage('dockerfile', dockerfile);
  hljs.registerLanguage('protobuf', protobuf);
  hljs.registerLanguage('nginx', nginx);
  hljs.registerLanguage('powershell', powershell);
  hljs.registerLanguage('dart', dart);
  hljs.registerLanguage('scala', scala);
}

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function resolveHljsLanguage(path: string, apiLang?: string): string {
  const base = (path.split('/').pop() || '').toLowerCase();
  if (base === 'dockerfile' || base.startsWith('dockerfile.')) return 'dockerfile';
  if (base === 'makefile' || base === 'gnumakefile') return 'makefile';
  if (base.endsWith('.conf') && base.includes('nginx')) return 'nginx';

  const lang = (apiLang || '').toLowerCase();
  const aliasMap: Record<string, string> = {
    go: 'go',
    typescript: 'typescript',
    tsx: 'typescript',
    javascript: 'javascript',
    jsx: 'javascript',
    vue: 'xml',
    svelte: 'xml',
    html: 'xml',
    xml: 'xml',
    svg: 'xml',
    python: 'python',
    java: 'java',
    kotlin: 'kotlin',
    rust: 'rust',
    c: 'c',
    cpp: 'cpp',
    csharp: 'csharp',
    ruby: 'ruby',
    php: 'php',
    swift: 'swift',
    dart: 'dart',
    scala: 'scala',
    lua: 'lua',
    r: 'r',
    sql: 'sql',
    graphql: 'graphql',
    json: 'json',
    yaml: 'yaml',
    ini: 'ini',
    toml: 'ini',
    css: 'css',
    scss: 'scss',
    less: 'less',
    bash: 'bash',
    shell: 'bash',
    powershell: 'powershell',
    markdown: 'markdown',
    protobuf: 'protobuf',
    dockerfile: 'dockerfile',
    makefile: 'makefile',
    diff: 'diff',
  };
  if (lang && aliasMap[lang]) return aliasMap[lang];
  return '';
}

/**
 * Splits highlight.js HTML by newline while safely closing & reopening open <span> tags
 * across multi-line comments, template strings, and raw literals.
 */
function splitHighlightedHtmlByLines(html: string): string[] {
  const rawLines = html.split('\n');
  const out: string[] = [];
  let openTags: string[] = [];

  for (const raw of rawLines) {
    const prefix = openTags.join('');
    const tagRe = /<(\/?)span([^>]*)>/g;
    let m: RegExpExecArray | null;
    while ((m = tagRe.exec(raw)) !== null) {
      if (m[1] === '/') {
        openTags.pop();
      } else {
        openTags.push(`<span${m[2]}>`);
      }
    }
    const suffix = openTags.map(() => '</span>').join('');
    out.push(prefix + raw + suffix);
  }
  return out;
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function splitDirBase(path: string): { dir: string; base: string } {
  const idx = path.lastIndexOf('/');
  if (idx < 0) return { dir: '', base: path };
  return { dir: path.slice(0, idx + 1), base: path.slice(idx + 1) };
}

function isMarkdownFile(path: string, apiLang?: string): boolean {
  if ((apiLang || '').toLowerCase() === 'markdown') return true;
  const lower = path.toLowerCase();
  return lower.endsWith('.md') || lower.endsWith('.markdown') || lower.endsWith('.mdx');
}

function renderSafeMarkdown(source: string, forceDarkCode: boolean): string {
  ensureExtraLanguages();
  const markedInstance = new Marked({
    gfm: true,
    breaks: false,
    renderer: {
      code({ text, lang }: { text: string; lang?: string }) {
        const cleanLang = (lang || '').trim().split(/\s+/)[0]?.toLowerCase() || '';
        const mapped = resolveHljsLanguage(cleanLang ? `file.${cleanLang}` : '', cleanLang) || cleanLang;
        let highlighted = escapeHtml(text);
        if (mapped && hljs.getLanguage(mapped)) {
          try {
            highlighted = hljs.highlight(text, { language: mapped, ignoreIllegals: true }).value;
          } catch {
            highlighted = escapeHtml(text);
          }
        }
        const label = cleanLang || 'text';
        const darkCls = forceDarkCode ? ' code-viewer-dark' : '';
        return `<div class="md-code-block"><div class="md-code-header"><span>${escapeHtml(label)}</span></div><pre class="code-viewer${darkCls}"><code>${highlighted}</code></pre></div>`;
      },
      link({ href, title, tokens }) {
        const label = this.parser.parseInline(tokens);
        const safeHref = href || '#';
        const isExternal = /^https?:\/\//i.test(safeHref);
        const titleAttr = title ? ` title="${escapeHtml(title)}"` : '';
        const targetAttr = isExternal ? ' target="_blank" rel="noopener noreferrer"' : '';
        return `<a href="${escapeHtml(safeHref)}"${titleAttr}${targetAttr}>${label}</a>`;
      },
    },
  });
  const rawHtml = markedInstance.parse(source) as string;
  return DOMPurify.sanitize(rawHtml, {
    ADD_ATTR: ['target', 'rel', 'class'],
  });
}

export interface CodeJumpTarget {
  line: number;
  endLine?: number;
  nonce: number;
}

export function CodeFileViewer({
  workspaceId,
  filePath,
  jumpTarget,
}: {
  workspaceId: string;
  filePath: string;
  jumpTarget?: CodeJumpTarget | null;
}) {
  const toast = useToast();
  const [data, setData] = useState<CodeFileContent | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [copied, setCopied] = useState(false);
  const [wrapLines, setWrapLines] = useState(false);
  const [forceDark, setForceDark] = useState<boolean>(() => {
    try {
      return localStorage.getItem('devgent-code-viewer-dark') === '1';
    } catch {
      return false;
    }
  });
  const [selectedRange, setSelectedRange] = useState<{ start: number; end: number; flashNonce: number } | null>(null);
  const [mdViewMode, setMdViewMode] = useState<'preview' | 'source'>('preview');
  const [findOpen, setFindOpen] = useState(false);
  const [findQuery, setFindQuery] = useState('');
  const [findIdx, setFindIdx] = useState(0);

  const reqSeq = useRef(0);
  const lineRefs = useRef<Map<number, HTMLDivElement>>(new Map());
  const findInputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    try {
      localStorage.setItem('devgent-code-viewer-dark', forceDark ? '1' : '0');
    } catch {
      // ignore storage errors
    }
  }, [forceDark]);

  const loadContent = async (targetPath: string) => {
    if (!workspaceId || !targetPath) {
      setData(null);
      setError('');
      return;
    }
    const seq = ++reqSeq.current;
    setLoading(true);
    setError('');
    try {
      const res = await api.codeGraphFileContent(workspaceId, targetPath);
      if (seq === reqSeq.current) {
        setData(res);
      }
    } catch (e: any) {
      if (seq === reqSeq.current) {
        setData(null);
        setError(e?.message || '读取文件内容失败');
      }
    } finally {
      if (seq === reqSeq.current) {
        setLoading(false);
      }
    }
  };

  useEffect(() => {
    setSelectedRange(null);
    setFindQuery('');
    setFindIdx(0);
    setMdViewMode('preview');
    lineRefs.current.clear();
    loadContent(filePath);
  }, [workspaceId, filePath]);

  const isMarkdown = useMemo(() => isMarkdownFile(filePath, data?.language), [filePath, data?.language]);
  const showingMdPreview = isMarkdown && mdViewMode === 'preview';

  const renderedMarkdownHtml = useMemo(() => {
    if (!showingMdPreview || !data?.content || data.is_binary) return '';
    return renderSafeMarkdown(data.content, forceDark);
  }, [showingMdPreview, data, forceDark]);

  const rawLines = useMemo(() => {
    if (!data || data.is_binary || !data.content) return [] as string[];
    const normalized = data.content.replace(/\r\n/g, '\n');
    const arr = normalized.split('\n');
    if (arr.length > 1 && arr[arr.length - 1] === '') {
      arr.pop();
    }
    return arr;
  }, [data]);

  const highlightedLines = useMemo(() => {
    if (!data || data.is_binary || rawLines.length === 0) return [] as string[];
    ensureExtraLanguages();
    const joined = rawLines.join('\n');
    // Guardrail for huge single-line minified files
    if (joined.length > 260_000 || rawLines.some((l) => l.length > 2500)) {
      return rawLines.map(escapeHtml);
    }
    try {
      const lang = resolveHljsLanguage(data.path, data.language);
      if (lang && hljs.getLanguage(lang)) {
        const html = hljs.highlight(joined, { language: lang, ignoreIllegals: true }).value;
        return splitHighlightedHtmlByLines(html);
      }
      if (data.language === 'plaintext') {
        return rawLines.map(escapeHtml);
      }
      const auto = hljs.highlightAuto(joined);
      return splitHighlightedHtmlByLines(auto.value);
    } catch {
      return rawLines.map(escapeHtml);
    }
  }, [data, rawLines]);

  const matchLines = useMemo(() => {
    const q = findQuery.trim().toLowerCase();
    if (!q || rawLines.length === 0) return [] as number[];
    const hits: number[] = [];
    for (let i = 0; i < rawLines.length; i++) {
      if (rawLines[i].toLowerCase().includes(q)) {
        hits.push(i + 1);
      }
    }
    return hits;
  }, [rawLines, findQuery]);

  const matchLineSet = useMemo(() => new Set(matchLines), [matchLines]);

  const scrollToLine = (line: number, endLine?: number, nonce = Date.now()) => {
    const clamped = Math.max(1, Math.min(line, rawLines.length || line));
    const end = endLine && endLine >= clamped ? Math.min(endLine, rawLines.length || endLine) : clamped;
    setSelectedRange({ start: clamped, end, flashNonce: nonce });
    requestAnimationFrame(() => {
      const el = lineRefs.current.get(clamped);
      if (el) {
        el.scrollIntoView({ behavior: 'smooth', block: 'center' });
      }
    });
  };

  useEffect(() => {
    if (!jumpTarget || !jumpTarget.line || loading || rawLines.length === 0) return;
    if (isMarkdown && mdViewMode === 'preview') {
      setMdViewMode('source');
      setTimeout(() => scrollToLine(jumpTarget.line, jumpTarget.endLine, jumpTarget.nonce), 40);
      return;
    }
    scrollToLine(jumpTarget.line, jumpTarget.endLine, jumpTarget.nonce);
  }, [jumpTarget, loading, rawLines.length]);

  useEffect(() => {
    if (matchLines.length === 0) {
      setFindIdx(0);
      return;
    }
    const safeIdx = findIdx % matchLines.length;
    setFindIdx(safeIdx);
    const targetLine = matchLines[safeIdx];
    const el = lineRefs.current.get(targetLine);
    if (el) {
      el.scrollIntoView({ behavior: 'smooth', block: 'center' });
    }
  }, [findQuery, matchLines.length]);

  const stepFind = (delta: number) => {
    if (matchLines.length === 0) return;
    const next = (findIdx + delta + matchLines.length) % matchLines.length;
    setFindIdx(next);
    const el = lineRefs.current.get(matchLines[next]);
    if (el) {
      el.scrollIntoView({ behavior: 'smooth', block: 'center' });
    }
  };

  const handleCopy = async () => {
    if (!data?.content) return;
    try {
      await navigator.clipboard.writeText(data.content);
      setCopied(true);
      toast('已复制文件源码');
      setTimeout(() => setCopied(false), 1500);
    } catch {
      toast('复制失败', 'err');
    }
  };

  if (!filePath) {
    return (
      <div className="flex-1 flex flex-col items-center justify-center py-16 text-center text-[13px] text-[var(--text-muted)] space-y-2">
        <FileCode2 className="w-8 h-8 opacity-40" />
        <div>从左侧代码目录点击任意文件，即可预览高亮源码</div>
      </div>
    );
  }

  const { dir, base } = splitDirBase(filePath);
  const activeLine = selectedRange?.start ?? 1;
  const vscodeHref = data?.abs_path ? `vscode://file/${encodeURI(data.abs_path)}:${activeLine}` : '';

  return (
    <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
      {/* Compact File Preview Toolbar */}
      <div className="shrink-0 px-3.5 h-9 bg-[var(--bg-subtle)]/35 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
        <div className="min-w-0 flex items-center gap-2">
          <div className="min-w-0 font-code text-[12.5px] truncate" title={filePath}>
            <span className="text-[var(--text-muted)]">{dir}</span>
            <span className="font-semibold text-[var(--text-main)]">{base}</span>
          </div>
          {data && !data.is_binary && (
            <span className="px-1.5 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent-primary)] font-code text-[10.5px] font-semibold uppercase shrink-0">
              {data.language}
            </span>
          )}
          {data && (
            <span className="hidden md:inline font-mono-num text-[11px] text-[var(--text-muted)] shrink-0">
              {data.line_count > 0 ? `${data.line_count} 行 · ` : ''}
              {formatBytes(data.size_bytes)}
            </span>
          )}
          {data?.truncated && (
            <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-amber-500/12 text-amber-500 text-[10.5px] font-medium shrink-0">
              <AlertTriangle className="w-3 h-3" />
              已截断至 512KB
            </span>
          )}
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {isMarkdown && data && !data.is_binary && (
            <div className="inline-flex items-center p-0.5 mr-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]">
              <button
                type="button"
                onClick={() => {
                  setMdViewMode('preview');
                  setFindOpen(false);
                }}
                className={`relative px-2 py-0.5 rounded-md text-[11.5px] font-medium inline-flex items-center gap-1 transition-colors cursor-pointer ${
                  mdViewMode === 'preview'
                    ? 'text-[var(--accent-primary)]'
                    : 'text-[var(--text-sub)] hover:text-[var(--text-main)]'
                }`}
              >
                {mdViewMode === 'preview' && <SlidingPill layoutId="codeviewer-md-pill" className="bg-[var(--accent-soft)]" />}
                <BookOpen className="relative z-10 w-3 h-3" />
                <span className="relative z-10">渲染</span>
              </button>
              <button
                type="button"
                onClick={() => setMdViewMode('source')}
                className={`relative px-2 py-0.5 rounded-md text-[11.5px] font-medium inline-flex items-center gap-1 transition-colors cursor-pointer ${
                  mdViewMode === 'source'
                    ? 'text-[var(--accent-primary)]'
                    : 'text-[var(--text-sub)] hover:text-[var(--text-main)]'
                }`}
              >
                {mdViewMode === 'source' && <SlidingPill layoutId="codeviewer-md-pill" className="bg-[var(--accent-soft)]" />}
                <Code2 className="relative z-10 w-3 h-3" />
                <span className="relative z-10">源码</span>
              </button>
            </div>
          )}

          {!showingMdPreview && (
            <AppTooltip content="页内查找" side="bottom">
              <button
                type="button"
                onClick={() => {
                  setFindOpen((v) => !v);
                  setTimeout(() => findInputRef.current?.focus(), 30);
                }}
                className={`p-1.5 rounded-md transition-colors cursor-pointer ${
                  findOpen
                    ? 'bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                }`}
              >
                <Search className="w-3.5 h-3.5" />
              </button>
            </AppTooltip>
          )}

          {!showingMdPreview && (
            <AppTooltip content={wrapLines ? '关闭自动换行' : '开启自动换行'} side="bottom">
              <button
                type="button"
                onClick={() => setWrapLines((v) => !v)}
                className={`p-1.5 rounded-md transition-colors cursor-pointer ${
                  wrapLines
                    ? 'bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                }`}
              >
                <WrapText className="w-3.5 h-3.5" />
              </button>
            </AppTooltip>
          )}

          <AppTooltip content={forceDark ? '代码区跟随当前主题' : '切换为深色 Tokyo Night 代码区'} side="bottom">
            <button
              type="button"
              onClick={() => setForceDark((v) => !v)}
              className={`p-1.5 rounded-md transition-colors cursor-pointer ${
                forceDark
                  ? 'bg-indigo-500/15 text-indigo-400'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
              }`}
            >
              {forceDark ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
            </button>
          </AppTooltip>

          {data && !data.is_binary && (
            <AppTooltip content="复制源码" side="bottom">
              <button
                type="button"
                onClick={handleCopy}
                className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
              >
                <MorphCopyIcon copied={copied} className="w-3.5 h-3.5" checkClassName="text-emerald-500" />
              </button>
            </AppTooltip>
          )}

          {vscodeHref && (
            <AppTooltip content={`在 VS Code 中打开 (${base}:${activeLine})`} side="bottom">
              <a
                href={vscodeHref}
                className="px-2 py-1 rounded-md text-[11.5px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] hover:bg-[var(--bg-hover)] inline-flex items-center gap-1 transition-colors"
              >
                <ExternalLink className="w-3 h-3" />
                <span className="hidden sm:inline">IDE</span>
              </a>
            </AppTooltip>
          )}
        </div>
      </div>

      {/* Optional In-File Find Bar */}
      {findOpen && (
        <div className="shrink-0 px-3.5 py-1.5 bg-[var(--bg-subtle)]/60 border-b border-[var(--border-subtle)] flex items-center gap-2 text-[12px]">
          <Search className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
          <input
            ref={findInputRef}
            value={findQuery}
            onChange={(e) => setFindQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                stepFind(e.shiftKey ? -1 : 1);
              } else if (e.key === 'Escape') {
                setFindOpen(false);
                setFindQuery('');
              }
            }}
            placeholder="在当前文件中查找关键字..."
            className="flex-1 bg-transparent font-code text-[12px] text-[var(--text-main)] placeholder:text-[var(--text-muted)] outline-none"
          />
          {findQuery.trim() && (
            <span className="font-mono-num text-[11px] text-[var(--text-muted)] shrink-0">
              {matchLines.length > 0 ? `${findIdx + 1} / ${matchLines.length}` : '0 命中'}
            </span>
          )}
          <button
            type="button"
            disabled={matchLines.length === 0}
            onClick={() => stepFind(-1)}
            className="p-1 rounded text-[var(--text-sub)] hover:bg-[var(--bg-hover)] disabled:opacity-35 cursor-pointer"
          >
            <ChevronUp className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            disabled={matchLines.length === 0}
            onClick={() => stepFind(1)}
            className="p-1 rounded text-[var(--text-sub)] hover:bg-[var(--bg-hover)] disabled:opacity-35 cursor-pointer"
          >
            <ChevronDown className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={() => {
              setFindOpen(false);
              setFindQuery('');
            }}
            className="p-1 rounded text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      {/* Code Canvas */}
      {loading ? (
        <div className="flex-1 p-4 space-y-2">
          <div className="h-4 w-2/3 rounded shimmer-skeleton" />
          <div className="h-4 w-1/2 rounded shimmer-skeleton" />
          <div className="h-4 w-5/6 rounded shimmer-skeleton" />
          <div className="h-4 w-3/4 rounded shimmer-skeleton" />
          <div className="h-4 w-4/5 rounded shimmer-skeleton" />
        </div>
      ) : error ? (
        <div className="flex-1 flex flex-col items-center justify-center p-8 text-center space-y-2.5">
          <FileWarning className="w-7 h-7 text-rose-400 opacity-80" />
          <div className="text-[13px] text-rose-400">{error}</div>
          <button
            type="button"
            onClick={() => loadContent(filePath)}
            className="px-3 py-1 rounded-lg border border-[var(--border-subtle)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 cursor-pointer"
          >
            <RotateCcw className="w-3.5 h-3.5" />
            重试
          </button>
        </div>
      ) : data?.is_binary ? (
        <div className="flex-1 flex flex-col items-center justify-center p-8 text-center space-y-2 text-[var(--text-muted)]">
          <FileWarning className="w-8 h-8 opacity-45" />
          <div className="text-[13px] text-[var(--text-sub)]">二进制文件暂不支持文本预览</div>
          <div className="font-mono-num text-[12px]">文件大小：{formatBytes(data.size_bytes)}</div>
        </div>
      ) : rawLines.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-[12.5px] text-[var(--text-muted)]">
          空文件
        </div>
      ) : showingMdPreview ? (
        <div className="flex-1 min-h-0 overflow-y-auto px-7 py-6 bg-[var(--bg-surface-solid)]">
          <article
            className="md-preview max-w-[820px] mx-auto"
            dangerouslySetInnerHTML={{ __html: renderedMarkdownHtml }}
          />
        </div>
      ) : (
        <div
          className={`code-viewer flex-1 min-h-0 overflow-auto font-code text-[12.5px] leading-[1.62] ${
            forceDark ? 'code-viewer-dark' : ''
          }`}
        >
          <div className="min-w-max py-2">
            {highlightedLines.map((lineHtml, i) => {
              const lineNo = i + 1;
              const inRange =
                selectedRange !== null && lineNo >= selectedRange.start && lineNo <= selectedRange.end;
              const isFlashStart = selectedRange !== null && lineNo === selectedRange.start;
              const isFindMatch = matchLineSet.has(lineNo);
              const isCurrentFind = matchLines.length > 0 && matchLines[findIdx] === lineNo;

              return (
                <div
                  key={`${lineNo}-${isFlashStart ? selectedRange?.flashNonce : 0}`}
                  ref={(el) => {
                    if (el) lineRefs.current.set(lineNo, el);
                    else lineRefs.current.delete(lineNo);
                  }}
                  style={{
                    backgroundColor: inRange
                      ? 'var(--cv-line-active-bg)'
                      : isCurrentFind
                        ? 'var(--cv-line-match-bg)'
                        : isFindMatch
                          ? 'rgba(245, 158, 11, 0.08)'
                          : undefined,
                    boxShadow: inRange ? 'inset 2px 0 0 0 var(--cv-line-active-bar)' : undefined,
                  }}
                  className={`flex items-stretch transition-colors hover:bg-[var(--cv-line-hover)] ${
                    isFlashStart ? 'cv-line-flash' : ''
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => setSelectedRange({ start: lineNo, end: lineNo, flashNonce: Date.now() })}
                    style={{
                      backgroundColor: 'var(--cv-gutter-bg)',
                      borderRightColor: 'var(--cv-gutter-border)',
                      color: inRange ? 'var(--cv-gutter-active)' : 'var(--cv-gutter-text)',
                    }}
                    className="w-12 shrink-0 pr-3 text-right select-none font-mono-num text-[11.5px] border-r sticky left-0 z-10 cursor-pointer hover:text-[var(--cv-ink)]"
                  >
                    {lineNo}
                  </button>
                  <div
                    className={`flex-1 pl-4 pr-6 ${
                      wrapLines ? 'whitespace-pre-wrap break-all' : 'whitespace-pre'
                    }`}
                    dangerouslySetInnerHTML={{ __html: lineHtml || '&nbsp;' }}
                  />
                </div>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}

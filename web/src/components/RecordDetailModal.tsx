import { useEffect, useMemo, useState } from 'react';
import {
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  FileJson,
  List,
  Lock,
  Search,
} from 'lucide-react';
import { CenterModal, SecondaryButton, useToast } from './Primitives';

function tryParseNestedJSON(val: unknown): { parsed: unknown; isJSONString: boolean } {
  if (typeof val !== 'string') return { parsed: val, isJSONString: false };
  const t = val.trim();
  if ((t.startsWith('{') && t.endsWith('}')) || (t.startsWith('[') && t.endsWith(']'))) {
    try {
      return { parsed: JSON.parse(t), isJSONString: true };
    } catch {
      return { parsed: val, isJSONString: false };
    }
  }
  return { parsed: val, isJSONString: false };
}

function getValueType(val: unknown): string {
  if (val === null || val === undefined) return 'null';
  if (Array.isArray(val)) return `array[${val.length}]`;
  if (typeof val === 'object') return 'object';
  return typeof val;
}

export function RecordDetailModal({
  open,
  title,
  subtitle,
  records,
  index,
  maskedFields = [],
  onChangeIndex,
  onClose,
}: {
  open: boolean;
  title: string;
  subtitle?: string;
  records: Record<string, any>[];
  index: number;
  maskedFields?: string[];
  onChangeIndex: (next: number) => void;
  onClose: () => void;
}) {
  const toast = useToast();
  const [view, setView] = useState<'fields' | 'json'>('fields');
  const [filter, setFilter] = useState('');
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const safeIdx = Math.max(0, Math.min(index, Math.max(0, records.length - 1)));
  const record = records[safeIdx] ?? null;
  const hasPrev = safeIdx > 0;
  const hasNext = safeIdx < records.length - 1;

  const maskedSet = useMemo(() => new Set(maskedFields.map((f) => f.toLowerCase())), [maskedFields]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA') return;
      if (e.key === 'ArrowLeft' && hasPrev) {
        e.preventDefault();
        onChangeIndex(safeIdx - 1);
      } else if (e.key === 'ArrowRight' && hasNext) {
        e.preventDefault();
        onChangeIndex(safeIdx + 1);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, safeIdx, hasPrev, hasNext, onChangeIndex]);

  const entries = useMemo(() => {
    if (!record) return [];
    const all = Object.entries(record);
    const q = filter.trim().toLowerCase();
    if (!q) return all;
    return all.filter(([k, v]) => {
      if (k.toLowerCase().includes(q)) return true;
      const str = typeof v === 'object' && v !== null ? JSON.stringify(v) : String(v ?? '');
      return str.toLowerCase().includes(q);
    });
  }, [record, filter]);

  const copyText = (text: string, keyLabel: string) => {
    navigator.clipboard.writeText(text);
    setCopiedKey(keyLabel);
    setTimeout(() => setCopiedKey((cur) => (cur === keyLabel ? null : cur)), 1400);
    toast(keyLabel === '__all__' ? '已复制整条 JSON' : `已复制 ${keyLabel}`);
  };

  if (!record) return null;

  return (
    <CenterModal
      open={open}
      title={title}
      subtitle={
        subtitle
          ? `${subtitle} · 共 ${Object.keys(record).length} 个字段`
          : `共 ${Object.keys(record).length} 个字段`
      }
      size="xl"
      onClose={onClose}
      footer={
        <div className="flex items-center justify-between gap-3 flex-wrap">
          <div className="flex items-center gap-2">
            {records.length > 1 && (
              <>
                <button
                  type="button"
                  disabled={!hasPrev}
                  onClick={() => onChangeIndex(safeIdx - 1)}
                  className="px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] text-[var(--text-sub)] disabled:opacity-40 flex items-center gap-1 cursor-pointer"
                >
                  <ChevronLeft className="w-3.5 h-3.5" /> 上一条
                </button>
                <span className="text-[12px] font-mono-num text-[var(--text-muted)] px-1">
                  {safeIdx + 1} / {records.length}
                </span>
                <button
                  type="button"
                  disabled={!hasNext}
                  onClick={() => onChangeIndex(safeIdx + 1)}
                  className="px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] text-[var(--text-sub)] disabled:opacity-40 flex items-center gap-1 cursor-pointer"
                >
                  下一条 <ChevronRight className="w-3.5 h-3.5" />
                </button>
                <span className="text-[11.5px] text-[var(--text-muted)] hidden sm:inline ml-1">支持 ← → 方向键切换</span>
              </>
            )}
          </div>
          <div className="flex items-center gap-2">
            <SecondaryButton onClick={() => copyText(JSON.stringify(record, null, 2), '__all__')}>
              {copiedKey === '__all__' ? <Check className="w-3.5 h-3.5 text-emerald-400" /> : <Copy className="w-3.5 h-3.5" />}
              复制整条 JSON
            </SecondaryButton>
            <SecondaryButton onClick={onClose}>关闭</SecondaryButton>
          </div>
        </div>
      }
    >
      <div className="space-y-3">
        {/* Toolbar: Field Filter + View Toggle */}
        <div className="flex items-center justify-between gap-3 flex-wrap">
          <div className="flex items-center gap-2 px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] flex-1 min-w-[220px]">
            <Search className="w-3.5 h-3.5 text-[var(--text-muted)]" />
            <input
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder="搜索字段名或内容..."
              className="flex-1 bg-transparent text-[13px] outline-none placeholder:text-[var(--text-muted)]"
            />
            {filter && (
              <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">
                {entries.length} 项
              </span>
            )}
          </div>

          <div className="inline-flex items-center gap-1 p-1 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/60">
            <button
              type="button"
              onClick={() => setView('fields')}
              className={`px-2.5 py-1 rounded-lg text-[12.5px] flex items-center gap-1.5 cursor-pointer transition ${
                view === 'fields'
                  ? 'bg-[var(--bg-surface-solid)] text-[var(--text-main)] font-medium shadow-sm'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-sub)]'
              }`}
            >
              <List className="w-3.5 h-3.5" /> 结构化字段
            </button>
            <button
              type="button"
              onClick={() => setView('json')}
              className={`px-2.5 py-1 rounded-lg text-[12.5px] flex items-center gap-1.5 cursor-pointer transition ${
                view === 'json'
                  ? 'bg-[var(--bg-surface-solid)] text-[var(--text-main)] font-medium shadow-sm'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-sub)]'
              }`}
            >
              <FileJson className="w-3.5 h-3.5" /> 原始 JSON
            </button>
          </div>
        </div>

        {view === 'json' ? (
          <pre className="p-4 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/55 font-mono-num text-[12.5px] leading-relaxed whitespace-pre-wrap break-all max-h-[56vh] overflow-y-auto select-text">
            {JSON.stringify(record, null, 2)}
          </pre>
        ) : (
          <div className="divide-y divide-[var(--border-subtle)]/70 border border-[var(--border-subtle)] rounded-xl overflow-hidden max-h-[56vh] overflow-y-auto">
            {entries.length === 0 ? (
              <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">无匹配字段</div>
            ) : (
              entries.map(([key, rawVal]) => {
                const isMasked = maskedSet.has(key.toLowerCase()) || rawVal === '••••';
                const { parsed, isJSONString } = tryParseNestedJSON(rawVal);
                const isComplex = (typeof parsed === 'object' && parsed !== null) || isJSONString;
                const copyPayload =
                  rawVal === null || rawVal === undefined
                    ? ''
                    : typeof rawVal === 'object'
                    ? JSON.stringify(rawVal, null, 2)
                    : String(rawVal);

                return (
                  <div
                    key={key}
                    className="px-4 py-3 hover:bg-[var(--bg-hover)]/60 transition flex flex-col sm:flex-row sm:items-start gap-2 sm:gap-4 group"
                  >
                    <div className="sm:w-48 shrink-0 flex items-center justify-between sm:justify-start gap-2">
                      <span className="font-mono-num text-[12.5px] font-semibold text-[var(--text-main)] break-all">
                        {key}
                      </span>
                      <div className="flex items-center gap-1 shrink-0">
                        <span className="text-[10.5px] font-mono-num px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)]">
                          {isJSONString ? 'json' : getValueType(rawVal)}
                        </span>
                        {isMasked && (
                          <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-amber-500/12 text-amber-400 inline-flex items-center gap-0.5">
                            <Lock className="w-2.5 h-2.5" /> 脱敏
                          </span>
                        )}
                      </div>
                    </div>

                    <div className="flex-1 min-w-0 flex items-start justify-between gap-2">
                      <div className="flex-1 min-w-0 font-mono-num text-[12.5px] leading-relaxed select-text">
                        {rawVal === null || rawVal === undefined ? (
                          <span className="text-[var(--text-muted)] italic">NULL</span>
                        ) : isComplex ? (
                          <pre className="p-2.5 rounded-lg bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]/70 whitespace-pre-wrap break-all text-[12px] text-[var(--text-sub)] max-h-60 overflow-y-auto">
                            {JSON.stringify(parsed, null, 2)}
                          </pre>
                        ) : (
                          <div className="whitespace-pre-wrap break-words text-[var(--text-sub)]">
                            {String(rawVal)}
                          </div>
                        )}
                      </div>

                      {rawVal !== null && rawVal !== undefined && !isMasked && (
                        <button
                          type="button"
                          onClick={() => copyText(copyPayload, key)}
                          title={`复制 ${key}`}
                          className="p-1.5 rounded-lg border border-transparent hover:border-[var(--border-bright)] text-[var(--text-muted)] hover:text-[var(--text-main)] opacity-60 group-hover:opacity-100 transition cursor-pointer shrink-0"
                        >
                          {copiedKey === key ? (
                            <Check className="w-3.5 h-3.5 text-emerald-400" />
                          ) : (
                            <Copy className="w-3.5 h-3.5" />
                          )}
                        </button>
                      )}
                    </div>
                  </div>
                );
              })
            )}
          </div>
        )}
      </div>
    </CenterModal>
  );
}

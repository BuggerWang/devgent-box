import { useEffect, useMemo, useState } from 'react';
import {
  ArrowUp,
  Check,
  Database,
  Eye,
  EyeOff,
  File,
  Folder,
  FolderGit2,
  FolderOpen,
  HardDrive,
  KeyRound,
  Monitor,
  Search,
} from 'lucide-react';
import { api, type FSFileEntry, type FSListResponse } from '../lib/api';
import { CenterModal, PrimaryButton, SecondaryButton, useToast } from './Primitives';

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

type FileHint = 'ssh_key' | 'sqlite' | 'any';

function classifyFile(name: string, hint: FileHint): { recommended: boolean; muted: boolean; badge?: string } {
  const lower = name.toLowerCase();
  if (hint === 'ssh_key') {
    if (lower.endsWith('.pub') || lower === 'known_hosts' || lower === 'known_hosts.old' || lower === 'authorized_keys' || lower === 'config') {
      return { recommended: false, muted: true, badge: lower.endsWith('.pub') ? '公钥' : undefined };
    }
    if (
      lower.startsWith('id_') ||
      lower.endsWith('.pem') ||
      lower.endsWith('.key') ||
      lower.endsWith('.ppk') ||
      lower.includes('rsa') ||
      lower.includes('ed25519') ||
      lower.includes('ecdsa')
    ) {
      return { recommended: true, muted: false, badge: '私钥' };
    }
  } else if (hint === 'sqlite') {
    if (lower.endsWith('.db') || lower.endsWith('.sqlite') || lower.endsWith('.sqlite3')) {
      return { recommended: true, muted: false, badge: 'SQLite' };
    }
  }
  return { recommended: false, muted: false };
}

export function FolderPickerModal({
  open,
  initialPath,
  mode = 'dir',
  title,
  fileHint = 'any',
  defaultShowHidden,
  onClose,
  onSelect,
}: {
  open: boolean;
  initialPath?: string;
  mode?: 'dir' | 'file';
  title?: string;
  fileHint?: FileHint;
  defaultShowHidden?: boolean;
  onClose: () => void;
  onSelect: (fullPath: string) => void;
}) {
  const toast = useToast();
  const isFileMode = mode === 'file';
  const [data, setData] = useState<FSListResponse | null>(null);
  const [pathInput, setPathInput] = useState('');
  const [filter, setFilter] = useState('');
  const [loading, setLoading] = useState(false);
  const [pickingOS, setPickingOS] = useState(false);
  const [showHidden, setShowHidden] = useState(defaultShowHidden ?? fileHint === 'ssh_key');
  const [selectedFile, setSelectedFile] = useState<FSFileEntry | null>(null);

  const modalTitle =
    title ||
    (isFileMode
      ? fileHint === 'ssh_key'
        ? '选择本机 SSH 私钥文件'
        : fileHint === 'sqlite'
          ? '选择本机 SQLite 数据库文件'
          : '选择本机文件'
      : '选择本地项目文件夹');

  const browse = async (targetPath: string, hiddenFlag = showHidden) => {
    setLoading(true);
    setSelectedFile(null);
    try {
      const res = await api.fsList(targetPath, hiddenFlag, isFileMode);
      setData(res);
      setPathInput(res.current);
      setFilter('');
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (!open) return;
    const initialHidden = defaultShowHidden ?? fileHint === 'ssh_key';
    setShowHidden(initialHidden);
    browse(initialPath || (fileHint === 'ssh_key' ? '~/.ssh' : ''), initialHidden);
  }, [open]);

  const openNativePicker = async () => {
    setPickingOS(true);
    try {
      const res = isFileMode
        ? await api.fsPickFile(data?.current || initialPath || '', modalTitle)
        : await api.fsPickDir(data?.current || initialPath || '');
      if (!res.supported) {
        toast(res.reason || '当前环境不支持系统对话框，请直接浏览选择', 'info');
        return;
      }
      if (!res.cancelled && res.path) {
        onSelect(res.path);
        onClose();
      }
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setPickingOS(false);
    }
  };

  const filteredDirs = useMemo(() => {
    const dirs = data?.dirs ?? [];
    const q = filter.trim().toLowerCase();
    if (!q) return dirs;
    return dirs.filter((d) => d.name.toLowerCase().includes(q));
  }, [data, filter]);

  const filteredFiles = useMemo(() => {
    if (!isFileMode) return [];
    const files = data?.files ?? [];
    const q = filter.trim().toLowerCase();
    const list = q ? files.filter((f) => f.name.toLowerCase().includes(q)) : files;
    if (fileHint === 'any') return list;
    return [...list].sort((a, b) => {
      const ca = classifyFile(a.name, fileHint);
      const cb = classifyFile(b.name, fileHint);
      if (ca.recommended !== cb.recommended) return ca.recommended ? -1 : 1;
      if (ca.muted !== cb.muted) return ca.muted ? 1 : -1;
      return a.name.toLowerCase().localeCompare(b.name.toLowerCase());
    });
  }, [data, filter, isFileMode, fileHint]);

  return (
    <CenterModal
      open={open}
      title={modalTitle}
      subtitle={undefined}
      size="lg"
      onClose={onClose}
      footer={
        <div className="flex items-center justify-between gap-3">
          <div className="text-[12.5px] font-mono-num text-[var(--text-muted)] truncate flex-1">
            {isFileMode ? (
              selectedFile ? (
                <>
                  已选：<span className="text-[var(--text-main)]">{selectedFile.path}</span>
                </>
              ) : (
                <>
                  目录：<span className="text-[var(--text-main)]">{data?.current || '—'}</span>
                </>
              )
            ) : (
              <>
                当前：<span className="text-[var(--text-main)]">{data?.current || '—'}</span>
              </>
            )}
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <SecondaryButton onClick={onClose}>取消</SecondaryButton>
            {isFileMode ? (
              <PrimaryButton
                disabled={!selectedFile}
                onClick={() => {
                  if (selectedFile) {
                    onSelect(selectedFile.path);
                    onClose();
                  }
                }}
              >
                <Check className="w-4 h-4" /> 选择此文件
              </PrimaryButton>
            ) : (
              <PrimaryButton
                disabled={!data?.current}
                onClick={() => {
                  if (data?.current) {
                    onSelect(data.current);
                    onClose();
                  }
                }}
              >
                <Check className="w-4 h-4" /> 选择当前目录
              </PrimaryButton>
            )}
          </div>
        </div>
      }
    >
      <div className="space-y-3">
        {/* Quick roots + Hidden toggle + Native OS Picker */}
        <div className="flex items-center justify-between gap-2 flex-wrap">
          <div className="flex items-center gap-1.5 flex-wrap">
            {(data?.quick_roots ?? []).map((r) => (
              <button
                key={r.path}
                type="button"
                onClick={() => browse(r.path)}
                className={`px-2.5 py-1 rounded-lg border text-[12px] flex items-center gap-1.5 transition cursor-pointer ${
                  data?.current === r.path
                    ? 'border-[var(--accent-cyan)] bg-sky-500/10 text-[var(--accent-cyan)]'
                    : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)]'
                }`}
              >
                <HardDrive className="w-3 h-3" />
                {r.label}
              </button>
            ))}
          </div>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={() => {
                const next = !showHidden;
                setShowHidden(next);
                browse(data?.current || initialPath || '', next);
              }}
              title="切换是否显示点开头的隐藏目录/文件"
              className={`px-2.5 py-1 rounded-lg border text-[12px] flex items-center gap-1 transition cursor-pointer ${
                showHidden
                  ? 'border-[var(--accent-primary)]/45 bg-[var(--accent-primary)]/10 text-[var(--accent-primary)]'
                  : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-muted)]'
              }`}
            >
              {showHidden ? <Eye className="w-3.5 h-3.5" /> : <EyeOff className="w-3.5 h-3.5" />}
              隐藏项
            </button>
            <button
              type="button"
              disabled={pickingOS}
              onClick={openNativePicker}
              className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1.5 transition cursor-pointer disabled:opacity-50"
            >
              <Monitor className="w-3.5 h-3.5" />
              {pickingOS ? '等待系统选择...' : '系统弹窗'}
            </button>
          </div>
        </div>

        {/* Address Bar + Up Button */}
        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={!data?.parent}
            onClick={() => data?.parent && browse(data.parent)}
            title="返回上一级目录"
            className="px-2.5 py-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] disabled:opacity-40 cursor-pointer shrink-0"
          >
            <ArrowUp className="w-4 h-4" />
          </button>
          <input
            value={pathInput}
            onChange={(e) => setPathInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                browse(pathInput);
              }
            }}
            placeholder={isFileMode ? '~/.ssh' : '/home/user/project'}
            className="flex-1 px-3 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] outline-none focus:border-[var(--accent-cyan)]"
          />
          <SecondaryButton onClick={() => browse(pathInput)}>跳转</SecondaryButton>
        </div>

        {/* Filter input */}
        <div className="flex items-center gap-2 px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40">
          <Search className="w-3.5 h-3.5 text-[var(--text-muted)]" />
          <input
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder={isFileMode ? '过滤当前目录下的文件夹与文件...' : '过滤当前目录下的文件夹...'}
            className="flex-1 bg-transparent text-[13px] outline-none placeholder:text-[var(--text-muted)]"
          />
        </div>

        {/* Directory & File List */}
        <div className="border border-[var(--border-subtle)] rounded-xl max-h-[320px] overflow-y-auto divide-y divide-[var(--border-subtle)]/60">
          {loading ? (
            <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">正在读取目录...</div>
          ) : filteredDirs.length === 0 && filteredFiles.length === 0 ? (
            <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">
              <FolderOpen className="w-6 h-6 mx-auto mb-2 opacity-40" />
              {isFileMode ? '当前目录下没有匹配的文件或子目录' : '当前目录下没有匹配的子文件夹，可直接点击下方「选择当前目录」'}
            </div>
          ) : (
            <>
              {filteredDirs.map((d) => (
                <div
                  key={d.path}
                  className="px-3.5 py-2.5 flex items-center justify-between gap-2 hover:bg-[var(--bg-hover)] transition group"
                >
                  <button
                    type="button"
                    onClick={() => browse(d.path)}
                    className="flex items-center gap-2.5 min-w-0 flex-1 text-left cursor-pointer"
                  >
                    {d.is_repo ? (
                      <FolderGit2 className="w-4 h-4 text-emerald-500 shrink-0" />
                    ) : (
                      <Folder className="w-4 h-4 text-[var(--text-muted)] shrink-0" />
                    )}
                    <span className="text-[13.5px] font-medium truncate">{d.name}</span>
                    {d.vcs_kind && (
                      <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-emerald-500/12 text-emerald-400 shrink-0">
                        {d.vcs_kind}
                      </span>
                    )}
                  </button>
                  {!isFileMode && (
                    <button
                      type="button"
                      onClick={() => {
                        onSelect(d.path);
                        onClose();
                      }}
                      className="opacity-80 group-hover:opacity-100 px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--accent-cyan)] hover:text-[var(--accent-cyan)] text-[12px] cursor-pointer transition shrink-0"
                    >
                      选中
                    </button>
                  )}
                </div>
              ))}

              {isFileMode &&
                filteredFiles.map((f) => {
                  const meta = classifyFile(f.name, fileHint);
                  const isSel = selectedFile?.path === f.path;
                  return (
                    <div
                      key={f.path}
                      onClick={() => setSelectedFile(f)}
                      onDoubleClick={() => {
                        onSelect(f.path);
                        onClose();
                      }}
                      className={`px-3.5 py-2.5 flex items-center justify-between gap-2 transition group cursor-pointer ${
                        isSel
                          ? 'bg-[var(--accent-primary)]/10'
                          : 'hover:bg-[var(--bg-hover)]'
                      } ${meta.muted ? 'opacity-60' : ''}`}
                    >
                      <div className="flex items-center gap-2.5 min-w-0 flex-1">
                        {meta.recommended && fileHint === 'ssh_key' ? (
                          <KeyRound className="w-4 h-4 text-emerald-500 shrink-0" />
                        ) : meta.recommended && fileHint === 'sqlite' ? (
                          <Database className="w-4 h-4 text-sky-400 shrink-0" />
                        ) : (
                          <File className="w-4 h-4 text-[var(--text-muted)] shrink-0" />
                        )}
                        <span className="text-[13.5px] font-mono-num truncate text-[var(--text-main)]">{f.name}</span>
                        {meta.badge && (
                          <span
                            className={`text-[10.5px] font-mono-num px-1.5 py-0.5 rounded shrink-0 ${
                              meta.recommended
                                ? 'bg-emerald-500/12 text-emerald-400'
                                : 'bg-[var(--bg-subtle)] text-[var(--text-muted)]'
                            }`}
                          >
                            {meta.badge}
                          </span>
                        )}
                      </div>
                      <div className="flex items-center gap-2.5 shrink-0">
                        <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">
                          {formatFileSize(f.size)}
                        </span>
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            onSelect(f.path);
                            onClose();
                          }}
                          className="opacity-80 group-hover:opacity-100 px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--accent-cyan)] hover:text-[var(--accent-cyan)] text-[12px] cursor-pointer transition"
                        >
                          选中
                        </button>
                      </div>
                    </div>
                  );
                })}
            </>
          )}
        </div>
      </div>
    </CenterModal>
  );
}

import { useEffect, useMemo, useState } from 'react';
import {
  ArrowUp,
  Check,
  Folder,
  FolderGit2,
  FolderOpen,
  HardDrive,
  Monitor,
  Search,
} from 'lucide-react';
import { api, type FSListResponse } from '../lib/api';
import { CenterModal, PrimaryButton, SecondaryButton, useToast } from './Primitives';

export function FolderPickerModal({
  open,
  initialPath,
  onClose,
  onSelect,
}: {
  open: boolean;
  initialPath?: string;
  onClose: () => void;
  onSelect: (fullPath: string) => void;
}) {
  const toast = useToast();
  const [data, setData] = useState<FSListResponse | null>(null);
  const [pathInput, setPathInput] = useState('');
  const [filter, setFilter] = useState('');
  const [loading, setLoading] = useState(false);
  const [pickingOS, setPickingOS] = useState(false);

  const browse = async (targetPath: string) => {
    setLoading(true);
    try {
      const res = await api.fsList(targetPath);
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
    browse(initialPath || '');
  }, [open]);

  const openNativePicker = async () => {
    setPickingOS(true);
    try {
      const res = await api.fsPickDir(data?.current || initialPath || '');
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

  return (
    <CenterModal
      open={open}
      title="选择本地项目文件夹"
      subtitle="直接浏览本机目录，Git / SVN 仓库会自动置顶标记"
      size="lg"
      onClose={onClose}
      footer={
        <div className="flex items-center justify-between gap-3">
          <div className="text-[12.5px] font-mono-num text-[var(--text-muted)] truncate flex-1">
            当前：<span className="text-[var(--text-main)]">{data?.current || '—'}</span>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <SecondaryButton onClick={onClose}>取消</SecondaryButton>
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
          </div>
        </div>
      }
    >
      <div className="space-y-3">
        {/* Quick roots + Native OS Picker */}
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
          <button
            type="button"
            disabled={pickingOS}
            onClick={openNativePicker}
            className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1.5 transition cursor-pointer disabled:opacity-50"
          >
            <Monitor className="w-3.5 h-3.5" />
            {pickingOS ? '等待系统选择...' : '系统弹窗选择'}
          </button>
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
            placeholder="/home/user/project"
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
            placeholder="过滤当前目录下的文件夹..."
            className="flex-1 bg-transparent text-[13px] outline-none placeholder:text-[var(--text-muted)]"
          />
        </div>

        {/* Directory List */}
        <div className="border border-[var(--border-subtle)] rounded-xl max-h-[300px] overflow-y-auto divide-y divide-[var(--border-subtle)]/60">
          {loading ? (
            <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">正在读取目录...</div>
          ) : filteredDirs.length === 0 ? (
            <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">
              <FolderOpen className="w-6 h-6 mx-auto mb-2 opacity-40" />
              当前目录下没有匹配的子文件夹，可直接点击下方「选择当前目录」
            </div>
          ) : (
            filteredDirs.map((d) => (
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
              </div>
            ))
          )}
        </div>
      </div>
    </CenterModal>
  );
}

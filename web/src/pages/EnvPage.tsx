import { useEffect, useState } from 'react';
import { Copy, KeyRound, Plus, Upload } from 'lucide-react';
import { api, type EnvDiffEntry, type EnvVar } from '../lib/api';
import {
  AetherSwitch,
  CenterModal,
  ConfirmAction,
  GlassCard,
  PrimaryButton,
  SecondaryButton,
  SegmentedTabs,
  useToast,
} from '../components/Primitives';

export function EnvPage({
  workspaceId,
  workspaceName,
  fixedEnvName,
  onChanged,
  onCountChange,
}: {
  workspaceId: string;
  workspaceName: string;
  /** When provided by EnvironmentsPage, binds directly to the selected environment's .env namespace */
  fixedEnvName?: string;
  onChanged?: () => void;
  onCountChange?: (count: number) => void;
}) {
  const toast = useToast();
  const [mode, setMode] = useState<'dev' | 'staging' | 'prod' | 'diff'>('dev');
  const [vars, setVars] = useState<EnvVar[]>([]);
  const [diffList, setDiffList] = useState<EnvDiffEntry[]>([]);

  const [newKey, setNewKey] = useState('');
  const [newVal, setNewVal] = useState('');
  const [newSecret, setNewSecret] = useState(true);
  const [newNote, setNewNote] = useState('');
  const [searchKey, setSearchKey] = useState('');

  const [importOpen, setImportOpen] = useState(false);
  const [importText, setImportText] = useState('APP_PORT=8080\nDATABASE_URL=postgres://user:pass@127.0.0.1/app\n');

  const activeEnv = fixedEnvName || (mode === 'diff' ? 'staging' : mode);

  const load = async () => {
    if (!fixedEnvName && mode === 'diff') {
      setDiffList(await api.diffEnv(workspaceId, 'dev', 'staging'));
    } else {
      const list = await api.listEnv(workspaceId, activeEnv);
      setVars(list);
      onCountChange?.(list.length);
    }
  };

  useEffect(() => {
    load();
  }, [workspaceId, mode, fixedEnvName]);

  const copyText = async (txt: string, msg: string) => {
    await navigator.clipboard.writeText(txt).catch(() => {});
    toast(msg);
  };

  const addVar = async () => {
    if (!newKey.trim() || (!fixedEnvName && mode === 'diff')) return;
    await api.upsertEnv(workspaceId, {
      env_name: activeEnv,
      var_key: newKey.trim(),
      value: newVal,
      is_secret: newSecret,
      note: newNote.trim(),
    });
    setNewKey('');
    setNewVal('');
    setNewNote('');
    await load();
    onChanged?.();
    toast('变量已加密保存');
  };

  const runCmd = `devgent-box run --workspace ${workspaceName} --env ${activeEnv} -- go run ./...`;

  return (
    <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
      <div className="flex items-center justify-between flex-wrap gap-3">
        {fixedEnvName ? (
          <div className="flex items-center gap-2 text-[13px] text-[var(--text-sub)]">
            <KeyRound className="w-4 h-4 text-amber-400" />
            <span>
              变量组 <span className="font-code font-medium text-[var(--text-main)]">{fixedEnvName}</span>
            </span>
          </div>
        ) : (
          <SegmentedTabs
            value={mode}
            onChange={setMode}
            items={[
              { id: 'dev', label: 'dev' },
              { id: 'staging', label: 'staging' },
              { id: 'prod', label: 'prod' },
              { id: 'diff', label: '变量对比' },
            ]}
          />
        )}

        <div className="flex items-center gap-2">
          <SecondaryButton onClick={() => setImportOpen(true)} className="py-1.5 px-3 text-[12.5px]">
            <Upload className="w-3.5 h-3.5" /> 导入 .env
          </SecondaryButton>
          <SecondaryButton
            onClick={async () => {
              const res = await api.exportEnvExample(workspaceId, activeEnv);
              copyText(res.content, '已复制 .env.example');
            }}
            className="py-1.5 px-3 text-[12.5px]"
          >
            导出模板
          </SecondaryButton>
          <SecondaryButton
            onClick={() => copyText(runCmd, '已复制注入启动命令')}
            className="py-1.5 px-3 text-[12.5px]"
          >
            <Copy className="w-3.5 h-3.5" /> 启动命令
          </SecondaryButton>
        </div>
      </div>

      {!fixedEnvName && mode === 'diff' ? (
        <GlassCard className="p-5 space-y-3">
          {diffList.filter((d) => d.status !== 'both').length === 0 ? (
            <div className="py-6 text-[13.5px] text-emerald-400">dev 与 staging 键名完全一致</div>
          ) : (
            diffList
              .filter((d) => d.status !== 'both')
              .map((d) => (
                <div
                  key={d.key}
                  onClick={() => {
                    setNewKey(d.key);
                    setNewSecret(d.is_secret);
                    setNewNote(d.note || '');
                    setMode(d.status === 'missing_in_b' ? 'staging' : 'dev');
                    toast(`已切到 ${d.status === 'missing_in_b' ? 'staging' : 'dev'} 并预填 ${d.key}`);
                  }}
                  className="p-3.5 rounded-xl border border-amber-500/35 bg-amber-500/5 hover:bg-amber-500/10 flex items-center justify-between gap-4 cursor-pointer transition"
                >
                  <div>
                    <div className="font-mono-num text-[13.5px] font-semibold text-amber-400">{d.key}</div>
                    <div className="text-[12.5px] text-[var(--text-sub)] mt-0.5">
                      {d.status === 'missing_in_b' ? 'staging 缺失 · 点击补齐 →' : 'dev 缺失 · 点击补齐 →'}
                    </div>
                  </div>
                  <span className="px-2 py-0.5 rounded-lg text-[11.5px] font-mono-num bg-amber-500/15 text-amber-400">
                    {d.is_secret ? '密文' : '明文'}
                  </span>
                </div>
              ))
          )}
        </GlassCard>
      ) : (
        <div className="space-y-4">
          <GlassCard className="p-4">
            <div className="grid grid-cols-1 md:grid-cols-12 gap-2.5 items-center">
              <input
                name="devgent_env_key"
                autoComplete="off"
                data-lpignore="true"
                data-1p-ignore="true"
                value={newKey}
                onChange={(e) => setNewKey(e.target.value)}
                placeholder="变量名"
                className="field-input md:col-span-3 font-mono-num text-[13px]"
              />
              <input
                name="devgent_env_val"
                autoComplete="new-password"
                data-lpignore="true"
                data-1p-ignore="true"
                value={newVal}
                onChange={(e) => setNewVal(e.target.value)}
                type={newSecret ? 'password' : 'text'}
                placeholder="变量值"
                className="field-input md:col-span-4 font-mono-num text-[13px]"
              />
              <input
                name="devgent_env_note"
                autoComplete="off"
                value={newNote}
                onChange={(e) => setNewNote(e.target.value)}
                placeholder="备注"
                className="field-input md:col-span-2 text-[13px]"
              />
              <div className="md:col-span-1 flex items-center justify-center gap-1.5 text-[12.5px] text-[var(--text-sub)]">
                <AetherSwitch size="sm" checked={newSecret} onChange={setNewSecret} />
                <span>加密</span>
              </div>
              <PrimaryButton onClick={addVar} className="md:col-span-2 py-2 text-[13px]">
                <Plus className="w-4 h-4" /> 保存
              </PrimaryButton>
            </div>
          </GlassCard>

          <GlassCard className="p-4 space-y-3">
            <div className="flex items-center justify-between gap-3">
              <span className="text-[12.5px] text-[var(--text-muted)]">共 {vars.length} 项变量</span>
              <input
                value={searchKey}
                onChange={(e) => setSearchKey(e.target.value)}
                placeholder="搜索变量名..."
                className="field-input py-1 px-3 w-52 text-[12.5px] font-mono-num"
              />
            </div>
            {vars.length === 0 ? (
              <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">当前环境暂无环境变量</div>
            ) : (
              <div className="overflow-x-auto rounded-xl border border-[var(--border-subtle)]">
                <table className="w-full text-left border-collapse font-mono-num text-[13px]">
                  <thead className="bg-[var(--bg-elevated)] text-[var(--text-muted)] text-[12px]">
                    <tr>
                      <th className="py-2.5 px-4 border-b border-[var(--border-subtle)]">变量名</th>
                      <th className="py-2.5 px-4 border-b border-[var(--border-subtle)]">存储方式</th>
                      <th className="py-2.5 px-4 border-b border-[var(--border-subtle)]">值</th>
                      <th className="py-2.5 px-4 border-b border-[var(--border-subtle)]">备注</th>
                      <th className="py-2.5 px-4 border-b border-[var(--border-subtle)] text-right">操作</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[var(--border-subtle)]">
                    {vars
                      .filter((v) => !searchKey.trim() || v.var_key.toLowerCase().includes(searchKey.trim().toLowerCase()))
                      .map((v) => (
                        <tr
                          key={v.id}
                          onClick={() => {
                            setNewKey(v.var_key);
                            setNewVal(v.is_secret ? '' : v.value);
                            setNewSecret(v.is_secret);
                            setNewNote(v.note || '');
                            toast(`已回填 ${v.var_key}`);
                          }}
                          className="hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                        >
                          <td className="py-2.5 px-4 text-[var(--text-main)] font-semibold">{v.var_key}</td>
                          <td className="py-2.5 px-4">
                            <span
                              className={`px-2 py-0.5 rounded text-[11px] font-sans ${
                                v.is_secret ? 'bg-amber-500/12 text-amber-400' : 'bg-[var(--bg-elevated)] text-[var(--text-sub)]'
                              }`}
                            >
                              {v.is_secret ? '加密密文' : '普通文本'}
                            </span>
                          </td>
                          <td className="py-2.5 px-4 text-[var(--text-muted)]">{v.is_secret ? '••••••••' : v.value}</td>
                          <td className="py-2.5 px-4 font-sans text-[13px] text-[var(--text-sub)]">{v.note || '—'}</td>
                          <td className="py-2.5 px-4 text-right" onClick={(e) => e.stopPropagation()}>
                            <ConfirmAction
                              onConfirm={async () => {
                                await api.deleteEnv(v.id);
                                await load();
                                onChanged?.();
                                toast(`已删除 ${v.var_key}`);
                              }}
                            />
                          </td>
                        </tr>
                      ))}
                  </tbody>
                </table>
              </div>
            )}
          </GlassCard>
        </div>
      )}

      <CenterModal
        open={importOpen}
        title={`批量导入 .env (${activeEnv})`}
        size="lg"
        onClose={() => setImportOpen(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setImportOpen(false)}>取消</SecondaryButton>
            <PrimaryButton
              onClick={async () => {
                const res = await api.importEnv(workspaceId, activeEnv, importText);
                setImportOpen(false);
                await load();
                onChanged?.();
                toast(`已导入 ${res.imported} 项变量`);
              }}
            >
              导入
            </PrimaryButton>
          </div>
        }
      >
        <textarea
          rows={10}
          value={importText}
          onChange={(e) => setImportText(e.target.value)}
          className="field-input font-mono-num text-[13px]"
        />
      </CenterModal>
    </div>
  );
}

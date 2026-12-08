import { useEffect, useState } from 'react';
import { Copy, Plus, Upload } from 'lucide-react';
import { api, type EnvDiffEntry, type EnvVar } from '../lib/api';
import { AetherSwitch, CenterModal, ConfirmAction, GlassCard, PrimaryButton, SegmentedTabs, useToast } from '../components/Primitives';

export function EnvPage({ workspaceId, workspaceName }: { workspaceId: string; workspaceName: string }) {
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

  const load = async () => {
    if (mode === 'diff') {
      setDiffList(await api.diffEnv(workspaceId, 'dev', 'staging'));
    } else {
      setVars(await api.listEnv(workspaceId, mode));
    }
  };

  useEffect(() => {
    load();
  }, [workspaceId, mode]);

  const copyText = async (txt: string, msg: string) => {
    await navigator.clipboard.writeText(txt).catch(() => {});
    toast(msg);
  };

  const addVar = async () => {
    if (!newKey.trim() || mode === 'diff') return;
    await api.upsertEnv(workspaceId, {
      env_name: mode,
      var_key: newKey.trim(),
      value: newVal,
      is_secret: newSecret,
      note: newNote.trim(),
    });
    setNewKey('');
    setNewVal('');
    setNewNote('');
    load();
    toast('环境变量已加密保存');
  };

  const activeEnv = mode === 'diff' ? 'staging' : mode;
  const runCmd = `devgent-box run --workspace ${workspaceName} --env ${activeEnv} -- go run ./...`;

  return (
    <div className="space-y-5 stagger-in">
      <div className="flex items-center justify-between flex-wrap gap-3">
        <SegmentedTabs
          value={mode}
          onChange={setMode}
          items={[
            { id: 'dev', label: 'dev' },
            { id: 'staging', label: 'staging' },
            { id: 'prod', label: 'prod' },
            { id: 'diff', label: '环境对比' },
          ]}
        />

        <div className="flex items-center gap-2.5">
          <button
            onClick={() => setImportOpen(true)}
            className="btn-press px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[13px] text-[var(--text-sub)] flex items-center gap-1.5 cursor-pointer"
          >
            <Upload className="w-3.5 h-3.5" /> 导入 .env
          </button>
          <button
            onClick={async () => {
              const res = await api.exportEnvExample(workspaceId, activeEnv);
              copyText(res.content, '已复制 .env.example');
            }}
            className="btn-press px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[13px] text-[var(--text-sub)] cursor-pointer"
          >
            .env.example
          </button>
          <button
            onClick={() => copyText(runCmd, '已复制内存注入启动命令')}
            className="btn-press px-3.5 py-2 rounded-xl border border-[var(--border-bright)] bg-cyan-500/15 text-[13px] font-medium text-[var(--accent-cyan)] flex items-center gap-1.5 cursor-pointer"
          >
            <Copy className="w-3.5 h-3.5" /> 复制 run 命令
          </button>
        </div>
      </div>

      {mode === 'diff' ? (
        <GlassCard className="p-6 space-y-3">
          {diffList.filter((d) => d.status !== 'both').length === 0 ? (
            <div className="py-6 text-[14px] text-emerald-400">dev 与 staging 键名完全一致</div>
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
                  title="点击直接切到缺失环境补齐该变量"
                  className="p-4 rounded-xl border border-amber-500/35 bg-amber-500/5 hover:bg-amber-500/10 flex items-center justify-between gap-4 cursor-pointer transition"
                >
                  <div>
                    <div className="font-mono-num text-[14px] font-semibold text-amber-400">{d.key}</div>
                    <div className="text-[13px] text-[var(--text-sub)] mt-0.5">
                      {d.status === 'missing_in_b' ? 'staging 缺失 · 点击补齐 →' : 'dev 缺失 · 点击补齐 →'}
                    </div>
                  </div>
                  <span className="px-2.5 py-1 rounded-lg text-[12px] font-mono-num bg-amber-500/15 text-amber-400">
                    {d.is_secret ? 'SECRET' : 'PLAIN'}
                  </span>
                </div>
              ))
          )}
        </GlassCard>
      ) : (
        <div className="space-y-5">
          <GlassCard className="p-4">
            <div className="grid grid-cols-1 md:grid-cols-12 gap-3 items-center">
              <input value={newKey} onChange={(e) => setNewKey(e.target.value)} placeholder="KEY" className="field-input md:col-span-3 font-mono-num" />
              <input value={newVal} onChange={(e) => setNewVal(e.target.value)} type={newSecret ? 'password' : 'text'} placeholder="VALUE" className="field-input md:col-span-3 font-mono-num" />
              <input value={newNote} onChange={(e) => setNewNote(e.target.value)} placeholder="说明（可选）" className="field-input md:col-span-3" />
              <div className="md:col-span-1 flex items-center gap-2 text-[13px] text-[var(--text-sub)]">
                <AetherSwitch checked={newSecret} onChange={setNewSecret} />
                <span>密文</span>
              </div>
              <button onClick={addVar} className="btn-press md:col-span-2 py-2.5 rounded-xl border border-[var(--border-bright)] bg-cyan-500/15 text-[14px] font-medium text-[var(--accent-cyan)] flex items-center justify-center gap-1 cursor-pointer">
                <Plus className="w-4 h-4" /> 保存
              </button>
            </div>
          </GlassCard>

          <GlassCard className="p-5 space-y-3">
            <div className="flex items-center justify-between gap-3">
              <span className="text-[13px] font-mono-num text-[var(--text-muted)]">
                {vars.length} 项
              </span>
              <input
                value={searchKey}
                onChange={(e) => setSearchKey(e.target.value)}
                placeholder="筛选键名..."
                className="field-input py-1 px-3 w-52 text-[12.5px] font-mono-num"
              />
            </div>
            {vars.length === 0 ? (
              <div className="py-10 text-center text-[14px] text-[var(--text-muted)]">{mode} 环境暂无变量</div>
            ) : (
              <div className="overflow-x-auto rounded-xl border border-[var(--border-subtle)]">
                <table className="w-full text-left border-collapse font-mono-num text-[13.5px]">
                  <thead className="bg-[var(--bg-elevated)] text-[var(--text-muted)] text-[12.5px]">
                    <tr>
                      <th className="py-3 px-4 border-b border-[var(--border-subtle)]">键名</th>
                      <th className="py-3 px-4 border-b border-[var(--border-subtle)]">类型</th>
                      <th className="py-3 px-4 border-b border-[var(--border-subtle)]">值</th>
                      <th className="py-3 px-4 border-b border-[var(--border-subtle)]">说明</th>
                      <th className="py-3 px-4 border-b border-[var(--border-subtle)] text-right">操作</th>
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
                            toast(`已回填 ${v.var_key} 到上方编辑栏`);
                          }}
                          className="hover:bg-[var(--bg-hover)] cursor-pointer"
                        >
                        <td className="py-3 px-4 text-[var(--accent-cyan)] font-semibold">{v.var_key}</td>
                        <td className="py-3 px-4">
                          <span className={`px-2 py-0.5 rounded text-[12px] ${v.is_secret ? 'bg-amber-500/15 text-amber-400' : 'bg-slate-500/15 text-[var(--text-sub)]'}`}>
                            {v.is_secret ? 'SECRET' : 'PLAIN'}
                          </span>
                        </td>
                        <td className="py-3 px-4 text-[var(--text-muted)]">{v.is_secret ? '••••••••' : v.value}</td>
                        <td className="py-3 px-4 font-sans text-[13.5px] text-[var(--text-sub)]">{v.note || '—'}</td>
                        <td className="py-3 px-4 text-right">
                          <ConfirmAction
                            onConfirm={async () => {
                              await api.deleteEnv(v.id);
                              load();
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
        title={`导入 .env (${activeEnv})`}
        size="lg"
        onClose={() => setImportOpen(false)}
        footer={
          <div className="flex justify-end gap-3">
            <button onClick={() => setImportOpen(false)} className="px-4 py-2 rounded-xl text-[14px] text-[var(--text-muted)] cursor-pointer">取消</button>
            <PrimaryButton
              onClick={async () => {
                const res = await api.importEnv(workspaceId, activeEnv, importText);
                setImportOpen(false);
                load();
                toast(`已导入 ${res.imported} 项变量`);
              }}
            >
              导入
            </PrimaryButton>
          </div>
        }
      >
        <textarea rows={10} value={importText} onChange={(e) => setImportText(e.target.value)} className="field-input font-mono-num text-[13px]" />
      </CenterModal>
    </div>
  );
}

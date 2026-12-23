import { useEffect, useState } from 'react';
import { FolderOpen, Loader2 } from 'lucide-react';
import { api, type SSHHost } from '../lib/api';
import {
  CenterModal,
  ChoicePills,
  FormField,
  FormSection,
  PrimaryButton,
  SecondaryButton,
  useToast,
} from './Primitives';
import { FolderPickerModal } from './FolderPickerModal';

const INITIAL_FORM = {
  alias: '',
  host: '',
  port: 22,
  username: 'root',
  auth_type: 'key' as 'key' | 'password' | 'agent',
  key_path: '~/.ssh/id_ed25519',
  passphrase: '',
  secret: '',
};

export function QuickSSHModal({
  open,
  onClose,
  onCreated,
}: {
  open: boolean;
  onClose: () => void;
  onCreated: (host: SSHHost) => void;
}) {
  const toast = useToast();
  const [form, setForm] = useState(INITIAL_FORM);
  const [testing, setTesting] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; msg: string } | null>(null);
  const [keyPickerOpen, setKeyPickerOpen] = useState(false);

  useEffect(() => {
    if (open) {
      setForm(INITIAL_FORM);
      setTestResult(null);
    }
  }, [open]);

  const buildPayload = () => ({
    alias: form.alias.trim() || `${form.username || 'root'}@${form.host.trim()}`,
    host: form.host.trim(),
    port: Number(form.port) || 22,
    username: form.username.trim() || 'root',
    auth_type: form.auth_type,
    key_path: form.auth_type === 'key' ? form.key_path.trim() : '',
    passphrase: form.auth_type === 'key' ? form.passphrase : '',
    secret: form.auth_type === 'agent' ? '' : form.secret,
    read_only: true,
    allowed_roots: ['/var/log', '/srv'],
  });

  const handleTest = async () => {
    if (!form.host.trim()) {
      toast('请先填写跳板机主机地址', 'err');
      return;
    }
    setTesting(true);
    setTestResult(null);
    try {
      const res = await api.testUnsavedServer(buildPayload() as any);
      if (res.ok) {
        setTestResult({ ok: true, msg: `连通正常 · ${res.latency_ms ?? 0}ms` });
      } else {
        setTestResult({ ok: false, msg: res.error || 'SSH 连接失败' });
      }
    } catch (e: any) {
      setTestResult({ ok: false, msg: e?.message || 'SSH 连接失败' });
    } finally {
      setTesting(false);
    }
  };

  const handleSave = async () => {
    if (!form.host.trim()) {
      toast('请填写跳板机主机地址', 'err');
      return;
    }
    setSaving(true);
    try {
      const created = await api.createServer('global', buildPayload() as any);
      toast(`已创建跳板机「${created.alias}」并自动选中`, 'ok');
      onCreated(created);
      onClose();
    } catch (e: any) {
      toast(e?.message || '创建跳板机失败', 'err');
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <CenterModal
        open={open}
        title="新建 SSH 跳板机"
        size="md"
        onClose={onClose}
        footer={
          <div className="flex items-center justify-between gap-2">
            <SecondaryButton onClick={handleTest} disabled={testing || saving}>
              {testing && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              {testing ? '测试中...' : '测试连通'}
            </SecondaryButton>
            <div className="flex items-center gap-2">
              <SecondaryButton onClick={onClose} disabled={saving}>
                取消
              </SecondaryButton>
              <PrimaryButton onClick={handleSave} disabled={saving}>
                {saving && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                保存并选中
              </PrimaryButton>
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          {testResult && (
            <div
              className={`px-3.5 py-2.5 rounded-xl border text-[12.5px] font-mono-num ${
                testResult.ok
                  ? 'border-emerald-500/35 bg-emerald-500/10 text-emerald-500'
                  : 'border-rose-500/35 bg-rose-500/10 text-rose-400'
              }`}
            >
              {testResult.msg}
            </div>
          )}

          <FormSection title="跳板机连接">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <FormField label="别名" required>
                <input
                  value={form.alias}
                  onChange={(e) => setForm({ ...form, alias: e.target.value })}
                  placeholder="生产跳板机"
                  className="field-input"
                />
              </FormField>
              <FormField label="主机地址" required>
                <input
                  value={form.host}
                  onChange={(e) => setForm({ ...form, host: e.target.value })}
                  placeholder="10.0.0.1"
                  className="field-input font-mono-num"
                />
              </FormField>
              <FormField label="端口" required>
                <input
                  type="number"
                  value={form.port}
                  onChange={(e) => setForm({ ...form, port: Number(e.target.value) })}
                  className="field-input font-mono-num"
                />
              </FormField>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <FormField label="用户名" required>
                <input
                  value={form.username}
                  onChange={(e) => setForm({ ...form, username: e.target.value })}
                  className="field-input font-mono-num"
                />
              </FormField>
              <FormField label="认证方式" className="sm:col-span-2">
                <ChoicePills
                  value={form.auth_type}
                  onChange={(v) => setForm({ ...form, auth_type: v })}
                  options={[
                    { value: 'key', label: 'SSH 私钥' },
                    { value: 'password', label: '密码' },
                    { value: 'agent', label: 'ssh-agent' },
                  ]}
                />
              </FormField>
            </div>

            {form.auth_type === 'key' && (
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                <FormField label="私钥路径" className="sm:col-span-2">
                  <div className="flex items-center gap-1.5">
                    <input
                      value={form.key_path}
                      onChange={(e) => setForm({ ...form, key_path: e.target.value })}
                      className="field-input font-mono-num flex-1 min-w-0"
                    />
                    <button
                      type="button"
                      onClick={() => setKeyPickerOpen(true)}
                      title="浏览选择本机私钥文件"
                      className="btn-press h-[36px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 shrink-0 cursor-pointer"
                    >
                      <FolderOpen className="w-3.5 h-3.5" />
                      选择
                    </button>
                  </div>
                </FormField>
                <FormField label="私钥口令">
                  <input
                    type="password"
                    autoComplete="new-password"
                    value={form.passphrase}
                    onChange={(e) => setForm({ ...form, passphrase: e.target.value })}
                    className="field-input font-mono-num"
                  />
                </FormField>
              </div>
            )}

            {form.auth_type === 'password' && (
              <FormField label="登录密码" required>
                <input
                  type="password"
                  autoComplete="new-password"
                  value={form.secret}
                  onChange={(e) => setForm({ ...form, secret: e.target.value })}
                  className="field-input font-mono-num"
                />
              </FormField>
            )}
          </FormSection>
        </div>
      </CenterModal>

      <FolderPickerModal
        open={keyPickerOpen}
        mode="file"
        fileHint="ssh_key"
        initialPath={form.key_path || '~/.ssh'}
        onClose={() => setKeyPickerOpen(false)}
        onSelect={(p) => setForm((prev) => ({ ...prev, key_path: p }))}
      />
    </>
  );
}

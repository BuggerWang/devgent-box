import type { ModuleID } from '../lib/api';

export type ShellTabID =
  | 'overview'
  | 'memory'
  | 'databases'
  | 'search'
  | 'servers'
  | 'tasks'
  | 'projects'
  | 'environments'
  | 'extensions'
  | 'access';

export const TAB_MODULE_MAP: Record<ShellTabID, ModuleID> = {
  overview: 'core',
  memory: 'memory',
  extensions: 'core',
  access: 'core',
  projects: 'code',
  tasks: 'workflow',
  environments: 'workflow',
  databases: 'data',
  search: 'data',
  servers: 'ops',
};

export const TAB_LABELS: Record<string, string> = {
  overview: '总览',
  memory: '记忆',
  databases: '数据库',
  search: '检索',
  servers: '服务器',
  tasks: '任务',
  projects: '代码库',
  environments: '环境',
  extensions: '扩展',
  access: '接入',
};

export function isModuleEnabled(enabled: ModuleID[] | undefined, id: ModuleID): boolean {
  if (id === 'core') return true;
  if (!enabled || enabled.length === 0) return true;
  return enabled.includes(id);
}

export function isTabEnabled(enabled: ModuleID[] | undefined, tab: ShellTabID): boolean {
  return isModuleEnabled(enabled, TAB_MODULE_MAP[tab]);
}

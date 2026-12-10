// 前端本地任务：上传等不经过后端 job 的任务，供左上角进度环统一展示。

const tasks = new Map();
let seq = 0;

function emit() {
  for (const fn of listeners) {
    try { fn(); } catch { /* 忽略 */ }
  }
  window.dispatchEvent(new CustomEvent('hp:tasks-changed'));
}

const listeners = new Set();

export function subscribeTasks(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function createTask({ title, detail = '' }) {
  const id = `local-${Date.now()}-${++seq}`;
  tasks.set(id, {
    id, app_id: title, detail, progress: 0, status: 'running',
    log: detail, local: true, startedAt: Date.now(),
  });
  emit();
  return id;
}

export function updateTask(id, patch) {
  const t = tasks.get(id);
  if (!t) return;
  Object.assign(t, patch);
  emit();
}

export function finishTask(id, status, log) {
  const t = tasks.get(id);
  if (!t) return;
  t.status = status;
  if (log) t.log = log;
  t.progress = status === 'success' ? 100 : t.progress;
  emit();
}

export function listTasks() {
  return [...tasks.values()];
}

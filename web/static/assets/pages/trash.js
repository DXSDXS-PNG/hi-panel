// 回收站：恢复或永久删除已删除的文件。

import { api } from '../api.js';
import {
  esc, icon, fmtBytes, fmtDate, toast, confirmDialog, emptyState, badge,
} from '../ui.js';

export async function render(root) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div><h2>回收站</h2></div>
        <div class="actions">
          <button class="btn btn-ghost" id="trash-refresh">${icon('refresh', 15)} 刷新</button>
          <button class="btn btn-danger" id="trash-empty">${icon('trash', 15)} 清空回收站</button>
        </div>
      </div>
      <div class="card">
        <div id="trash-table"></div>
      </div>
    </div>`;

  const box = root.querySelector('#trash-table');
  root.querySelector('#trash-refresh').addEventListener('click', () => load(true));
  root.querySelector('#trash-empty').addEventListener('click', async () => {
    const ok = await confirmDialog({
      title: '清空回收站',
      message: '确认清空回收站？',
      confirmText: '清空',
      requireText: '清空',
    });
    if (!ok) return;
    try {
      await api.emptyTrash();
      toast('回收站已清空');
      load();
    } catch (err) {
      toast(err.message, 'error');
    }
  });

  async function load(notify = false) {
    try {
      const res = await api.trash();
      renderTable(res.items || []);
      if (notify) toast('已刷新');
    } catch (err) {
      box.innerHTML = `<div style="padding:20px"><div class="notice danger">${esc(err.message)}</div></div>`;
    }
  }

  function renderTable(items) {
    if (!items.length) {
      box.innerHTML = emptyState({ iconName: 'trash', title: '回收站是空的' });
      return;
    }
    box.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>名称</th><th class="hide-sm">原位置</th><th class="num hide-sm">大小</th><th class="hide-sm">删除时间</th><th></th></tr></thead>
      <tbody>${items.map((it) => `<tr>
        <td><div class="file-name">${icon(it.dir ? 'folder' : 'file', 16)}<span>${esc(it.name)}</span>${it.dir ? badge('目录', 'gray') : ''}</div></td>
        <td class="hide-sm tiny mono">${esc(it.original)}</td>
        <td class="num hide-sm tiny">${it.dir ? '—' : fmtBytes(it.size)}</td>
        <td class="hide-sm tiny muted">${fmtDate(it.deleted_at)}</td>
        <td><div class="actions">
          <button class="btn btn-ghost btn-sm" data-restore="${esc(it.id)}">${icon('refresh', 13)} 恢复</button>
          <button class="btn-icon danger" data-purge="${esc(it.id)}" title="永久删除">${icon('trash', 15)}</button>
        </div></td>
      </tr>`).join('')}</tbody>
    </table></div>`;
    box.querySelectorAll('[data-restore]').forEach((b) => {
      b.addEventListener('click', () => restore(b.dataset.restore));
    });
    box.querySelectorAll('[data-purge]').forEach((b) => {
      b.addEventListener('click', () => purge(b.dataset.purge));
    });
  }

  async function restore(id) {
    try {
      await api.restoreTrash(id);
      toast('已恢复到原位置');
      load();
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function purge(id) {
    const ok = await confirmDialog({
      title: '永久删除',
      message: '确认永久删除？',
      confirmText: '删除',
    });
    if (!ok) return;
    try {
      await api.purgeTrash(id);
      toast('已永久删除');
      load();
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  await load();
}

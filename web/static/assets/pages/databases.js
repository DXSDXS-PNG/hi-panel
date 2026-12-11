// 数据库管理：Docker MySQL / MariaDB 实例中的数据库。

import { api } from '../api.js';
import {
  esc, icon, toast, modal, confirmDialog, badge, emptyState,
} from '../ui.js';

let state = { instances: [], container: '', databases: [], stopped: false };

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-actions">
        <button class="btn btn-ghost" id="db-refresh">${icon('refresh', 15)} 刷新</button>
        <button class="btn btn-primary" id="db-create">${icon('plus', 15)} 新建数据库</button>
      </div>
      <div id="db-instances" style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:8px"></div>
      <div id="db-running-note" class="tiny muted" style="margin-bottom:12px"></div>
      <div id="db-notice"></div>
      <div class="card" id="db-list-card" style="display:none">
        <div class="card-head"><div><h3>数据库列表</h3></div></div>
        <div id="db-table"></div>
      </div>
    </div>`;

  root.querySelector('#db-refresh').addEventListener('click', () => load(true));
  root.querySelector('#db-create').addEventListener('click', () => openCreate(ctx));

  async function load(notify = false) {
    try {
      const res = await api.databases();
      state.instances = res.instances || [];
      if (!state.instances.some((i) => i.container === state.container)) {
        state.container = state.instances[0]?.container || '';
      }
      renderInstances();
      if (!state.container) {
        state.databases = [];
        renderTable();
        return;
      }
      const list = await api.databaseList(state.container);
      state.databases = list.databases || [];
      state.stopped = false;
      // 容器可能在查询时被自动启动，重新读取实例状态。
      const refreshed = await api.databases();
      state.instances = refreshed.instances || state.instances;
      if (!state.instances.some((i) => i.container === state.container)) {
        state.container = state.instances[0]?.container || '';
      }
      renderInstances();
      renderTable();
      if (notify) toast('已刷新');
    } catch (err) {
      if (err.data?.stopped) {
        state.stopped = true;
        state.databases = [];
        renderTable();
        return;
      }
      root.querySelector('#db-table').innerHTML = notice(err.message);
    }
  }

  function renderInstances() {
    const box = root.querySelector('#db-instances');
    const listCard = root.querySelector('#db-list-card');
    const createBtn = root.querySelector('#db-create');
    if (!state.instances.length) {
      box.innerHTML = '';
      root.querySelector('#db-running-note').textContent = '';
      listCard.style.display = 'none';
      createBtn.disabled = true;
      root.querySelector('#db-notice').innerHTML = emptyState({
        iconName: 'database', title: '还没有数据库实例',
        action: '<button class="btn btn-primary" id="db-goto-appstore">去应用商店安装</button>',
      });
      root.querySelector('#db-goto-appstore')?.addEventListener('click', () => ctx.navigate('appstore'));
      return;
    }
    listCard.style.display = '';
    createBtn.disabled = false;
    root.querySelector('#db-notice').innerHTML = '';
    box.innerHTML = state.instances.map((i) => `<button type="button" class="btn ${i.container === state.container ? 'btn-primary' : 'btn-ghost'} btn-sm" data-instance="${esc(i.container)}">
      ${esc(i.type === 'mariadb' ? 'MariaDB' : 'MySQL')} ${esc(i.version)} <span class="mono tiny">:${i.port}</span>
      <span class="db-inst-state ${i.status === 'running' ? 'on' : 'off'}">${i.status === 'running' ? '运行中' : '已停止'}</span>
    </button>`).join('');
    const running = state.instances.filter((i) => i.status === 'running');
    root.querySelector('#db-running-note').textContent = running.length
      ? `当前运行：${running.map((i) => `${i.type === 'mariadb' ? 'MariaDB' : 'MySQL'} ${i.version} :${i.port}`).join('、')}`
      : '当前没有运行实例，选择实例后会自动启动';
    box.querySelectorAll('[data-instance]').forEach((b) => {
      b.addEventListener('click', async () => {
        state.container = b.dataset.instance;
        state.stopped = false;
        renderInstances();
        await load();
      });
    });
  }

  function renderTable() {
    const box = root.querySelector('#db-table');
    if (!state.container) {
      box.innerHTML = '';
      return;
    }
    if (state.stopped) {
      box.innerHTML = `<div class="empty" style="padding:30px">
        <div class="ico">${icon('database', 24)}</div>
        <h4>数据库实例已停止</h4>
        <p>启动后才能查看和管理数据库。启动此实例会停止其他 Docker 数据库。</p>
        <button class="btn btn-primary" id="db-start-instance">${icon('play', 15)} 启动实例</button>
      </div>`;
      root.querySelector('#db-start-instance')?.addEventListener('click', async () => {
        try {
          await api.controlDB(state.container, 'start');
          toast('数据库实例已启动');
          state.stopped = false;
          await load();
        } catch (err) {
          toast(err.message, 'error');
        }
      });
      return;
    }
    if (!state.databases.length) {
      box.innerHTML = '<div class="empty" style="padding:30px"><div class="ico">' + icon('database', 24) + '</div><h4>还没有数据库</h4></div>';
      return;
    }
    box.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>数据库</th><th>字符集</th><th class="num">大小</th><th></th></tr></thead>
      <tbody>${state.databases.map((d) => `<tr>
        <td class="mono">${esc(d.name)}</td>
        <td class="tiny">${esc(d.charset || '—')}</td>
        <td class="num tiny">${d.size_mb} MB</td>
        <td><div class="actions">
          <button class="btn btn-ghost btn-sm" data-backup="${esc(d.name)}">${icon('download', 13)} 备份</button>
          <button class="btn-icon danger" data-drop="${esc(d.name)}" title="删除">${icon('trash', 15)}</button>
        </div></td>
      </tr>`).join('')}</tbody>
    </table></div>`;
    box.querySelectorAll('[data-backup]').forEach((b) => {
      b.addEventListener('click', () => backup(b.dataset.backup));
    });
    box.querySelectorAll('[data-drop]').forEach((b) => {
      b.addEventListener('click', () => drop(b.dataset.drop));
    });
  }

  async function backup(name) {
    try {
      const res = await api.backupDatabase(state.container, name);
      toast('备份已生成');
      const url = '/api/databases/download?file=' + encodeURIComponent(res.file);
      window.open(url, '_blank');
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function drop(name) {
    const ok = await confirmDialog({
      title: '删除数据库',
      message: `确认删除数据库 ${name}？`,
      confirmText: '删除',
      requireText: name,
    });
    if (!ok) return;
    try {
      await api.dropDatabase(state.container, name);
      toast('数据库已删除');
      load();
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function openCreate(ctx) {
    if (!state.container) {
      toast('请先安装数据库实例', 'warn');
      return;
    }
    const body = document.createElement('div');
    body.innerHTML = `<div class="form-grid">
      <label class="field"><span class="label">数据库名</span><input class="input mono" id="new-db-name" placeholder="myapp" /></label>
      <label class="field"><span class="label">用户名</span><input class="input mono" id="new-db-user" placeholder="myapp" /></label>
      <label class="field span-2"><span class="label">密码</span>
        <div style="display:flex;gap:8px"><input class="input mono" id="new-db-pass" value="${esc(randomPassword())}" />
        <button class="btn btn-ghost btn-sm" type="button" id="new-db-gen">${icon('refresh', 13)}</button></div>
      </label>
    </div>`;
    const m = modal({
      title: '新建数据库',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '创建', variant: 'btn-primary', icon: 'plus',
          onClick: async () => {
            const name = body.querySelector('#new-db-name').value.trim();
            const username = body.querySelector('#new-db-user').value.trim() || name;
            const password = body.querySelector('#new-db-pass').value;
            if (!/^[A-Za-z0-9_]{1,64}$/.test(name)) {
              toast('数据库名只能包含字母、数字、下划线', 'warn');
              return false;
            }
            try {
              const res = await api.createDatabase({ container: state.container, name, username, password });
              m.close();
              showCredentials(res);
              await load();
            } catch (err) {
              toast(err.message, 'error');
            }
            return false;
          },
        },
      ],
    });
    body.querySelector('#new-db-gen').addEventListener('click', () => {
      body.querySelector('#new-db-pass').value = randomPassword();
    });
  }

  function showCredentials(res) {
    const body = document.createElement('div');
    body.innerHTML = `<dl class="kv">
      <dt>数据库</dt><dd class="mono">${esc(res.name)}</dd>
      <dt>用户名</dt><dd class="mono">${esc(res.username)}</dd>
      <dt>密码</dt><dd class="mono">${esc(res.password)}</dd>
    </dl>`;
    modal({ title: '数据库创建成功', body, footer: [{ label: '关闭', variant: 'btn-ghost' }] });
  }

  await load();
}

function randomPassword() {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
  let out = 'Db';
  const arr = new Uint32Array(18);
  crypto.getRandomValues(arr);
  for (const v of arr) out += chars[v % chars.length];
  return out;
}

function notice(msg) {
  return `<div class="notice danger" style="margin:12px">${esc(msg)}</div>`;
}

// 进程与服务：systemd 服务、进程、端口、Docker 容器

import { api } from '../api.js';
import {
  esc, icon, fmtBytes, fmtNum, toast, modal, confirmDialog, dropdown, emptyState, badge,
} from '../ui.js';

let activeTab = 'services';
let timer = 0;
let procCache = [];

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>进程与服务</h2>
          <p>管理系统服务、查看资源占用、定位端口冲突。结束进程前请确认它不会影响网站运行。</p>
        </div>
        <div class="actions">
          <button class="btn btn-ghost" id="sys-refresh">${icon('refresh', 15)} 刷新</button>
        </div>
      </div>
      <div class="card">
        <div class="tabs" id="sys-tabs">
          <button class="tab active" data-tab="services">系统服务</button>
          <button class="tab" data-tab="processes">进程</button>
          <button class="tab" data-tab="ports">端口</button>
          <button class="tab" data-tab="docker">Docker</button>
        </div>
        <div id="sys-content" class="card-body tight">
          <div class="empty"><div class="ico">${icon('activity', 24)}</div><h4>正在读取…</h4></div>
        </div>
      </div>
    </div>`;

  const tabs = root.querySelectorAll('[data-tab]');
  const content = document.getElementById('sys-content');

  tabs.forEach((t) => t.addEventListener('click', () => {
    activeTab = t.dataset.tab;
    tabs.forEach((x) => x.classList.toggle('active', x === t));
    clearInterval(timer);
    loadTab();
  }));
  document.getElementById('sys-refresh').addEventListener('click', () => loadTab(true));

  function setTab(name) {
    activeTab = name;
    tabs.forEach((x) => x.classList.toggle('active', x.dataset.tab === name));
    clearInterval(timer);
    loadTab();
  }

  async function loadTab(notify = false) {
    try {
      if (activeTab === 'services') await loadServices(notify);
      else if (activeTab === 'processes') await loadProcesses(notify);
      else if (activeTab === 'ports') await loadPorts(notify);
      else await loadDocker(notify);
    } catch (err) {
      content.innerHTML = `<div style="padding:20px">${notice('danger', err.message)}</div>`;
    }
  }

  // ---------- 服务 ----------
  async function loadServices(notify = false) {
    const data = await api.services();
    if (!data.supported) {
      content.innerHTML = `<div style="padding:20px">${notice('warn', esc(data.reason))}</div>`;
      return;
    }
    const items = data.items || [];
    content.innerHTML = `
      <div class="card-head" style="border-bottom:1px solid var(--border)">
        <div class="input-group" style="max-width:320px;width:100%">
          <input class="input" id="svc-q" placeholder="搜索服务名，例如 nginx" />
          ${icon('search', 16)}
        </div>
        <span class="muted tiny right">共 ${items.length} 个服务</span>
      </div>
      <div class="table-wrap"><table class="table" id="svc-table">
        <thead><tr><th>服务</th><th>状态</th><th class="hide-sm">开机自启</th><th></th></tr></thead>
        <tbody>${items.map(serviceRow).join('')}</tbody>
      </table></div>${items.length ? '' : emptyState({ iconName: 'server', title: '没有找到服务', desc: '当前系统没有可管理的 systemd 服务。' })}`;
    const q = content.querySelector('#svc-q');
    q?.addEventListener('input', () => {
      const kw = q.value.trim().toLowerCase();
      content.querySelectorAll('#svc-table tbody tr').forEach((tr) => {
        tr.style.display = !kw || tr.dataset.name.includes(kw) ? '' : 'none';
      });
    });
    content.querySelectorAll('[data-svc-action]').forEach((b) => b.addEventListener('click', () => {
      serviceAction(b.dataset.svcAction, b.dataset.action);
    }));
    if (notify) toast('已刷新');
  }

  function serviceRow(s) {
    const active = s.active === 'active';
    const failed = s.active === 'failed';
    const status = badge(
      failed ? '异常' : active ? '运行中' : s.active === 'inactive' ? '已停止' : s.active,
      failed ? 'red' : active ? 'green' : 'gray', active,
    );
    const enabled = s.enabled === 'enabled';
    const primary = active
      ? `<button class="btn btn-ghost btn-sm" data-svc-action="${esc(s.name)}" data-action="stop">${icon('pause', 13)} 停止</button>
         <button class="btn btn-ghost btn-sm" data-svc-action="${esc(s.name)}" data-action="restart">${icon('refresh', 13)} 重启</button>`
      : `<button class="btn btn-primary btn-sm" data-svc-action="${esc(s.name)}" data-action="start">${icon('play', 13)} 启动</button>`;
    return `<tr data-name="${esc(s.name.toLowerCase())} ${esc((s.description || '').toLowerCase())}">
      <td><div class="name"><span class="ico">${icon('server', 14)}</span>
        <span class="txt"><strong>${esc(s.name)}</strong><div class="tiny muted">${esc(s.description || '')}</div></span></div></td>
      <td>${status}</td>
      <td class="hide-sm">${enabled ? badge('已开启', 'green') : badge(s.enabled || '未设置', 'gray')}</td>
      <td><div class="actions">${primary}
        <button class="btn-icon" data-svc-more="${esc(s.name)}" title="更多">${icon('more', 15)}</button></div></td>
    </tr>`;
  }

  content.addEventListener('click', (e) => {
    const more = e.target.closest('[data-svc-more]');
    if (more) {
      const name = more.dataset.svcMore;
      dropdown(more, [
        { label: '启动', icon: 'play', onClick: () => serviceAction(name, 'start') },
        { label: '停止', icon: 'pause', onClick: () => serviceAction(name, 'stop') },
        { label: '重启', icon: 'refresh', onClick: () => serviceAction(name, 'restart') },
        { sep: true },
        { label: '设置开机自启', icon: 'check', onClick: () => serviceAction(name, 'enable') },
        { label: '取消开机自启', icon: 'x', onClick: () => serviceAction(name, 'disable') },
      ]);
    }
  });

  async function serviceAction(name, action) {
    const labels = { start: '启动', stop: '停止', restart: '重启', enable: '设置开机自启', disable: '取消开机自启' };
    if (action === 'stop' || action === 'restart') {
      const ok = await confirmDialog({
        title: `${labels[action]}服务`,
        message: `确认${labels[action]} ${name}.service 吗？这可能会短暂中断相关网站或业务。`,
        confirmText: labels[action],
      });
      if (!ok) return;
    }
    try {
      await api.serviceAction(name, action);
      toast(`${name}：${labels[action]}成功`);
      loadServices();
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  // ---------- 进程 ----------
  async function loadProcesses(notify = false) {
    const data = await api.processes(120);
    if (!data.supported) {
      content.innerHTML = `<div style="padding:20px">${notice('warn', esc(data.reason))}</div>`;
      return;
    }
    procCache = data.items || [];
    content.innerHTML = `
      <div class="card-head" style="border-bottom:1px solid var(--border)">
        <div class="input-group" style="max-width:320px;width:100%">
          <input class="input" id="proc-q" placeholder="按名称或命令搜索进程" />
        </div>
        <span class="muted tiny right">按 CPU 占用排序 · 每 5 秒刷新</span>
      </div>
      <div class="table-wrap"><table class="table" id="proc-table">
        <thead><tr><th>PID</th><th>进程</th><th class="hide-sm">用户</th><th class="num">CPU</th><th class="num">内存</th><th class="hide-sm">命令</th><th></th></tr></thead>
        <tbody></tbody>
      </table></div>`;
    const tbody = content.querySelector('#proc-table tbody');
    const renderRows = (kw = '') => {
      tbody.innerHTML = procCache
        .filter((p) => !kw || p.name.toLowerCase().includes(kw) || (p.cmdline || '').toLowerCase().includes(kw))
        .map(procRow).join('');
      content.querySelectorAll('[data-kill]').forEach((b) => b.addEventListener('click', () => killProcess(b)));
    };
    renderRows();
    const q = content.querySelector('#proc-q');
    q?.addEventListener('input', () => renderRows(q.value.trim().toLowerCase()));
    if (notify) toast('已刷新');
    timer = setInterval(async () => {
      if (activeTab !== 'processes') return;
      try {
        const d = await api.processes(120);
        procCache = d.items || [];
        const kw = content.querySelector('#proc-q')?.value.trim().toLowerCase() || '';
        renderRows(kw);
      } catch { /* 忽略刷新失败 */ }
    }, 5000);
  }

  function procRow(p) {
    return `<tr>
      <td class="mono tiny">${p.pid}</td>
      <td><strong>${esc(p.name)}</strong></td>
      <td class="hide-sm tiny">${esc(p.user || '—')}</td>
      <td class="num">${(p.cpu || 0).toFixed(1)}%</td>
      <td class="num">${(p.mem || 0).toFixed(1)}%<div class="tiny muted">${fmtBytes(p.rss)}</div></td>
      <td class="hide-sm tiny mono" style="max-width:360px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${esc(p.cmdline)}">${esc(p.cmdline || '')}</td>
      <td><button class="btn-icon danger" data-kill="${p.pid}" data-name="${esc(p.name)}" title="结束进程">${icon('power', 15)}</button></td>
    </tr>`;
  }

  async function killProcess(btn) {
    const pid = Number(btn.dataset.kill);
    const ok = await confirmDialog({
      title: '结束进程',
      message: `确定结束进程 ${btn.dataset.name}（PID ${pid}）吗？`,
      detail: '进程会被终止，未保存的数据可能丢失。如果是网站服务，请优先使用「系统服务」里的停止/重启。',
      confirmText: '结束进程',
    });
    if (!ok) return;
    try {
      await api.killProcess(pid, 'TERM');
      toast('已发送结束信号');
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  // ---------- 端口 ----------
  async function loadPorts(notify = false) {
    const data = await api.ports();
    if (!data.supported) {
      content.innerHTML = `<div style="padding:20px">${notice('warn', esc(data.reason))}</div>`;
      return;
    }
    const items = data.items || [];
    content.innerHTML = items.length ? `<div class="table-wrap"><table class="table">
      <thead><tr><th>端口</th><th>协议</th><th>监听地址</th><th>进程</th><th>PID</th></tr></thead>
      <tbody>${items.map((p) => `<tr>
        <td><strong>${p.port}</strong></td>
        <td class="tiny">${esc(p.proto)}</td>
        <td class="mono tiny">${esc(p.addr)}</td>
        <td>${esc(p.name || '—')}</td>
        <td class="mono tiny">${p.pid || '—'}</td>
      </tr>`).join('')}</tbody>
    </table></div>` : emptyState({ iconName: 'wifi', title: '没有监听的端口', desc: '当前没有服务在监听 TCP 端口。' });
    if (notify) toast('已刷新');
  }

  // ---------- Docker ----------
  async function loadDocker(notify = false) {
    const data = await api.docker();
    if (!data.available) {
      content.innerHTML = `<div style="padding:20px">${notice('warn', esc(data.reason) + '<br><span class="tiny">安装 Docker：<code>curl -fsSL https://get.docker.com | sh</code></span>')}</div>`;
      return;
    }
    const items = data.items || [];
    content.innerHTML = items.length ? `<div class="table-wrap"><table class="table">
      <thead><tr><th>容器</th><th>镜像</th><th>状态</th><th class="hide-sm">端口</th><th></th></tr></thead>
      <tbody>${items.map((c) => `<tr>
        <td><strong>${esc(c.name)}</strong><div class="tiny muted mono">${esc((c.id || '').slice(0, 12))}</div></td>
        <td class="tiny mono">${esc(c.image)}</td>
        <td>${badge(c.state === 'running' ? '运行中' : c.state, c.state === 'running' ? 'green' : 'gray', c.state === 'running')}</td>
        <td class="hide-sm tiny mono">${esc(c.ports || '—')}</td>
        <td><div class="actions">
          <button class="btn btn-ghost btn-sm" data-docker="${esc(c.id)}" data-action="${c.state === 'running' ? 'stop' : 'start'}">${c.state === 'running' ? '停止' : '启动'}</button>
          <button class="btn-icon" data-docker-logs="${esc(c.id)}" data-name="${esc(c.name)}" title="日志">${icon('file-text', 15)}</button>
          <button class="btn-icon danger" data-docker-del="${esc(c.id)}" data-name="${esc(c.name)}" title="删除">${icon('trash', 15)}</button>
        </div></td>
      </tr>`).join('')}</tbody>
    </table></div>` : emptyState({ iconName: 'box', title: '还没有容器', desc: '用命令 docker run 启动一个容器后，这里会显示出来。' });
    content.querySelectorAll('[data-docker]').forEach((b) => b.addEventListener('click', () => dockerAction(b.dataset.docker, b.dataset.action)));
    content.querySelectorAll('[data-docker-logs]').forEach((b) => b.addEventListener('click', () => showDockerLogs(b.dataset.dockerLogs, b.dataset.name)));
    content.querySelectorAll('[data-docker-del]').forEach((b) => b.addEventListener('click', () => dockerRemove(b.dataset.dockerDel, b.dataset.name)));
    if (notify) toast('已刷新');
  }

  async function dockerAction(id, action) {
    const labels = { start: '启动', stop: '停止', restart: '重启' };
    if (action === 'stop') {
      const ok = await confirmDialog({ title: '停止容器', message: `确定停止容器 ${id.slice(0, 12)} 吗？`, confirmText: '停止' });
      if (!ok) return;
    }
    try {
      await api.dockerAction(id, action);
      toast(`${labels[action] || action}成功`);
      loadDocker();
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function dockerRemove(id, name) {
    const ok = await confirmDialog({
      title: '删除容器',
      message: `确定删除容器「${name}」吗？`,
      detail: '容器会被强制停止并删除，容器内的数据（未挂载卷）将丢失。',
      confirmText: '删除',
      requireText: '删除',
    });
    if (!ok) return;
    try {
      await api.dockerAction(id, 'remove');
      toast('容器已删除');
      loadDocker();
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function showDockerLogs(id, name) {
    const m = modal({
      title: `容器日志 · ${name}`,
      size: 'wide',
      body: '<pre class="log-view" id="docker-log">正在读取…</pre>',
      footer: [{ label: '关闭', variant: 'btn-ghost' }],
    });
    try {
      const res = await api.dockerLogs(id);
      m.root.querySelector('#docker-log').textContent = res.logs || '（没有日志）';
    } catch (err) {
      m.root.querySelector('#docker-log').textContent = err.message;
    }
  }

  ctx.onCleanup(() => clearInterval(timer));
  await loadTab();
}

function notice(type, html) {
  return `<div class="notice ${type}">${icon(type === 'danger' ? 'alert' : 'info', 18)}<div>${html}</div></div>`;
}

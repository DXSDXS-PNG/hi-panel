// 应用商店：运行环境检测、安装与服务控制

import { api } from '../api.js';
import {
  esc, icon, toast, modal, confirmDialog, badge,
} from '../ui.js';

let data = null;

export async function render(root) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>应用商店</h2>
          <p>运行环境一键安装。使用系统包（apt / dnf），不编译源码，也不接管宝塔等外部面板的服务。</p>
        </div>
        <div class="actions">
          <button class="btn btn-ghost" id="apps-refresh">${icon('refresh', 15)} 刷新</button>
        </div>
      </div>
      <div id="apps-notice"></div>
      <div class="grid grid-3" id="apps-summary"></div>

      <div class="card">
        <div class="card-head">
          <div>
            <h3>运行环境</h3>
            <div class="sub">Nginx / PHP-FPM / MariaDB / Redis，安装后可在网站和终端里使用</div>
          </div>
          <div class="tabs" style="display:flex;gap:6px">
            <button class="btn btn-primary btn-sm">运行环境</button>
            <button class="btn btn-ghost btn-sm" disabled title="后续版本">其他应用</button>
          </div>
        </div>
        <div class="card-body">
          <div id="apps-grid" class="grid grid-3">
            <div class="empty"><div class="ico">${icon('box', 24)}</div><h4>正在检测运行环境…</h4></div>
          </div>
        </div>
      </div>
    </div>`;

  document.getElementById('apps-refresh').addEventListener('click', () => load(true));
  await load();
}

async function load(notify = false) {
  try {
    data = await api.apps();
    renderNotice();
    renderSummary();
    renderGrid();
    if (notify) toast('已刷新');
  } catch (err) {
    document.getElementById('apps-grid').innerHTML = notice('danger', esc(err.message));
  }
}

function renderNotice() {
  const box = document.getElementById('apps-notice');
  const parts = [];
  if (!data.package_manager) {
    parts.push(notice('warn', '当前系统没有检测到 apt / dnf / yum，应用商店只能查看，不能自动安装。'));
  }
  parts.push(notice('info', '安装走发行版软件包，不会编译源码。MariaDB 安装后 root 默认使用系统认证，请到「终端」执行 <code>mariadb</code> 后自行设置密码。'));
  const running = (data.jobs || []).find((j) => j.status === 'running');
  if (running) {
    parts.push(notice('warn', `有安装任务正在进行（${esc(running.app_id)}），完成前不能启动新的安装。`));
  }
  box.innerHTML = parts.join('');
}

function renderSummary() {
  const apps = data.apps || [];
  const installed = apps.filter((a) => a.installed).length;
  const running = apps.filter((a) => a.status === 'running').length;
  const pm = data.package_manager ? data.package_manager.toUpperCase() : '未检测到';
  document.getElementById('apps-summary').innerHTML = `
    <div class="card stat"><div class="stat-top"><div class="stat-icon">${icon('box', 18)}</div><div class="stat-label">已安装</div></div>
      <div class="stat-value">${installed}<small>个</small></div><div class="stat-sub">运行环境组件</div></div>
    <div class="card stat"><div class="stat-top"><div class="stat-icon">${icon('activity', 18)}</div><div class="stat-label">运行中</div></div>
      <div class="stat-value">${running}<small>个</small></div><div class="stat-sub">systemd 服务正常</div></div>
    <div class="card stat"><div class="stat-top"><div class="stat-icon">${icon('terminal', 18)}</div><div class="stat-label">包管理器</div></div>
      <div class="stat-value" style="font-size:20px">${esc(pm)}</div><div class="stat-sub">系统软件源</div></div>`;
}

function statusBadge(app) {
  switch (app.status) {
    case 'running': return badge('运行中', 'green', true);
    case 'stopped': return badge('已停止', 'amber');
    case 'external': return badge('外部管理', 'gray');
    default: return badge('未安装', 'gray');
  }
}

function renderGrid() {
  const box = document.getElementById('apps-grid');
  const apps = data.apps || [];
  if (!apps.length) {
    box.innerHTML = `<div class="empty"><div class="ico">${icon('box', 24)}</div><h4>没有可管理的运行环境</h4></div>`;
    return;
  }
  box.innerHTML = apps.map(appCard).join('');
  box.querySelectorAll('[data-install]').forEach((b) => {
    b.addEventListener('click', () => openInstall(b.dataset.install));
  });
  box.querySelectorAll('[data-control]').forEach((b) => {
    b.addEventListener('click', () => control(b.dataset.control, b.dataset.action));
  });
}

function appCard(app) {
  const installed = app.installed;
  const controls = [];
  if (app.can_control) {
    const isRunning = app.status === 'running';
    controls.push(`<button class="btn btn-ghost btn-sm" data-control="${esc(app.id)}" data-action="${isRunning ? 'stop' : 'start'}">${icon(isRunning ? 'pause' : 'play', 13)} ${isRunning ? '停止' : '启动'}</button>`);
    if (isRunning) {
      controls.push(`<button class="btn btn-ghost btn-sm" data-control="${esc(app.id)}" data-action="restart">${icon('refresh', 13)} 重启</button>`);
    }
  }
  const action = installed
    ? (controls.join('') || '<span class="tiny muted">由外部面板管理</span>')
    : `<button class="btn btn-primary btn-sm" data-install="${esc(app.id)}" ${app.can_install ? '' : 'disabled'}>${icon('download', 14)} 安装</button>`;
  return `<div class="card" style="padding:18px;display:flex;flex-direction:column;gap:10px">
    <div style="display:flex;align-items:center;gap:10px">
      <div class="stat-icon" style="width:38px;height:38px">${icon(app.icon, 19)}</div>
      <div style="flex:1;min-width:0">
        <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap"><strong>${esc(app.name)}</strong>${statusBadge(app)}</div>
        <div class="tiny muted">${esc(app.desc)}</div>
      </div>
    </div>
    <div class="tiny" style="display:flex;flex-wrap:wrap;gap:10px 16px;color:var(--muted)">
      <span>版本：${esc(app.version || '—')}</span>
      <span>端口：${app.port || '—'}</span>
      ${app.unit ? `<span>服务：<code>${esc(app.unit)}</code></span>` : ''}
      ${app.package ? `<span>包：<code>${esc(app.package)}</code></span>` : ''}
    </div>
    ${app.note ? `<div class="tiny muted">${esc(app.note)}</div>` : ''}
    <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:auto">${action}</div>
  </div>`;
}

async function control(id, action) {
  const app = (data?.apps || []).find((a) => a.id === id);
  if (!app) return;
  if (action === 'stop') {
    const ok = await confirmDialog({
      title: `停止 ${app.name}`,
      message: `停止后，依赖 ${app.name} 的网站或程序会无法访问。确认停止吗？`,
      confirmText: '停止',
      danger: true,
    });
    if (!ok) return;
  }
  try {
    const res = await api.controlApp(id, action);
    toast(`${app.name} 已${action === 'start' ? '启动' : action === 'stop' ? '停止' : '重启'}`);
    if (res?.log) console.debug(res.log);
    await load();
  } catch (err) {
    toast(err.message, 'error');
  }
}

async function openInstall(id) {
  const app = (data?.apps || []).find((a) => a.id === id);
  if (!app) return;
  let closed = false;
  const body = document.createElement('div');
  body.innerHTML = `
    ${notice('warn', `将通过 <code>${esc(data.package_manager)}</code> 安装 ${esc(app.name)}，安装过程可能需要几分钟，请保持页面打开。`)}
    <pre class="log-view" id="app-install-log" style="max-height:340px;margin-top:12px">正在创建安装任务…</pre>`;
  const m = modal({
    title: `安装 ${app.name}`,
    subtitle: '系统包安装，不会编译源码',
    size: 'wide',
    body,
    footer: [{ label: '关闭', variant: 'btn-ghost' }],
    onClose: () => { closed = true; },
  });
  const pre = body.querySelector('#app-install-log');
  try {
    const res = await api.installApp(id);
    const jobId = res.job_id;
    const poll = async () => {
      if (closed) return;
      try {
        const job = await api.appJob(jobId);
        pre.textContent = job.log || '安装中…';
        pre.scrollTop = pre.scrollHeight;
        if (job.status === 'running') {
          setTimeout(poll, 1200);
          return;
        }
        if (job.status === 'success') {
          toast(`${app.name} 安装完成`);
          await load();
        } else {
          toast(`${app.name} 安装失败，请查看日志`, 'error');
          await load();
        }
      } catch (err) {
        pre.textContent += `\n\n读取任务失败：${err.message}`;
      }
    };
    setTimeout(poll, 800);
  } catch (err) {
    pre.textContent = `启动安装失败：${err.message}`;
    toast(err.message, 'error');
  }
  return m;
}

function notice(type, html) {
  return `<div class="notice ${type}" style="margin-bottom:10px">${icon(type === 'danger' ? 'alert' : type === 'warn' ? 'alert' : 'info', 15)}<div>${html}</div></div>`;
}

// 应用商店：运行环境检测、安装与服务控制

import { api } from '../api.js';
import {
  esc, icon, toast, modal, confirmDialog, badge,
} from '../ui.js';

let data = null;
let phpData = null;
let phpManager = null;
let dbData = null;
let dbManager = null;
let remoteData = null;
let remoteError = '';

export async function render(root) {
  root.innerHTML = `
    <div class="page">
      <div class="page-actions">
        <button class="btn btn-ghost" id="apps-refresh">${icon('refresh', 15)} 刷新</button>
      </div>
      <div id="apps-notice"></div>
      <div class="grid grid-2" id="apps-summary"></div>

      <div class="card" id="remote-store-card">
        <div class="card-head">
          <div>
            <h3>应用仓库</h3>
            <div class="tiny muted" id="remote-source"></div>
          </div>
          <div class="tabs" style="display:flex;gap:6px">
            <button class="btn btn-ghost btn-sm" id="remote-refresh" type="button">${icon('refresh', 14)} 刷新仓库</button>
          </div>
        </div>
        <div class="card-body">
          <div id="remote-store-notice"></div>
          <div id="remote-apps" class="grid grid-3"></div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <div>
            <h3>运行环境</h3>
          </div>
        </div>
        <div class="card-body">
          <div id="apps-grid" class="grid grid-3"></div>
        </div>
      </div>
    </div>`;

  document.getElementById('apps-refresh').addEventListener('click', () => load(true));
  document.getElementById('remote-refresh').addEventListener('click', async () => {
    await loadRemote(true);
    if (!remoteError) toast('应用仓库已刷新');
  });
  if (data) {
    renderNotice();
    renderSummary();
    renderGrid();
  }
  await load();
}

async function load(notify = false) {
  try {
    const [apps, php, db] = await Promise.all([
      api.apps(),
      api.phpApps().catch(() => null),
      api.dbApps().catch(() => null),
    ]);
    data = apps;
    phpData = php;
    dbData = db;
    renderNotice();
    renderSummary();
    renderGrid();
    await loadRemote();
    if (notify) toast('已刷新');
  } catch (err) {
    document.getElementById('apps-grid').innerHTML = notice('danger', esc(err.message));
  }
}

async function loadRemote(force = false) {
  const noticeBox = document.getElementById('remote-store-notice');
  const source = document.getElementById('remote-source');
  const appsBox = document.getElementById('remote-apps');
  if (!appsBox) return;
  if (force) {
    source.textContent = '正在刷新应用仓库…';
  }
  try {
    const res = await api.appsCatalog(force);
    remoteData = res;
    remoteError = '';
    const meta = [];
    if (res.generated_at) meta.push(`目录更新：${new Date(res.generated_at).toLocaleString()}`);
    meta.push(`已安装 ${res.installed?.length || 0} 个`);
    if (res.source) meta.push(res.source);
    source.textContent = meta.join(' · ');
    noticeBox.innerHTML = '';
    renderSummary();
    renderRemoteApps();
  } catch (err) {
    remoteData = null;
    remoteError = err.message;
    source.textContent = '';
    noticeBox.innerHTML = notice('danger', `${esc(err.message)}。应用仓库地址可在面板配置文件的 <code>store_url</code> 中修改。`);
    appsBox.innerHTML = '';
  }
}

function renderNotice() {
  const box = document.getElementById('apps-notice');
  const parts = [];
  if (!data.package_manager) {
    parts.push(notice('warn', '未检测到 apt / dnf / yum，不能自动安装。'));
  }
  if (phpData && !phpData.docker?.available) {
    parts.push(notice('warn', `${esc(phpData.docker?.message || 'Docker 未安装')} <button class="btn btn-primary btn-sm" type="button" data-install-docker>安装 Docker</button>`));
  }
  box.innerHTML = parts.join('');
  box.querySelectorAll('[data-install-docker]').forEach((b) => {
    b.addEventListener('click', () => startDockerInstall());
  });
}

function renderSummary() {
  const apps = (data.apps || []).map(effectiveApp);
  const remote = remoteData?.installed || [];
  const installed = apps.filter((a) => a.installed).length + remote.length;
  const running = apps.filter((a) => a.status === 'running').length + remote.filter((a) => a.status === 'running').length;
  document.getElementById('apps-summary').innerHTML = `
    <div class="card stat"><div class="stat-top"><div class="stat-icon">${icon('box', 18)}</div><div class="stat-label">已安装</div></div>
      <div class="stat-value">${installed}<small>个</small></div></div>
    <div class="card stat"><div class="stat-top"><div class="stat-icon">${icon('activity', 18)}</div><div class="stat-label">运行中</div></div>
      <div class="stat-value">${running}<small>个</small></div></div>`;
}

function effectiveApp(app) {
  if (app.id === 'php') {
    const runtimes = phpData?.runtimes || [];
    if (runtimes.length) {
      const running = runtimes.some((rt) => rt.status === 'running');
      return {
        ...app,
        installed: true,
        status: running ? 'running' : 'stopped',
        version: [...new Set(runtimes.map((rt) => rt.version))].join(' / '),
      };
    }
  }
  return app;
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
  const apps = (data.apps || []).map(effectiveApp);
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
  box.querySelectorAll('[data-php-manage]').forEach((b) => {
    b.addEventListener('click', () => openPHPManager());
  });
  box.querySelectorAll('[data-db-manage]').forEach((b) => {
    b.addEventListener('click', () => openDBManager());
  });
}

function appCard(app) {
  app = effectiveApp(app);
  const installed = app.installed;
  const controls = [];
  if (app.can_control) {
    const isRunning = app.status === 'running';
    controls.push(`<button class="btn btn-ghost btn-sm" data-control="${esc(app.id)}" data-action="${isRunning ? 'stop' : 'start'}">${icon(isRunning ? 'pause' : 'play', 13)} ${isRunning ? '停止' : '启动'}</button>`);
    if (isRunning) {
      controls.push(`<button class="btn btn-ghost btn-sm" data-control="${esc(app.id)}" data-action="restart">${icon('refresh', 13)} 重启</button>`);
    }
  }
  const action = app.id === 'php'
    ? `<button class="btn btn-ghost btn-sm" data-php-manage>${icon('settings', 13)} 管理</button>`
    : app.id === 'mariadb'
      ? `<button class="btn btn-ghost btn-sm" data-db-manage>${icon('settings', 13)} 管理</button>`
      : installed
        ? (controls.join('') || '')
        : `<button class="btn btn-primary btn-sm" data-install="${esc(app.id)}" ${app.can_install ? '' : 'disabled'}>${icon('download', 14)} 安装</button>`;
  const phpVersionLine = app.id === 'php' && app.version
    ? `<div class="tiny muted">PHP ${esc(app.version)}</div>`
    : '';
  return `<div class="card" style="padding:18px;display:flex;flex-direction:column;gap:10px">
    <div style="display:flex;align-items:center;gap:10px">
      <div class="stat-icon" style="width:38px;height:38px">${icon(app.icon, 19)}</div>
      <div style="flex:1;min-width:0">
        <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap"><strong>${esc(app.name)}</strong>${statusBadge(app)}</div>
        ${phpVersionLine}
      </div>
    </div>
    <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:auto">${action}</div>
  </div>`;
}

function renderPHPManagerHTML() {
  if (!phpData) return notice('warn', 'PHP 接口不可用。');
  if (!phpData.docker?.available) {
    return notice('warn', `${esc(phpData.docker?.message || 'Docker 未安装')} <button class="btn btn-primary btn-sm" type="button" data-install-docker>安装 Docker</button>`);
  }
  const runtimes = phpData.runtimes || [];
  if (!runtimes.length) {
    return `<div class="empty"><div class="ico">${icon('box', 24)}</div><h4>还没有 PHP 运行时</h4></div>`;
  }
  return `<div class="table-wrap"><table class="table">
    <thead><tr><th>版本</th><th>地址</th><th class="hide-sm">扩展</th><th class="hide-sm">容器</th><th>状态</th><th></th></tr></thead>
    <tbody>${runtimes.map((rt) => `<tr>
      <td><strong>PHP ${esc(rt.version)}</strong></td>
      <td class="mono tiny">${esc(rt.addr)}</td>
      <td class="hide-sm tiny">${esc((rt.extensions || []).join(', ') || '—')}</td>
      <td class="hide-sm tiny mono">${esc(rt.container)}</td>
      <td>${rt.status === 'running' ? badge('运行中', 'green', true) : badge('已停止', 'amber')}</td>
      <td><div class="actions">
        <button class="btn btn-ghost btn-sm" data-php-control="${esc(rt.container)}" data-action="${rt.status === 'running' ? 'stop' : 'start'}">${icon(rt.status === 'running' ? 'pause' : 'play', 13)} ${rt.status === 'running' ? '停止' : '启动'}</button>
        <button class="btn-icon danger" data-php-control="${esc(rt.container)}" data-action="remove" title="删除容器">${icon('trash', 15)}</button>
      </div></td>
    </tr>`).join('')}</tbody>
  </table></div>`;
}

async function openDBManager() {
  const app = (data?.apps || []).find((a) => a.id === 'mariadb');
  if (!app) return;
  try {
    dbData = await api.dbApps();
  } catch {
    dbData = null;
  }
  const body = document.createElement('div');
  body.innerHTML = dbManagerHtml(app);
  const m = modal({
    title: 'MariaDB / MySQL',
    size: 'wide',
    body,
    footer: [
      { label: '安装数据库', variant: 'btn-primary', icon: 'download', onClick: () => { m.close(); openDBInstall(); } },
      { label: '关闭', variant: 'btn-ghost' },
    ],
    onClose: () => { dbManager = null; },
  });
  dbManager = { body };
  body.querySelectorAll('[data-db-runtime]').forEach((b) => {
    b.addEventListener('click', () => controlDBManager(b.dataset.dbRuntime, b.dataset.action));
  });
  body.querySelectorAll('[data-system-db]').forEach((b) => {
    b.addEventListener('click', () => {
      m.close();
      control('mariadb', b.dataset.systemDb);
    });
  });
  body.querySelectorAll('[data-install-docker]').forEach((b) => {
    b.addEventListener('click', () => startDockerInstall(() => { m.close(); openDBManager(); }));
  });
}

function dbManagerHtml(app) {
  const docker = dbData?.docker;
  const runtimes = dbData?.runtimes || [];
  const rows = runtimes.map((rt) => `<tr>
    <td><strong>${esc(rt.type === 'mariadb' ? 'MariaDB' : 'MySQL')} ${esc(rt.version)}</strong></td>
    <td class="mono tiny">${esc(rt.addr)}</td>
    <td class="hide-sm tiny mono">${esc(rt.container)}</td>
    <td>${rt.status === 'running' ? badge('运行中', 'green', true) : badge('已停止', 'amber')}</td>
    <td><div class="actions">
      <button class="btn btn-ghost btn-sm" data-db-runtime="${esc(rt.container)}" data-action="${rt.status === 'running' ? 'stop' : 'start'}">${icon(rt.status === 'running' ? 'pause' : 'play', 13)} ${rt.status === 'running' ? '停止' : '启动'}</button>
      <button class="btn-icon danger" data-db-runtime="${esc(rt.container)}" data-action="remove" title="删除容器">${icon('trash', 15)}</button>
    </div></td>
  </tr>`).join('');
  return `
    <dl class="kv">
      <dt>系统服务</dt><dd>${statusBadge(app)}</dd>
      <dt>版本</dt><dd>${esc(app.version || '—')}</dd>
      <dt>端口</dt><dd>${app.port || '—'}</dd>
    </dl>
    <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:12px">
      ${app.can_control ? `<button class="btn btn-ghost btn-sm" data-system-db="${app.status === 'running' ? 'stop' : 'start'}">${icon(app.status === 'running' ? 'pause' : 'play', 13)} ${app.status === 'running' ? '停止' : '启动'}</button>` : ''}
      ${app.can_control && app.status === 'running' ? `<button class="btn btn-ghost btn-sm" data-system-db="restart">${icon('refresh', 13)} 重启</button>` : ''}
    </div>
    <div style="margin-top:18px;padding-top:14px;border-top:1px solid var(--line)">
      <div style="display:flex;align-items:center;gap:8px"><strong>Docker 数据库</strong></div>
      ${!docker?.available ? notice('warn', `Docker 未安装 <button class="btn btn-primary btn-sm" type="button" data-install-docker>安装 Docker</button>`) : runtimes.length
        ? `<div class="table-wrap" style="margin-top:10px"><table class="table">
            <thead><tr><th>版本</th><th>地址</th><th class="hide-sm">容器</th><th>状态</th><th></th></tr></thead>
            <tbody>${rows}</tbody></table></div>`
        : `<div class="empty" style="padding:22px"><div class="ico">${icon('database', 22)}</div><h4>还没有 Docker 数据库</h4></div>`}
    </div>`;
}

async function controlDBManager(container, action) {
  if (action === 'remove') {
    const ok = await confirmDialog({
      title: '删除数据库',
      message: `确认删除容器 ${container}？`,
      confirmText: '删除',
      danger: true,
    });
    if (!ok) return;
  }
  try {
    await api.controlDB(container, action);
    toast(action === 'remove' ? '数据库容器已删除' : '操作成功');
    await load();
    if (dbManager) {
      dbManager = null;
      openDBManager();
    }
  } catch (err) {
    toast(err.message, 'error');
  }
}

async function openDBInstall() {
  if (!dbData) {
    try { dbData = await api.dbApps(); } catch { /* ignore */ }
  }
  const docker = dbData?.docker;
  if (!docker?.available) {
    startDockerInstall(() => openDBInstall());
    return;
  }
  const images = dbData?.images || [];
  const types = [...new Set(images.map((i) => i.type))];
  const defaultPort = Number(dbData?.next_port) || 3306;
  const body = document.createElement('div');
  body.innerHTML = `
    <div class="form-grid">
      <label class="field"><span class="label">数据库类型</span>
        <select class="select" id="db-type">
          ${types.map((t) => `<option value="${esc(t)}">${t === 'mariadb' ? 'MariaDB' : 'MySQL'}</option>`).join('')}
        </select>
      </label>
      <label class="field"><span class="label">版本</span>
        <select class="select" id="db-version"></select>
      </label>
      <label class="field"><span class="label">本机端口</span>
        <input class="input mono" id="db-port" type="number" min="1024" max="65535" value="${defaultPort}" />
        <div class="tiny muted" id="db-port-state"></div>
      </label>
      <label class="field"><span class="label">root 密码</span>
        <div style="display:flex;gap:8px">
          <input class="input mono" id="db-password" value="${esc(randomDBPassword())}" />
          <button class="btn btn-ghost btn-sm" type="button" id="db-password-gen">${icon('refresh', 13)}</button>
        </div>
      </label>
      <pre class="log-view span-2" id="db-build-log" style="max-height:260px;margin:0">等待开始…</pre>
    </div>`;
  const typeSel = body.querySelector('#db-type');
  const versionSel = body.querySelector('#db-version');
  const portInput = body.querySelector('#db-port');
  const portState = body.querySelector('#db-port-state');
  const log = body.querySelector('#db-build-log');
  const fillVersions = () => {
    const list = images.filter((i) => i.type === typeSel.value);
    versionSel.innerHTML = list.map((i) => `<option value="${esc(i.version)}">${esc(i.version)}</option>`).join('');
    if (list.some((i) => i.version === '10.11')) versionSel.value = '10.11';
    else if (list.some((i) => i.version === '8.0')) versionSel.value = '8.0';
  };
  fillVersions();
  typeSel.addEventListener('change', fillVersions);
  body.querySelector('#db-password-gen').addEventListener('click', () => {
    body.querySelector('#db-password').value = randomDBPassword();
  });
  const checkPort = async () => {
    const p = Number(portInput.value);
    if (!p || p < 1024 || p > 65535) return;
    try {
      const res = await api.dbPort(p);
      if (res.available) {
        portState.textContent = '端口可用';
        return;
      }
      portInput.value = res.suggested;
      portState.textContent = `端口 ${p} 被占用，已改为 ${res.suggested}`;
    } catch (err) {
      portState.textContent = err.message;
    }
  };
  portInput.addEventListener('change', checkPort);
  checkPort();
  const m = modal({
    title: '安装数据库',
    size: 'wide',
    body,
    footer: [
      { label: '取消', variant: 'btn-ghost' },
      {
        label: '开始安装', variant: 'btn-primary', icon: 'download',
        onClick: async () => {
          const port = Number(portInput.value);
          const password = body.querySelector('#db-password').value;
          if (!port || port < 1024 || port > 65535) {
            toast('端口必须在 1024–65535 之间', 'warn');
            return false;
          }
          if (password.length < 8) {
            toast('root 密码至少 8 位', 'warn');
            return false;
          }
          try {
            log.textContent = '正在创建数据库安装任务…';
            const res = await api.installDB({ type: typeSel.value, version: versionSel.value, port, root_password: password });
            const jobId = res.job_id;
            for (;;) {
              await sleep(2000);
              const job = await api.appJob(jobId);
              log.textContent = job.log || '安装中…';
              log.scrollTop = log.scrollHeight;
              if (job.status !== 'running') {
                if (job.status === 'success') {
                  toast(`${typeSel.value === 'mariadb' ? 'MariaDB' : 'MySQL'} ${versionSel.value} 安装完成`);
                  await load();
                  m.close();
                  openDBManager();
                } else {
                  toast('数据库安装失败，请查看日志', 'error');
                }
                break;
              }
            }
          } catch (err) {
            if (err.data?.suggested_port) {
              portInput.value = err.data.suggested_port;
              portState.textContent = `端口被占用，已改为 ${err.data.suggested_port}`;
            }
            log.textContent += `\n\n安装失败：${err.message}`;
            toast(err.message, 'error');
          }
          return false;
        },
      },
    ],
  });
}

function randomDBPassword() {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
  let out = 'Hp';
  const arr = new Uint32Array(20);
  crypto.getRandomValues(arr);
  for (const v of arr) out += chars[v % chars.length];
  return out;
}


async function openPHPManager() {
  const body = document.createElement('div');
  body.innerHTML = '<div id="php-manager-body"></div>';
  const m = modal({
    title: 'PHP 管理',
    size: 'wide',
    body,
    footer: [
      { label: '安装 PHP 版本', variant: 'btn-primary', icon: 'plus', onClick: () => { m.close(); openPHPInstall(); } },
      { label: '关闭', variant: 'btn-ghost' },
    ],
    onClose: () => { phpManager = null; },
  });
  phpManager = { body: body.querySelector('#php-manager-body') };
  await refreshPHPManager();
}

async function refreshPHPManager() {
  if (!phpManager) return;
  try {
    phpData = await api.phpApps();
  } catch (err) {
    phpManager.body.innerHTML = notice('danger', esc(err.message));
    return;
  }
  phpManager.body.innerHTML = renderPHPManagerHTML();
  phpManager.body.querySelectorAll('[data-php-control]').forEach((b) => {
    b.addEventListener('click', () => controlPHP(b.dataset.phpControl, b.dataset.action, true));
  });
  phpManager.body.querySelectorAll('[data-install-docker]').forEach((b) => {
    b.addEventListener('click', () => startDockerInstall(() => refreshPHPManager()));
  });
}

async function controlPHP(container, action, fromManager = false) {
  if (action === 'remove') {
    const ok = await confirmDialog({
      title: '删除 PHP 运行时',
      message: `确认删除容器 ${container}？`,
      confirmText: '删除',
      danger: true,
    });
    if (!ok) return;
  }
  try {
    await api.controlPHP(container, action);
    toast(action === 'remove' ? '容器已删除' : '操作成功');
    if (fromManager) await refreshPHPManager();
    else await load();
  } catch (err) {
    toast(err.message, 'error');
  }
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

async function startDockerInstall(onDone) {
  let closed = false;
  const body = document.createElement('div');
  body.innerHTML = `<pre class="log-view" id="docker-install-log" style="max-height:340px">正在准备安装 Docker…</pre>`;
  const m = modal({
    title: '安装 Docker',
    size: 'wide',
    body,
    footer: [{ label: '关闭', variant: 'btn-ghost' }],
    onClose: () => { closed = true; },
  });
  const pre = body.querySelector('#docker-install-log');
  try {
    const res = await api.installDocker();
    const poll = async () => {
      if (closed) return;
      try {
        const job = await api.appJob(res.job_id);
        pre.textContent = job.log || '安装中…';
        pre.scrollTop = pre.scrollHeight;
        if (job.status === 'running') {
          setTimeout(poll, 1500);
          return;
        }
        if (job.status === 'success') {
          toast('Docker 安装完成', 'ok');
          await load();
          m.close();
          if (onDone) onDone();
        } else {
          toast('Docker 安装失败，请查看日志', 'error');
        }
      } catch (err) {
        pre.textContent += `\n\n读取任务失败：${err.message}`;
      }
    };
    poll();
  } catch (err) {
    pre.textContent = `启动安装失败：${err.message}`;
    toast(err.message, 'error');
  }
}

async function openInstall(id) {
  const app = (data?.apps || []).find((a) => a.id === id);
  if (!app) return;
  let closed = false;
  const body = document.createElement('div');
  body.innerHTML = `
    <pre class="log-view" id="app-install-log" style="max-height:340px">正在创建安装任务…</pre>`;
  const m = modal({
    title: `安装 ${app.name}`,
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

function openPHPInstall() {
  if (!phpData?.docker?.available) {
    startDockerInstall(() => openPHPInstall());
    return;
  }
  const versions = phpData.versions || [];
  const extensions = phpData.extensions || [];
  const defaults = new Set(['pdo_mysql', 'mbstring', 'gd', 'zip', 'opcache', 'redis']);
  const body = document.createElement('div');
  body.innerHTML = `
    <div class="form-grid">
      <label class="field"><span class="label">PHP 版本</span>
        <select class="select" id="php-ver">
          ${versions.map((v) => `<option value="${esc(v)}" ${v === '8.3' ? 'selected' : ''}>PHP ${esc(v)}</option>`).join('')}
        </select>
      </label>
      <label class="field"><span class="label">监听端口</span>
        <input class="input mono" id="php-port" type="number" min="1024" max="65535" value="${Number(phpData.next_port) || 9001}" />
        <div class="tiny muted" id="php-port-state"></div>
      </label>
      <label class="field span-2"><span class="label">PHP 扩展</span>
        <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(140px,1fr));gap:6px 12px">
          ${extensions.map((e) => `<label class="tiny" style="display:flex;align-items:center;gap:6px"><input type="checkbox" value="${esc(e)}" ${defaults.has(e) ? 'checked' : ''}/> ${esc(e)}</label>`).join('')}
        </div>
      </label>
    </div>
    <pre class="log-view" id="php-build-log" style="max-height:320px;margin-top:12px">等待开始…</pre>`;
  const pre = body.querySelector('#php-build-log');
  const portInput = body.querySelector('#php-port');
  const portState = body.querySelector('#php-port-state');
  const checkPort = async () => {
    const port = Number(portInput.value);
    if (!port || port < 1024 || port > 65535) {
      portState.textContent = '端口范围 1024–65535';
      return;
    }
    try {
      const res = await api.phpPort(port);
      if (res.available) {
        portState.textContent = '端口可用';
        return;
      }
      portInput.value = res.suggested;
      portState.textContent = `端口 ${port} 被占用，已改为 ${res.suggested}`;
    } catch (err) {
      portState.textContent = err.message;
    }
  };
  portInput.addEventListener('change', checkPort);
  portInput.addEventListener('blur', checkPort);
  checkPort();
  modal({
    title: '安装 PHP 运行时',
    size: 'wide',
    body,
    footer: [
      { label: '关闭', variant: 'btn-ghost' },
      {
        label: '开始安装', variant: 'btn-primary', icon: 'download',
        onClick: async () => {
          const version = body.querySelector('#php-ver').value;
          const port = Number(portInput.value);
          const exts = [...body.querySelectorAll('input[type=checkbox]:checked')].map((x) => x.value);
          if (!port || port < 1024 || port > 65535) {
            toast('端口必须在 1024–65535 之间', 'warn');
            return false;
          }
          try {
            const check = await api.phpPort(port);
            if (!check.available) {
              portInput.value = check.suggested;
              portState.textContent = `端口 ${port} 被占用，已改为 ${check.suggested}`;
              toast(`端口 ${port} 被占用，已改为 ${check.suggested}`, 'warn');
              return false;
            }
            pre.textContent = `正在创建 PHP ${version} 安装任务…`;
            const res = await api.installPHP({ version, extensions: exts, port });
            const jobId = res.job_id;
            for (;;) {
              await sleep(1500);
              const job = await api.appJob(jobId);
              pre.textContent = job.log || '安装中…';
              pre.scrollTop = pre.scrollHeight;
              if (job.status !== 'running') {
                if (job.status === 'success') {
                  toast(`PHP ${version} 安装完成`);
                  await load();
                } else {
                  toast('PHP 安装失败，请查看日志', 'error');
                }
                break;
              }
            }
          } catch (err) {
            if (err.data?.suggested_port) {
              portInput.value = err.data.suggested_port;
              portState.textContent = `端口被占用，已改为 ${err.data.suggested_port}`;
            }
            pre.textContent += `\n\n安装失败：${err.message}`;
            toast(err.message, 'error');
          }
          return false;
        },
      },
    ],
  });
}

function renderRemoteApps() {
  const box = document.getElementById('remote-apps');
  if (!box) return;
  const apps = remoteData?.apps || [];
  const installed = remoteData?.installed || [];
  if (!apps.length) {
    box.innerHTML = `<div class="empty" style="grid-column:1/-1"><div class="ico">${icon('box', 24)}</div><h4>仓库里还没有应用</h4></div>`;
    return;
  }
  box.innerHTML = apps.map((app) => {
    const inst = installed.find((x) => x.id === app.id);
    const hasUpdate = inst && inst.version && inst.version !== app.version;
    let actions = '';
    if (inst) {
      const running = inst.status === 'running';
      actions += `<button class="btn btn-ghost btn-sm" data-remote-control="${esc(app.id)}" data-action="${running ? 'stop' : 'start'}">${icon(running ? 'pause' : 'play', 13)} ${running ? '停止' : '启动'}</button>`;
      if (running) actions += `<button class="btn btn-ghost btn-sm" data-remote-control="${esc(app.id)}" data-action="restart">${icon('refresh', 13)} 重启</button>`;
      if (hasUpdate) actions += `<button class="btn btn-primary btn-sm" data-remote-install="${esc(app.id)}" data-replace="1">${icon('download', 13)} 更新到 ${esc(app.version)}</button>`;
      actions += `<button class="btn-icon danger" data-remote-remove="${esc(app.id)}" title="删除应用">${icon('trash', 15)}</button>`;
    } else {
      actions = `<button class="btn btn-primary btn-sm" data-remote-install="${esc(app.id)}" ${remoteData?.docker?.available ? '' : 'disabled'}>${icon('download', 13)} 安装</button>`;
    }
    const status = inst
      ? (inst.status === 'running' ? badge('运行中', 'green', true) : inst.status === 'missing' ? badge('容器丢失', 'red') : badge('已停止', 'amber'))
      : badge('未安装', 'gray');
    const meta = [];
    meta.push(`v${esc(app.version || '')}`);
    if (app.container_port) meta.push(`${esc(String(app.container_port))} 端口`);
    if (inst?.domain) meta.push(esc(inst.domain));
    if (inst?.host_port) meta.push(`本机 ${inst.host_port}`);
    return `<div class="card" style="padding:18px;display:flex;flex-direction:column;gap:11px">
      <div style="display:flex;align-items:flex-start;gap:10px">
        <div class="stat-icon" style="width:40px;height:40px">${icon(app.icon || 'box', 20)}</div>
        <div style="flex:1;min-width:0">
          <div style="display:flex;align-items:center;gap:7px;flex-wrap:wrap"><strong>${esc(app.name)}</strong>${status}</div>
          <div class="tiny muted" style="margin-top:3px">${meta.join(' · ')}</div>
        </div>
      </div>
      <div class="tiny muted" style="line-height:1.65">${esc(app.description || '')}</div>
      <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:auto">${actions}</div>
    </div>`;
  }).join('');
  box.querySelectorAll('[data-remote-install]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const app = apps.find((x) => x.id === btn.dataset.remoteInstall);
      const inst = installed.find((x) => x.id === btn.dataset.remoteInstall);
      if (app) openRemoteInstall(app, inst);
    });
  });
  box.querySelectorAll('[data-remote-control]').forEach((btn) => {
    btn.addEventListener('click', () => remoteControl(btn.dataset.remoteControl, btn.dataset.action));
  });
  box.querySelectorAll('[data-remote-remove]').forEach((btn) => {
    btn.addEventListener('click', () => removeRemoteApp(btn.dataset.remoteRemove));
  });
}

async function remoteControl(id, action) {
  const inst = (remoteData?.installed || []).find((x) => x.id === id);
  if (!inst) return;
  if (action === 'stop') {
    const ok = await confirmDialog({
      title: `停止 ${inst.name}`, message: `停止后，${inst.name} 将无法访问。确认停止吗？`, confirmText: '停止', danger: true,
    });
    if (!ok) return;
  }
  try {
    await api.controlRemoteApp(id, action);
    toast(`${inst.name} 已${action === 'start' ? '启动' : action === 'stop' ? '停止' : '重启'}`);
    await loadRemote(true);
  } catch (err) {
    toast(err.message, 'error');
  }
}

async function removeRemoteApp(id) {
  const inst = (remoteData?.installed || []).find((x) => x.id === id);
  if (!inst) return;
  const ok = await confirmDialog({
    title: `删除 ${inst.name}`,
    message: `将删除容器 ${inst.container}，应用数据目录会保留：${inst.data_dir || '—'}。确认删除吗？`,
    confirmText: '删除', danger: true,
  });
  if (!ok) return;
  try {
    await api.removeRemoteApp(id, false);
    toast('应用已删除');
    await loadRemote(true);
  } catch (err) {
    toast(err.message, 'error');
  }
}

function openRemoteInstall(app, installed) {
  if (!remoteData?.docker?.available) {
    startDockerInstall(() => openRemoteInstall(app, installed));
    return;
  }
  if (installed && installed.version === app.version) {
    toast('已经安装了相同版本');
    return;
  }
  const replacing = !!installed;
  const port = installed?.host_port || app.default_host_port || 8080;
  const domain = installed?.domain || '';
  const body = document.createElement('div');
  const envFields = (app.env || []).map((env) => {
    const value = env.default || '';
    return `<label class="field"><span class="label">${esc(env.label || env.key)}${env.required ? ' *' : ''}</span>
      <input class="input${env.secret ? ' mono' : ''}" data-env="${esc(env.key)}" type="${env.secret ? 'password' : 'text'}" value="${esc(value)}" autocomplete="off" />
    </label>`;
  }).join('');
  body.innerHTML = `
    <div class="form-grid">
      ${app.container_port > 0 ? `<label class="field"><span class="label">域名${app.domain_required ? ' *' : '（可选）'}</span>
        <input class="input" id="remote-domain" placeholder="app.example.com" value="${esc(domain)}" />
        <div class="tiny muted">填写后安装完成会自动创建 Nginx 反向代理；SSL 可在证书页面申请。</div></label>
      <label class="field"><span class="label">本机端口 *</span>
        <input class="input mono" id="remote-port" type="number" min="1024" max="65535" value="${port}" />
      </label>` : ''}
      ${envFields}
      <pre class="log-view span-2" id="remote-install-log" style="max-height:240px;margin:0">等待开始…</pre>
    </div>`;
  const m = modal({
    title: `${replacing ? '更新' : '安装'} ${app.name}`,
    subtitle: `${app.image}`,
    size: 'wide',
    body,
    footer: [
      { label: '取消', variant: 'btn-ghost' },
      {
        label: replacing ? '开始更新' : '开始安装', variant: 'btn-primary', icon: 'download',
        onClick: async () => {
          const log = body.querySelector('#remote-install-log');
          const portal = body.querySelector('#remote-port');
          const hostPort = portal ? Number(portal.value) : 0;
          if (portal && (!hostPort || hostPort < 1024 || hostPort > 65535)) {
            toast('本机端口必须在 1024–65535 之间', 'warn');
            return false;
          }
          const domainInput = body.querySelector('#remote-domain');
          const domainValue = domainInput ? domainInput.value.trim().toLowerCase() : '';
          if (domainInput && app.domain_required && !domainValue) {
            toast('该应用必须填写域名', 'warn');
            return false;
          }
          const env = {};
          body.querySelectorAll('[data-env]').forEach((input) => { env[input.dataset.env] = input.value; });
          try {
            log.textContent = '正在创建安装任务…';
            const res = await api.installRemoteApp({
              id: app.id, host_port: hostPort, env, domain: domainValue, replace: replacing,
            });
            let ok = false;
            for (;;) {
              await sleep(2000);
              const job = await api.appJob(res.job_id);
              log.textContent = job.log || '安装中…';
              log.scrollTop = log.scrollHeight;
              if (job.status !== 'running') {
                ok = job.status === 'success';
                if (!ok) toast('应用安装失败，请查看日志', 'error');
                break;
              }
            }
            if (ok) {
              if (domainValue && app.container_port > 0 && !(replacing && installed?.domain === domainValue)) {
                log.textContent += `\n\n正在创建 Nginx 反向代理：${domainValue} → 127.0.0.1:${res.host_port || hostPort}…`;
                try {
                  await api.createSite({
                    domain: domainValue, type: 'proxy', proxy_to: `127.0.0.1:${res.host_port || hostPort}`,
                    root_path: '', template: 'default', remark: `应用：${app.name}`,
                  });
                  log.textContent += '\n网站创建完成，可以访问 http://' + domainValue;
                  toast(`${app.name} 安装完成，站点已创建`);
                } catch (siteErr) {
                  log.textContent += '\n应用已安装，但自动创建站点失败：' + siteErr.message;
                  toast('应用已安装，但自动创建域名失败：' + siteErr.message, 'error');
                }
              } else {
                toast(`${app.name} 安装完成`);
              }
              await load();
              m.close();
            }
          } catch (err) {
            log.textContent += `\n\n安装失败：${err.message}`;
            toast(err.message, 'error');
          }
          return false;
        },
      },
    ],
  });
}

function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

function notice(type, html) {
  return `<div class="notice ${type}" style="margin-bottom:10px">${icon(type === 'danger' ? 'alert' : type === 'warn' ? 'alert' : 'info', 15)}<div>${html}</div></div>`;
}

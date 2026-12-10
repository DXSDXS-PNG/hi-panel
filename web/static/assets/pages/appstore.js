// 应用商店：运行环境检测、安装与服务控制

import { api } from '../api.js';
import {
  esc, icon, toast, modal, confirmDialog, badge,
} from '../ui.js';

let data = null;
let phpData = null;

export async function render(root) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>应用商店</h2>
          <p>系统包安装默认运行环境；PHP 多版本走 Docker，版本和扩展互不影响。</p>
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

      <div class="card" style="margin-top:18px">
        <div class="card-head">
          <div>
            <h3>PHP 多版本（Docker）</h3>
            <div class="sub">每个版本独立容器、独立 php.ini，只监听 127.0.0.1，建站时可直接选版本</div>
          </div>
          <button class="btn btn-primary btn-sm" id="php-install">${icon('plus', 14)} 安装 PHP 版本</button>
        </div>
        <div class="card-body">
          <div id="php-runtimes"><div class="empty"><div class="ico">${icon('box', 24)}</div><h4>正在读取 PHP 运行时…</h4></div></div>
        </div>
      </div>
    </div>`;

  document.getElementById('apps-refresh').addEventListener('click', () => load(true));
  document.getElementById('php-install').addEventListener('click', () => openPHPInstall());
  await load();
}

async function load(notify = false) {
  try {
    const [apps, php] = await Promise.all([
      api.apps(),
      api.phpApps().catch(() => null),
    ]);
    data = apps;
    phpData = php;
    renderNotice();
    renderSummary();
    renderGrid();
    renderPHP();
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
  if (phpData && !phpData.docker?.available) {
    parts.push(notice('warn', `PHP 多版本需要 Docker：${esc(phpData.docker?.message || '请先安装 Docker')}`));
  }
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
  box.querySelectorAll('[data-php-install]').forEach((b) => {
    b.addEventListener('click', () => openPHPInstall());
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
  const phpDocker = app.id === 'php'
    ? `<button class="btn btn-ghost btn-sm" data-php-install>${icon('box', 13)} Docker 版本</button>`
    : '';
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
    <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:auto">${action}${phpDocker}</div>
  </div>`;
}

function renderPHP() {
  const box = document.getElementById('php-runtimes');
  if (!box) return;
  if (!phpData) {
    box.innerHTML = notice('warn', 'PHP 多版本接口不可用，请刷新页面或确认面板版本。');
    return;
  }
  if (!phpData.docker?.available) {
    box.innerHTML = notice('warn', esc(phpData.docker?.message || 'Docker 不可用，安装 Docker 后才能使用 PHP 多版本。'));
    return;
  }
  const runtimes = phpData.runtimes || [];
  if (!runtimes.length) {
    box.innerHTML = `<div class="empty"><div class="ico">${icon('box', 24)}</div>
      <h4>还没有 Docker PHP 运行时</h4>
      <p class="muted">点右上角「安装 PHP 版本」，选择 8.3 和常用扩展即可。</p></div>`;
    return;
  }
  box.innerHTML = `<div class="table-wrap"><table class="table">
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
  box.querySelectorAll('[data-php-control]').forEach((b) => {
    b.addEventListener('click', () => controlPHP(b.dataset.phpControl, b.dataset.action));
  });
}

async function controlPHP(container, action) {
  if (action === 'remove') {
    const ok = await confirmDialog({
      title: '删除 PHP 运行时',
      message: `确认删除容器 ${container}？使用它的网站会无法访问。`,
      confirmText: '删除',
      danger: true,
    });
    if (!ok) return;
  }
  try {
    await api.controlPHP(container, action);
    toast(action === 'remove' ? '容器已删除' : '操作成功');
    await load();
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

function openPHPInstall() {
  if (!phpData?.docker?.available) {
    toast(phpData?.docker?.message || 'Docker 不可用，请先安装 Docker', 'warn');
    return;
  }
  const versions = phpData.versions || [];
  const extensions = phpData.extensions || [];
  const defaults = new Set(['pdo_mysql', 'mbstring', 'gd', 'zip', 'opcache', 'redis']);
  const body = document.createElement('div');
  body.innerHTML = `
    ${notice('info', '首次安装会构建 PHP 镜像（下载基础镜像 + 编译扩展），可能需要几分钟。构建完成后会启动容器并映射到 127.0.0.1。')}
    <div class="form-grid">
      <label class="field"><span class="label">PHP 版本</span>
        <select class="select" id="php-ver">
          ${versions.map((v) => `<option value="${esc(v)}" ${v === '8.3' ? 'selected' : ''}>PHP ${esc(v)}</option>`).join('')}
        </select>
      </label>
      <label class="field"><span class="label">监听端口</span>
        <input class="input mono" id="php-port" type="number" min="1024" max="65535" value="9001" />
        <span class="hint">只绑定 127.0.0.1，不对外网开放</span>
      </label>
      <label class="field span-2"><span class="label">PHP 扩展</span>
        <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(140px,1fr));gap:6px 12px">
          ${extensions.map((e) => `<label class="tiny" style="display:flex;align-items:center;gap:6px"><input type="checkbox" value="${esc(e)}" ${defaults.has(e) ? 'checked' : ''}/> ${esc(e)}</label>`).join('')}
        </div>
      </label>
    </div>
    <pre class="log-view" id="php-build-log" style="max-height:320px;margin-top:12px">等待开始…</pre>`;
  const pre = body.querySelector('#php-build-log');
  modal({
    title: '安装 PHP 运行时',
    subtitle: 'Docker + 官方 php:<版本>-fpm 镜像',
    size: 'wide',
    body,
    footer: [
      { label: '关闭', variant: 'btn-ghost' },
      {
        label: '开始安装', variant: 'btn-primary', icon: 'download',
        onClick: async () => {
          const version = body.querySelector('#php-ver').value;
          const port = Number(body.querySelector('#php-port').value);
          const exts = [...body.querySelectorAll('input[type=checkbox]:checked')].map((x) => x.value);
          if (!port || port < 1024 || port > 65535) {
            toast('端口必须在 1024–65535 之间', 'warn');
            return false;
          }
          try {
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
            pre.textContent += `\n\n安装失败：${err.message}`;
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

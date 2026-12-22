// Hi Panel · 应用入口（登录、初始化、主框架、路由）

const SITE_TITLE = 'Hi Panel（你好面板）· Linux 云服务器可视化管理面板';

import { api, ApiError } from './api.js';
import {
  esc, icon, toast, modal, dropdown,
} from './ui.js';
import { readCookie } from './api.js';
import { listTasks, subscribeTasks } from './tasks.js';
import * as overviewPage from './pages/overview.js';
import * as filesPage from './pages/files.js';
import * as securityPage from './pages/security.js';
import * as sitesPage from './pages/sites.js';
import * as databasesPage from './pages/databases.js';
import * as sslPage from './pages/ssl.js';
import * as trashPage from './pages/trash.js';
import * as appstorePage from './pages/appstore.js';
import * as systemPage from './pages/system.js';
import * as tasksPage from './pages/tasks.js';
import * as logsPage from './pages/logs.js';
import * as terminalPage from './pages/terminal.js';
import * as settingsPage from './pages/settings.js';
import { initUpdater } from './updater.js';

const appEl = document.getElementById('app');

const PAGES = [
  { key: 'overview', label: '概览', icon: 'overview', group: '常用', page: overviewPage },
  { key: 'sites', label: '网站', icon: 'globe', group: '常用', page: sitesPage },
  { key: 'databases', label: '数据库', icon: 'database', group: '常用', page: databasesPage },
  { key: 'ssl', label: 'SSL 证书', icon: 'shield', group: '常用', page: sslPage },
  { key: 'files', label: '文件', icon: 'folder', group: '常用', page: filesPage },
  { key: 'security', label: '安全', icon: 'shield', group: '常用', page: securityPage },
  { key: 'trash', label: '回收站', icon: 'trash', group: '常用', page: trashPage },
  { key: 'appstore', label: '应用商店', icon: 'box', group: '运维', page: appstorePage },
  { key: 'tasks', label: '计划任务', icon: 'clock', group: '运维', page: tasksPage },
  { key: 'system', label: '进程与服务', icon: 'activity', group: '运维', page: systemPage },
  { key: 'logs', label: '日志', icon: 'file-text', group: '运维', page: logsPage },
  { key: 'terminal', label: '终端', icon: 'terminal', group: '运维', page: terminalPage },
  { key: 'settings', label: '设置', icon: 'settings', group: '其他', page: settingsPage },
];

const state = {
  meta: null,
  user: null,
  csrf: '',
  current: 'overview',
};

let cleanups = [];
let shellEl = null;
let hashBound = false;
let taskTimer = null;
let tasksBound = false;
let lastActiveJobs = [];
let routeSeq = 0;

function pageByKey(key) {
  return PAGES.find((p) => p.key === key) || PAGES[0];
}

function fieldValue(form, name) {
  const input = form.querySelector(`[name="${name}"]`);
  return input ? input.value : '';
}

// ---------- 启动 ----------

async function boot() {
  let meta;
  try {
    meta = await api.meta();
  } catch (err) {
    renderFatal(err);
    return;
  }
  state.meta = meta;
  document.title = SITE_TITLE;
  if (meta.needs_setup) {
    renderSetup();
    return;
  }
  try {
    const me = await api.me();
    state.user = me.user;
    state.csrf = me.csrf || readCookie('hp_csrf');
  } catch {
    renderLogin();
    return;
  }
  if (state.user?.must_change_pwd) {
    renderForcedPassword();
    return;
  }
  renderShell();
}

function renderFatal(err) {
  appEl.className = '';
  appEl.innerHTML = `
    <div class="boot">
      <div class="boot-inner">
        <img src="/assets/img/logo.png" width="58" height="58" alt="" />
        <div class="boot-title">连不上面板服务</div>
        <p class="boot-hint">${esc(err?.message || '未知错误')}</p>
        <div class="boot-error">
          <p class="tiny muted">请确认：面板服务是否正在运行（systemctl status hello-panel），以及访问地址是否正确。</p>
        </div>
        <button class="btn btn-primary" id="fatal-retry">重新连接</button>
      </div>
    </div>`;
  document.getElementById('fatal-retry')?.addEventListener('click', () => location.reload());
}

// ---------- 登录 / 初始化 ----------

function authArt() {
  return `
    <div class="auth-art">
      <div class="auth-brand">
        <img src="/assets/img/logo.png" alt="" />
        <div>
          <strong>Hi Panel</strong>
          <div class="brand-sub">Linux.Hi.Cn</div>
        </div>
      </div>
      <div class="auth-hi" aria-hidden="true">
        <img src="/assets/img/logo.png" alt="" />
      </div>
    </div>`;
}

function authShell(art, card) {
  appEl.className = '';
  appEl.innerHTML = `<div class="auth">${art}<div class="auth-main">${card}</div></div>`;
  return appEl;
}

function renderLogin() {
  shellEl = null;
  stopTaskPolling();
  authShell(
    authArt(),
    `<div class="auth-card">
      <h2>欢迎回来</h2>
      <form class="auth-form" id="login-form" autocomplete="on">
        <div class="auth-error" id="login-error"></div>
        <label class="field">
          <span class="label">用户名</span>
          <input class="input" name="username" autocomplete="username" required />
        </label>
        <label class="field">
          <span class="label">密码</span>
          <div class="password-box">
            <input class="input" type="password" name="password" autocomplete="current-password" required />
            <button class="btn-icon" type="button" data-toggle-pwd aria-label="显示密码">${icon('eye', 17)}</button>
          </div>
        </label>
        <label class="field" id="totp-field" hidden>
          <span class="label">两步验证码</span>
          <input class="input mono" name="code" inputmode="numeric" autocomplete="one-time-code" placeholder="6 位验证码或恢复码" />
        </label>
        <button class="btn btn-primary btn-lg btn-block" type="submit" id="login-submit">登录面板</button>
      </form>
      <p class="auth-tip">忘记密码：<code>hello-panel reset-password</code></p>
    </div>`,
  );

  const form = document.getElementById('login-form');
  const errBox = document.getElementById('login-error');
  form.querySelector('[data-toggle-pwd]').addEventListener('click', (e) => {
    const input = form.querySelector('input[name=password]');
    const show = input.type === 'password';
    input.type = show ? 'text' : 'password';
    e.currentTarget.innerHTML = icon(show ? 'eye-off' : 'eye', 17);
  });
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    errBox.classList.remove('show');
    const btn = document.getElementById('login-submit');
    const username = fieldValue(form, 'username').trim();
    const password = fieldValue(form, 'password');
    const code = fieldValue(form, 'code').trim();
    btn.disabled = true;
    btn.innerHTML = '<span class="spin"></span> 正在登录…';
    try {
      const res = await api.login(username, password, code);
      state.user = res.user;
      state.csrf = res.csrf || readCookie('hp_csrf');
      if (res.must_change_pwd) {
        renderForcedPassword();
        return;
      }
      toast('登录成功，欢迎回来');
      renderShell();
    } catch (err) {
      errBox.textContent = err.message;
      errBox.classList.add('show');
      if (err.data?.twofa_required) {
        const f = document.getElementById('totp-field');
        f.hidden = false;
        f.querySelector('input').focus();
      }
      btn.disabled = false;
      btn.textContent = '登录面板';
    }
  });
}

function renderSetup() {
  shellEl = null;
  authShell(
    authArt(),
    `<div class="auth-card">
      <h2>创建管理员账号</h2>
      <form class="auth-form" id="setup-form">
        <div class="auth-error" id="setup-error"></div>
        <label class="field">
          <span class="label">管理员用户名</span>
          <input class="input" name="username" pattern="[a-zA-Z][a-zA-Z0-9_]{2,31}" required />
        </label>
        <label class="field">
          <span class="label">设置密码</span>
          <input class="input" type="password" name="password" minlength="8" required />
        </label>
        <label class="field">
          <span class="label">再输一次密码</span>
          <input class="input" type="password" name="password2" minlength="8" required />
        </label>
        <button class="btn btn-primary btn-lg btn-block" type="submit" id="setup-submit">创建并进入面板</button>
      </form>
    </div>`,
  );

  const form = document.getElementById('setup-form');
  const errBox = document.getElementById('setup-error');
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    errBox.classList.remove('show');
    if (fieldValue(form, 'password') !== fieldValue(form, 'password2')) {
      errBox.textContent = '两次输入的密码不一致';
      errBox.classList.add('show');
      return;
    }
    const btn = document.getElementById('setup-submit');
    btn.disabled = true;
    btn.innerHTML = '<span class="spin"></span> 正在创建…';
    try {
      await api.setup(fieldValue(form, 'username').trim(), fieldValue(form, 'password'), state.meta?.panel_name);
      const me = await api.me();
      state.user = me.user;
      state.csrf = me.csrf || readCookie('hp_csrf');
      toast('管理员账号创建成功');
      renderShell();
    } catch (err) {
      errBox.textContent = err.message;
      errBox.classList.add('show');
      btn.disabled = false;
      btn.textContent = '创建并进入面板';
    }
  });
}

function renderForcedPassword() {
  shellEl = null;
  authShell(
    authArt(),
    `<div class="auth-card">
      <h2>设置新密码</h2>
      <form class="auth-form" id="pwd-form">
        <div class="auth-error" id="pwd-error"></div>
        <label class="field">
          <span class="label">当前密码</span>
          <input class="input" type="password" name="old_password" autocomplete="current-password" required />
        </label>
        <label class="field">
          <span class="label">新密码</span>
          <input class="input" type="password" name="new_password" minlength="8" autocomplete="new-password" required />
        </label>
        <label class="field">
          <span class="label">确认新密码</span>
          <input class="input" type="password" name="new_password2" minlength="8" autocomplete="new-password" required />
        </label>
        <button class="btn btn-primary btn-lg btn-block" type="submit" id="pwd-submit">保存并进入面板</button>
      </form>
      <p class="auth-tip">登录用户：<strong>${esc(state.user?.username || '')}</strong></p>
    </div>`,
  );
  const form = document.getElementById('pwd-form');
  const errBox = document.getElementById('pwd-error');
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    errBox.classList.remove('show');
    if (fieldValue(form, 'new_password') !== fieldValue(form, 'new_password2')) {
      errBox.textContent = '两次输入的新密码不一致';
      errBox.classList.add('show');
      return;
    }
    const btn = document.getElementById('pwd-submit');
    btn.disabled = true;
    btn.innerHTML = '<span class="spin"></span> 正在保存…';
    try {
      const res = await api.changePassword(fieldValue(form, 'old_password'), fieldValue(form, 'new_password'));
      state.csrf = res.csrf || readCookie('hp_csrf');
      state.user.must_change_pwd = false;
      toast('密码已更新');
      renderShell();
    } catch (err) {
      errBox.textContent = err.message;
      errBox.classList.add('show');
      btn.disabled = false;
      btn.textContent = '保存并进入面板';
    }
  });
}

// ---------- 主框架 ----------

function sidebarHtml() {
  return PAGES.map((p) => `
      <a class="nav-item" data-nav="${p.key}" href="#/${p.key}">
        ${icon(p.icon, 18)}<span>${esc(p.label)}</span>
        ${p.key === 'ssl' ? '<span class="nav-badge" id="nav-ssl-badge" hidden>!</span>' : ''}
      </a>`).join('');
}

function renderShell() {
  appEl.className = '';
  appEl.innerHTML = `
    <div class="shell">
      <aside class="sidebar" id="sidebar">
        <div class="brand">
          <img src="/assets/img/logo.png" alt="" />
          <div>
            <div class="brand-name">${esc(state.meta?.panel_name || 'Hi Panel')}</div>
            <div class="brand-sub">Linux.Hi.Cn</div>
          </div>
          <div class="brand-progress" id="brand-progress" hidden title="任务进度">
            <svg viewBox="0 0 36 36" aria-hidden="true">
              <circle class="ring-bg" cx="18" cy="18" r="15" fill="none" stroke-width="3"/>
              <circle class="ring-fg" id="brand-progress-ring" cx="18" cy="18" r="15" fill="none" stroke-width="3" stroke-dasharray="94.25" stroke-dashoffset="94.25"/>
            </svg>
            <span id="brand-progress-text">0%</span>
          </div>
        </div>
        <nav>${sidebarHtml()}</nav>
        <div class="sidebar-user" id="sidebar-user" title="${esc(state.user?.username || '')}">
          ${icon('user', 19)}
        </div>
      </aside>
      <div class="main">
        <header class="topbar">
          <button class="btn-icon menu-toggle" id="menu-toggle" aria-label="菜单">${icon('menu', 20)}</button>
          <div>
            <h1 id="topbar-title">概览</h1>
          </div>
          <div class="topbar-actions">
          </div>
        </header>
        <main class="content" id="page"></main>
      </div>
      <button class="update-fab" id="panel-update-fab" type="button" title="检查面板更新">${icon('download', 15)} 检查更新</button>
    </div>`;

  shellEl = appEl;
  const toggle = document.getElementById('menu-toggle');
  toggle.addEventListener('click', () => document.body.classList.toggle('nav-open'));
  document.getElementById('page').addEventListener('click', () => document.body.classList.remove('nav-open'));
  document.querySelectorAll('[data-nav]').forEach((a) => {
    a.addEventListener('click', () => document.body.classList.remove('nav-open'));
  });
  document.getElementById('sidebar-user').addEventListener('click', (e) => {
    dropdown(e.currentTarget, [
      { label: '修改登录密码', icon: 'key', onClick: () => openChangePassword() },
      { label: '面板设置', icon: 'settings', onClick: () => navigate('settings') },
      { sep: true },
      { label: '退出登录', icon: 'logout', danger: true, onClick: () => logout() },
    ]);
  });

  if (!hashBound) {
    hashBound = true;
    window.addEventListener('hashchange', route);
  }
  if (!location.hash) {
    history.replaceState(null, '', '#/overview');
  }
  document.getElementById('brand-progress')?.addEventListener('click', () => openTaskProgress());
  startTaskPolling();
  route();
  checkSSLBanner();
  initUpdater();
}

function stopTaskPolling() {
  if (taskTimer) {
    clearInterval(taskTimer);
    taskTimer = null;
  }
}

function startTaskPolling() {
  stopTaskPolling();
  if (!tasksBound) {
    tasksBound = true;
    subscribeTasks(() => refreshTaskRing());
  }
  const tick = async () => {
    try {
      const data = await api.activeTasks();
      lastActiveJobs = data.jobs || [];
      refreshTaskRing();
    } catch { /* 忽略轮询失败 */ }
  };
  tick();
  taskTimer = setInterval(tick, 2000);
}

function refreshTaskRing() {
  const local = listTasks().filter((t) => t.status === 'running');
  renderBrandProgress([...lastActiveJobs, ...local]);
}

function renderBrandProgress(jobs) {
  const el = document.getElementById('brand-progress');
  const ring = document.getElementById('brand-progress-ring');
  const text = document.getElementById('brand-progress-text');
  if (!el || !ring || !text) return;
  if (!jobs.length) {
    el.hidden = true;
    return;
  }
  const total = jobs.reduce((sum, job) => sum + Math.max(0, Math.min(100, Number(job.progress) || 0)), 0);
  const p = Math.round(total / jobs.length);
  const circumference = 94.25;
  ring.style.strokeDashoffset = String(circumference * (1 - p / 100));
  text.textContent = `${p}%`;
  el.title = jobs.length > 1 ? `${jobs.length} 个任务进行中` : `${jobs[0].app_id} ${p}%`;
  el.hidden = false;
}

async function openTaskProgress() {
  const body = document.createElement('div');
  body.innerHTML = '<div id="task-progress-list"></div>';
  const known = new Map();
  for (const task of listTasks()) known.set(task.id, task);
  let timer = null;
  let historyLoaded = false;
  const m = modal({
    title: '任务进度',
    size: 'wide',
    body,
    footer: [{ label: '关闭', variant: 'btn-ghost' }],
    onClose: () => { if (timer) clearInterval(timer); },
  });
  const box = body.querySelector('#task-progress-list');
  const openState = new Map();
  box.addEventListener('toggle', (e) => {
    if (e.target.matches?.('.task-item')) openState.set(e.target.dataset.job, e.target.open);
  }, true);

  const taskName = (job) => job.title || job.app_id || job.id || '任务';
  const taskItem = (job) => {
    const p = Math.max(0, Math.min(100, Number(job.progress) || 0));
    const running = job.status === 'running';
    const failed = job.status === 'failed';
    const open = openState.has(job.id) ? openState.get(job.id) : (running || failed);
    const badgeHtml = running
      ? '<span class="badge badge-blue">进行中</span>'
      : failed
        ? '<span class="badge badge-red">失败</span>'
        : '<span class="badge badge-green">成功</span>';
    return `<details class="task-item" data-job="${esc(job.id)}" ${open ? 'open' : ''}>
      <summary>
        <span class="task-name">${esc(taskName(job))}</span>
        ${badgeHtml}
        <span class="mono tiny">${p}%</span>
        <span class="task-caret">${icon('chevron-down', 14)}</span>
      </summary>
      <div class="task-log"><pre class="log-view">${esc(job.log || '暂无日志')}</pre></div>
    </details>`;
  };

  const render = () => {
    const jobs = [...known.values()].sort((a, b) => {
      const ta = Date.parse(a.started_at || '') || 0;
      const tb = Date.parse(b.started_at || '') || 0;
      return tb - ta;
    });
    if (!jobs.length) {
      box.innerHTML = '<div class="empty" style="padding:26px"><div class="ico">' + icon('box', 24) + '</div><h4>暂无任务记录</h4></div>';
      return;
    }
    const groups = [
      ['running', '进行中', jobs.filter((j) => j.status === 'running')],
      ['success', '安装成功', jobs.filter((j) => j.status === 'success')],
      ['failed', '安装失败', jobs.filter((j) => j.status !== 'running' && j.status !== 'success')],
    ];
    box.innerHTML = groups.filter(([, , items]) => items.length).map(([key, label, items]) => `
      <div class="task-group task-group-${key}">
        <div class="task-group-head"><span>${label}</span><span class="tiny muted">${items.length}</span></div>
        ${items.map(taskItem).join('')}
      </div>`).join('');
    box.querySelectorAll('.task-item[open] .log-view').forEach((pre) => { pre.scrollTop = pre.scrollHeight; });
  };

  const refresh = async () => {
    try {
      for (const task of listTasks()) known.set(task.id, task);
      if (!historyLoaded) {
        const history = await api.appHistory();
        for (const job of history.jobs || []) known.set(job.id, job);
        historyLoaded = true;
      }
      const active = await api.activeTasks();
      const ids = new Set((active.jobs || []).map((j) => j.id));
      for (const id of [...known.keys()]) {
        if (!ids.has(id) && known.get(id)?.status === 'running' && !known.get(id)?.local) {
          const job = await api.appJob(id);
          if (job) known.set(id, job);
        }
      }
      for (const j of active.jobs || []) {
        const job = await api.appJob(j.id);
        if (job) known.set(j.id, job);
      }
      render();
      const running = [...known.values()].some((j) => j.status === 'running');
      if (!running && timer) {
        clearInterval(timer);
        timer = null;
      }
    } catch { /* 忽略轮询失败 */ }
  };
  await refresh();
  timer = setInterval(refresh, 1500);
}

function navigate(key) {
  if (location.hash === `#/${key}`) {
    route();
    return;
  }
  location.hash = `#/${key}`;
}

function runCleanups() {
  const fns = cleanups;
  cleanups = [];
  for (const fn of fns) {
    try { fn(); } catch (err) { console.warn('页面清理出错', err); }
  }
}

async function route() {
  if (!shellEl) return;
  const seq = ++routeSeq;
  const key = (location.hash || '#/overview').replace(/^#\/?/, '').split('?')[0] || 'overview';
  const page = pageByKey(key);
  state.current = page.key;
  runCleanups();
  document.querySelectorAll('[data-nav]').forEach((a) => {
    a.classList.toggle('active', a.dataset.nav === page.key);
  });
  const title = document.getElementById('topbar-title');
  const crumb = document.getElementById('topbar-crumb');
  if (title) title.textContent = page.label;
  if (crumb) crumb.textContent = '';
  document.title = page.label ? `${page.label} · ${SITE_TITLE}` : SITE_TITLE;
  const root = document.getElementById('page');
  root.innerHTML = '';
  const ctx = {
    state,
    meta: state.meta,
    navigate,
    onCleanup: (fn) => cleanups.push(fn),
    setSubtitle: (text) => { if (crumb) crumb.textContent = text; },
  };
  try {
    await page.page.render(root, ctx);
  } catch (err) {
    if (seq !== routeSeq) return;
    if (err instanceof ApiError && err.status === 401) return; // 由全局事件处理
    root.innerHTML = `<div class="page">
      <div class="notice danger">${icon('alert', 18)}<div>
        <strong>页面加载失败</strong><br>${esc(err?.message || String(err))}
      </div></div>
      <button class="btn btn-ghost" id="retry-page">${icon('refresh', 15)} 重试</button>
    </div>`;
    document.getElementById('retry-page')?.addEventListener('click', () => route());
  }
}

function openChangePassword() {
  const body = document.createElement('div');
  body.innerHTML = `
    <label class="field"><span class="label">当前密码</span><input class="input" type="password" name="old" autocomplete="current-password" /></label>
    <label class="field"><span class="label">新密码</span><input class="input" type="password" name="new" autocomplete="new-password" /></label>
    <label class="field"><span class="label">确认新密码</span><input class="input" type="password" name="new2" autocomplete="new-password" /></label>`;
  body.style.display = 'grid';
  body.style.gap = '14px';
  const m = modal({
    title: '修改登录密码',
    body,
    footer: [
      { label: '取消', variant: 'btn-ghost' },
      {
        label: '保存新密码',
        variant: 'btn-primary',
        onClick: async (close) => {
          const oldPwd = body.querySelector('[name=old]').value;
          const newPwd = body.querySelector('[name=new]').value;
          const new2 = body.querySelector('[name=new2]').value;
          if (newPwd !== new2) { toast('两次输入的新密码不一致', 'warn'); return false; }
          const res = await api.changePassword(oldPwd, newPwd);
          state.csrf = res.csrf || readCookie('hp_csrf');
          toast('密码已更新');
          close();
          return false;
        },
      },
    ],
  });
}

async function logout() {
  try {
    await api.logout();
  } catch { /* 忽略 */ }
  stopTaskPolling();
  runCleanups();
  state.user = null;
  state.csrf = '';
  toast('已退出登录', 'info');
  renderLogin();
}

async function checkSSLBanner() {
  try {
    const data = await api.ssl();
    const bad = (data.certs || []).filter((c) => c.fail_count >= 3 || (c.days_left >= 0 && c.days_left < 7));
    const badge = document.getElementById('nav-ssl-badge');
    if (badge && bad.length) badge.hidden = false;
    if (bad.length) {
      toast(`有 ${bad.length} 张证书需要关注（即将过期或续签失败）`, 'warn', 6000);
    }
  } catch { /* 忽略 */ }
}

window.addEventListener('hp:auth-expired', () => {
  if (!state.user) return;
  runCleanups();
  state.user = null;
  shellEl = null;
  toast('登录已失效，请重新登录', 'warn');
  renderLogin();
});

boot();

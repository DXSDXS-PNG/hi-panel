// 你好面板 · 应用入口（登录、初始化、主框架、路由）

import { api, ApiError } from './api.js';
import {
  esc, icon, toast, modal, dropdown,
} from './ui.js';
import { readCookie } from './api.js';
import * as overviewPage from './pages/overview.js';
import * as filesPage from './pages/files.js';
import * as sitesPage from './pages/sites.js';
import * as sslPage from './pages/ssl.js';
import * as appstorePage from './pages/appstore.js';
import * as systemPage from './pages/system.js';
import * as tasksPage from './pages/tasks.js';
import * as logsPage from './pages/logs.js';
import * as terminalPage from './pages/terminal.js';
import * as settingsPage from './pages/settings.js';

const appEl = document.getElementById('app');

const PAGES = [
  { key: 'overview', label: '概览', icon: 'overview', desc: '服务器状态一眼看清', group: '常用', page: overviewPage },
  { key: 'files', label: '文件', icon: 'folder', desc: '上传、下载、在线编辑', group: '常用', page: filesPage },
  { key: 'sites', label: '网站', icon: 'globe', desc: '一键建站与 Nginx 配置', group: '常用', page: sitesPage },
  { key: 'ssl', label: 'SSL 证书', icon: 'shield', desc: '免费 DV 证书与自动续签', group: '常用', page: sslPage },
  { key: 'appstore', label: '应用商店', icon: 'box', desc: '安装 Nginx / PHP / 数据库 / Redis', group: '运维', page: appstorePage },
  { key: 'system', label: '进程与服务', icon: 'activity', desc: '服务、进程、端口、Docker', group: '运维', page: systemPage },
  { key: 'tasks', label: '计划任务', icon: 'clock', desc: '定时执行命令', group: '运维', page: tasksPage },
  { key: 'logs', label: '日志', icon: 'file-text', desc: '查看服务与网站日志', group: '运维', page: logsPage },
  { key: 'terminal', label: '终端', icon: 'terminal', desc: '浏览器里的命令行', group: '运维', page: terminalPage },
  { key: 'settings', label: '设置', icon: 'settings', desc: '账号与面板配置', group: '其他', page: settingsPage },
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
  document.title = `${meta.panel_name} · 云服务器管理`;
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
        <img src="/assets/img/logo.svg" width="58" height="58" alt="" />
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

function authArt(title, subtitle, points) {
  return `
    <div class="auth-art">
      <div class="auth-brand">
        <img src="/assets/img/logo.svg" alt="" />
        <div>
          <strong>你好面板</strong>
          <span>HELLO PANEL · 让你的服务器好管一点</span>
        </div>
      </div>
      <div class="auth-hero">
        <h1>${title}</h1>
        <p>${subtitle}</p>
        <ul class="auth-points">
          ${points.map((p) => `<li>${icon('check', 20)}<span>${p}</span></li>`).join('')}
        </ul>
      </div>
      <div class="auth-art-foot">
        <span>本地部署</span>
        <span>·</span>
        <span>凭证不出你的服务器</span>
        <span>·</span>
        <span>无第三方追踪</span>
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
  authShell(
    authArt(
      '服务器管理，<br>本该<em>这么简单</em>',
      '不用记命令、不用配 SSH。登录后在网页里点一点，就能建站、传文件、开证书。',
      [
        '文件、网站、证书、进程，一个网页全搞定',
        '免费 SSL 证书自动申请、自动续签',
        '所有数据留在你的服务器，我们不中转流量',
      ],
    ),
    `<div class="auth-card">
      <h2>欢迎回来</h2>
      <p class="auth-sub">登录 ${esc(state.meta?.panel_name || '你好面板')}，开始管理你的服务器</p>
      <form class="auth-form" id="login-form" autocomplete="on">
        <div class="auth-error" id="login-error"></div>
        <label class="field">
          <span class="label">用户名</span>
          <input class="input" name="username" value="admin" autocomplete="username" required />
        </label>
        <label class="field">
          <span class="label">密码</span>
          <div class="password-box">
            <input class="input" type="password" name="password" autocomplete="current-password" required />
            <button class="btn-icon" type="button" data-toggle-pwd aria-label="显示密码">${icon('eye', 17)}</button>
          </div>
        </label>
        <button class="btn btn-primary btn-lg btn-block" type="submit" id="login-submit">登录面板</button>
      </form>
      <p class="auth-tip">忘记密码？通过 SSH 登录服务器：先 <code>systemctl stop hello-panel</code>，再执行 <code>hello-panel reset-password -config /etc/hello-panel/config.json</code>，最后启动服务。</p>
      <p class="auth-tip center">${esc(state.meta?.hostname || '')} · v${esc(state.meta?.version || '')}</p>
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
    btn.disabled = true;
    btn.innerHTML = '<span class="spin"></span> 正在登录…';
    try {
      const res = await api.login(username, password);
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
      btn.disabled = false;
      btn.textContent = '登录面板';
    }
  });
}

function renderSetup() {
  shellEl = null;
  authShell(
    authArt(
      '第一次见面，<br>先给面板<em>上个锁</em>',
      '这是你服务器的管理面板。创建一个属于你的管理员账号，之后凭它登录。',
      [
        '账号密码只保存在这台服务器的面板数据目录',
        '密码使用 PBKDF2 加盐哈希，无法被还原',
        '首次登录后仍可随时修改密码',
      ],
    ),
    `<div class="auth-card">
      <h2>创建管理员账号</h2>
      <p class="auth-sub">面板还没有初始化。设置好账号密码后，即可开始使用。</p>
      <form class="auth-form" id="setup-form">
        <div class="auth-error" id="setup-error"></div>
        <label class="field">
          <span class="label">管理员用户名</span>
          <input class="input" name="username" placeholder="例如 admin" pattern="[a-zA-Z][a-zA-Z0-9_]{2,31}" required />
          <span class="hint">字母开头，3-32 位，只能包含字母、数字、下划线</span>
        </label>
        <label class="field">
          <span class="label">设置密码</span>
          <input class="input" type="password" name="password" minlength="8" required />
          <span class="hint">至少 8 位，建议字母 + 数字 + 符号混合</span>
        </label>
        <label class="field">
          <span class="label">再输一次密码</span>
          <input class="input" type="password" name="password2" minlength="8" required />
        </label>
        <button class="btn btn-primary btn-lg btn-block" type="submit" id="setup-submit">创建并进入面板</button>
      </form>
      <p class="auth-tip">提示：如果是通过安装脚本部署，页面通常已完成初始化，直接登录即可。</p>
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
    authArt(
      '最后一步：<br>把初始密码<em>换掉</em>',
      '为了安全，安装脚本生成的是临时密码，首次登录必须修改。',
      ['新密码至少 8 位', '不要使用 admin、12345678 等常见密码', '修改后其他设备的登录会立即失效'],
    ),
    `<div class="auth-card">
      <h2>设置新密码</h2>
      <p class="auth-sub">首次登录需要先修改安装时生成的初始密码。</p>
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
  const groups = [];
  for (const p of PAGES) {
    let g = groups.find((x) => x.name === p.group);
    if (!g) { g = { name: p.group, items: [] }; groups.push(g); }
    g.items.push(p);
  }
  return groups.map((g) => `
    <div class="nav-group">${esc(g.name)}</div>
    ${g.items.map((p) => `
      <a class="nav-item" data-nav="${p.key}" href="#/${p.key}">
        ${icon(p.icon, 18)}<span>${esc(p.label)}</span>
        ${p.key === 'ssl' ? '<span class="nav-badge" id="nav-ssl-badge" hidden>!</span>' : ''}
      </a>`).join('')}`).join('');
}

function renderShell() {
  appEl.className = '';
  appEl.innerHTML = `
    <div class="shell">
      <aside class="sidebar" id="sidebar">
        <div class="brand">
          <img src="/assets/img/logo.svg" alt="" />
          <div>
            <div class="brand-name">${esc(state.meta?.panel_name || '你好面板')}</div>
            <div class="brand-sub">HELLO PANEL</div>
          </div>
        </div>
        <nav>${sidebarHtml()}</nav>
        <div class="sidebar-foot">
          <div class="row"><span class="status-dot"></span><span>面板运行中</span></div>
          <div class="row" title="${esc(state.meta?.hostname || '')}">${icon('server', 13)}<span>${esc(state.meta?.hostname || '本地服务器')}</span></div>
          <div>v${esc(state.meta?.version || '')} · ${state.meta?.features?.self_signed ? '自签 HTTPS' : 'HTTPS'}</div>
        </div>
      </aside>
      <div class="main">
        <header class="topbar">
          <button class="btn-icon menu-toggle" id="menu-toggle" aria-label="菜单">${icon('menu', 20)}</button>
          <div>
            <h1 id="topbar-title">概览</h1>
            <div class="crumb" id="topbar-crumb">服务器状态一眼看清</div>
          </div>
          <div class="topbar-actions">
            <button class="btn-icon" id="topbar-help" title="安全提示">${icon('shield', 18)}</button>
            <button class="user-chip" id="user-chip" type="button">
              <span class="avatar">${esc((state.user?.username || 'A').slice(0, 1).toUpperCase())}</span>
              <span class="user-name">${esc(state.user?.username || '')}</span>
              ${icon('chevron-down', 14)}
            </button>
          </div>
        </header>
        <main class="content" id="page"></main>
      </div>
    </div>`;

  shellEl = appEl;
  const toggle = document.getElementById('menu-toggle');
  toggle.addEventListener('click', () => document.body.classList.toggle('nav-open'));
  document.getElementById('page').addEventListener('click', () => document.body.classList.remove('nav-open'));
  document.querySelectorAll('[data-nav]').forEach((a) => {
    a.addEventListener('click', () => document.body.classList.remove('nav-open'));
  });
  document.getElementById('user-chip').addEventListener('click', (e) => {
    dropdown(e.currentTarget, [
      { label: '修改登录密码', icon: 'key', onClick: () => openChangePassword() },
      { label: '面板设置', icon: 'settings', onClick: () => navigate('settings') },
      { sep: true },
      { label: '退出登录', icon: 'logout', danger: true, onClick: () => logout() },
    ]);
  });
  document.getElementById('topbar-help').addEventListener('click', () => {
    modal({
      title: '安全提示',
      body: `<div class="notice">${icon('shield', 18)}<div>
        面板以 ${esc(state.meta?.features?.linux ? 'root' : '当前用户')} 权限运行，请使用强密码并妥善保管。
        公网访问建议只开放面板端口，并在云厂商安全组中限制来源 IP。</div></div>
        <p class="tiny muted">你好面板不会上传你的文件、命令或凭证；除你主动配置的平台地址外，不向任何第三方发送数据。</p>`,
      footer: [{ label: '知道了', variant: 'btn-primary' }],
    });
  });

  if (!hashBound) {
    hashBound = true;
    window.addEventListener('hashchange', route);
  }
  if (!location.hash) {
    history.replaceState(null, '', '#/overview');
  }
  route();
  checkSSLBanner();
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
  if (crumb) crumb.textContent = page.desc;
  document.title = `${page.label} · ${state.meta?.panel_name || '你好面板'}`;
  const root = document.getElementById('page');
  root.innerHTML = '<div class="page"><div class="skeleton" style="height:120px"></div><div class="skeleton" style="height:260px"></div></div>';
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
    <label class="field"><span class="label">新密码</span><input class="input" type="password" name="new" autocomplete="new-password" /><span class="hint">至少 8 位，建议字母 + 数字 + 符号</span></label>
    <label class="field"><span class="label">确认新密码</span><input class="input" type="password" name="new2" autocomplete="new-password" /></label>`;
  body.style.display = 'grid';
  body.style.gap = '14px';
  const m = modal({
    title: '修改登录密码',
    subtitle: '修改成功后，其他设备上的登录会立即失效',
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

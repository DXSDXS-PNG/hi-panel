// Hi Panel · 平台控制台前端（原生 ES Module）

const appEl = document.getElementById('app');
let state = { user: null, servers: [], timer: 0 };

const esc = (value) => String(value ?? '').replace(/[&<>"']/g, (c) => ({
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
}[c]));

function readCookie(name) {
  const prefix = name + '=';
  for (const part of document.cookie.split(';')) {
    const s = part.trim();
    if (s.startsWith(prefix)) return decodeURIComponent(s.slice(prefix.length));
  }
  return '';
}

async function api(path, { method = 'GET', body } = {}) {
  const headers = {};
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  if (method !== 'GET') {
    const csrf = readCookie('cw_csrf');
    if (csrf) headers['X-CSRF-Token'] = csrf;
  }
  let res;
  try {
    res = await fetch(path, {
      method, headers, credentials: 'same-origin',
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new Error('无法连接控制台服务');
  }
  let payload = null;
  try { payload = await res.json(); } catch { /* ignore */ }
  if (!res.ok || !payload || payload.code !== 0) {
    const err = new Error(payload?.msg || `请求失败（HTTP ${res.status}）`);
    err.status = res.status;
    throw err;
  }
  return payload.data;
}

function toast(message) {
  const el = document.createElement('div');
  el.className = 'toast';
  el.textContent = message;
  document.body.appendChild(el);
  setTimeout(() => el.remove(), 3500);
}

function timeAgo(iso) {
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return '—';
  const diff = Math.max(0, Date.now() - t) / 1000;
  if (diff < 60) return '刚刚';
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`;
  return `${Math.floor(diff / 86400)} 天前`;
}

// ---------- 启动 ----------

async function boot() {
  try {
    const [meta, me] = await Promise.all([
      api('/api/console/meta').catch(() => null),
      api('/api/console/me').catch((err) => {
        if (err.status === 401) return null;
        throw err;
      }),
    ]);
    state.meta = meta;
    if (!me) {
      renderAuth('login');
      return;
    }
    state.user = me.user;
    renderApp();
  } catch (err) {
    appEl.className = 'loading';
    appEl.innerHTML = `<div class="notice warn">控制台连接失败：${esc(err.message)}</div>`;
  }
}

// ---------- 登录 / 注册 ----------

function authArt() {
  return `<div class="auth-left">
    <div class="brand">
      <div class="mark">Hi</div>
      <div><strong>Hi Panel</strong><span>HI PANEL CONSOLE</span></div>
    </div>
    <div class="auth-hero">
      <h1>把服务器，<br>装进<em>一个网页</em></h1>
      <p>在控制台生成一条安装命令，粘贴到云厂商的网页终端执行，
         服务器就会出现在下面的列表里。</p>
      <ul class="auth-points">
        <li>只绑定服务器，不保存任何密码或私钥</li>
        <li>面板数据留在服务器本地，控制台只收心跳</li>
        <li>一台服务器对应一个可随时撤销的激活码</li>
      </ul>
    </div>
    <div class="auth-foot">自托管 · 无第三方追踪 · 控制台仅保存主机名 / 版本 / IP / 在线时间</div>
  </div>`;
}

function renderAuth(mode) {
  clearInterval(state.timer);
  appEl.className = '';
  appEl.innerHTML = `
    <div class="auth">
      ${authArt()}
      <div class="auth-right">
        <div class="auth-card">
          <h2>${mode === 'login' ? '登录控制台' : '创建控制台账号'}</h2>
          <p class="sub">${mode === 'login' ? '管理你已绑定的服务器' : '账号只用于登录控制台，与服务器无关'}</p>
          <div class="tabs">
            <button data-mode="login" class="${mode === 'login' ? 'active' : ''}">登录</button>
            <button data-mode="register" class="${mode === 'register' ? 'active' : ''}" ${state.meta?.allow_register === false ? 'disabled' : ''}>注册</button>
          </div>
          <div class="error" id="auth-error"></div>
          <form id="auth-form">
            <div class="field"><label>用户名</label>
              <input class="input" name="username" id="username" autocomplete="username" required /></div>
            <div class="field"><label>密码</label>
              <input class="input" type="password" name="password" id="password" autocomplete="${mode === 'login' ? 'current-password' : 'new-password'}" required /></div>
            ${mode === 'register' ? `<div class="field"><label>确认密码</label>
              <input class="input" type="password" id="password2" autocomplete="new-password" required /></div>` : ''}
            <button class="btn btn-primary btn-block" type="submit" id="auth-submit">
              ${mode === 'login' ? '登录' : '注册并登录'}
            </button>
          </form>
          <p class="hint">控制台账号与服务器面板账号是两套体系。<br>
             部署控制台：<code>go run ./cmd/console -listen 127.0.0.1:8899</code></p>
        </div>
      </div>
    </div>`;

  appEl.querySelectorAll('[data-mode]').forEach((b) => {
    b.addEventListener('click', () => renderAuth(b.dataset.mode));
  });
  const form = document.getElementById('auth-form');
  const errBox = document.getElementById('auth-error');
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    errBox.classList.remove('show');
    const username = document.getElementById('username').value.trim();
    const password = document.getElementById('password').value;
    if (mode === 'register' && password !== document.getElementById('password2').value) {
      errBox.textContent = '两次输入的密码不一致';
      errBox.classList.add('show');
      return;
    }
    const btn = document.getElementById('auth-submit');
    btn.disabled = true;
    btn.textContent = '请稍候…';
    try {
      const data = await api(`/api/console/${mode}`, { method: 'POST', body: { username, password } });
      state.user = data.user;
      renderApp();
    } catch (err) {
      errBox.textContent = err.message;
      errBox.classList.add('show');
      btn.disabled = false;
      btn.textContent = mode === 'login' ? '登录' : '注册并登录';
    }
  });
}

// ---------- 控制台 ----------

function renderApp() {
  clearInterval(state.timer);
  appEl.className = '';
  appEl.innerHTML = `
    <header class="header">
      <div class="header-inner">
        <div class="brand">
          <div class="mark">Hi</div>
          <div><strong>Hi Panel · 控制台</strong><span>HI PANEL CONSOLE</span></div>
        </div>
        <div class="right">
          <span class="user">${esc(state.user.username)}</span>
          <button class="logout" id="logout">退出</button>
        </div>
      </div>
    </header>
    <main class="main">
      <div class="page-head">
        <div>
          <h1>我的服务器</h1>
          <p>安装命令中的激活码 24 小时内有效、只能绑定一台服务器。</p>
        </div>
        <div class="actions">
          <button class="btn btn-ghost" id="refresh">刷新</button>
          <button class="btn btn-primary" id="add">＋ 添加服务器</button>
        </div>
      </div>
      <div class="grid grid-3" id="stats" style="margin-bottom:18px"></div>
      <div id="servers"><div class="loading-row">正在读取服务器列表…</div></div>
    </main>`;

  document.getElementById('logout').addEventListener('click', async () => {
    try { await api('/api/console/logout', { method: 'POST', body: {} }); } catch { /* ignore */ }
    state.user = null;
    renderAuth('login');
  });
  document.getElementById('refresh').addEventListener('click', () => loadServers(true));
  document.getElementById('add').addEventListener('click', createToken);
  loadServers();
  state.timer = setInterval(() => loadServers(false), 15000);
}

async function loadServers(notify = false) {
  try {
    const data = await api('/api/console/servers');
    state.servers = data.items || [];
    renderStats();
    renderServers();
    if (notify) toast('已刷新');
  } catch (err) {
    if (err.status === 401) {
      state.user = null;
      renderAuth('login');
      return;
    }
    const box = document.getElementById('servers');
    if (box) box.innerHTML = `<div class="notice warn">${esc(err.message)}</div>`;
  }
}

function renderStats() {
  const total = state.servers.length;
  const online = state.servers.filter((s) => s.online).length;
  document.getElementById('stats').innerHTML = `
    <div class="card stat"><div class="card-body">
      <div class="k">已绑定服务器</div><div class="v">${total}</div><div class="s">安装面板并激活后出现在这里</div></div></div>
    <div class="card stat"><div class="card-body">
      <div class="k">在线</div><div class="v">${online}</div><div class="s">3 分钟内收到过心跳</div></div></div>
    <div class="card stat"><div class="card-body">
      <div class="k">许可证</div><div class="v">免费版</div><div class="s">v0.1 不限制服务器数量</div></div></div>`;
}

function renderServers() {
  const box = document.getElementById('servers');
  if (!box) return;
  if (!state.servers.length) {
    box.innerHTML = `<div class="card"><div class="empty">
      <h3>还没有服务器</h3>
      <p>点击右上角「添加服务器」生成安装命令，粘贴到服务器上执行。</p>
      <p style="margin-top:12px"><button class="btn btn-primary" id="empty-add">生成安装命令</button></p>
    </div></div>`;
    document.getElementById('empty-add')?.addEventListener('click', createToken);
    return;
  }
  box.innerHTML = `<div class="grid" style="grid-template-columns:repeat(auto-fit,minmax(320px,1fr))">
    ${state.servers.map((s) => `
      <div class="card server-card">
        <div class="top">
          <div class="dot">▣</div>
          <div style="min-width:0">
            <h3>${esc(s.hostname || '未命名服务器')}</h3>
            <div class="meta">${esc((s.ips || [])[0] || '—')}${s.listen ? ' · ' + esc(s.listen) : ''}</div>
          </div>
          <span style="margin-left:auto">${s.online ? '<span class="badge green"><i></i>在线</span>' : '<span class="badge gray"><i></i>离线</span>'}</span>
        </div>
        <div class="rows">
          <div class="row"><span>系统</span><span>${esc(s.os || '—')} / ${esc(s.arch || '—')}</span></div>
          <div class="row"><span>面板版本</span><span>${esc(s.version || '—')}</span></div>
          <div class="row"><span>最后心跳</span><span>${esc(timeAgo(s.last_seen))}</span></div>
          <div class="row"><span>激活时间</span><span>${esc(new Date(s.activated_at).toLocaleString('zh-CN'))}</span></div>
        </div>
      </div>`).join('')}
  </div>`;
}

async function createToken() {
  let data;
  try {
    data = await api('/api/console/tokens', { method: 'POST', body: {} });
  } catch (err) {
    toast(err.message);
    return;
  }
  const backdrop = document.createElement('div');
  backdrop.className = 'modal-backdrop';
  backdrop.innerHTML = `
    <div class="modal">
      <h3>添加服务器</h3>
      <p class="sub">在服务器上以 root 执行下面的命令。激活码 ${esc(new Date(data.expires_at).toLocaleString('zh-CN'))} 前有效。</p>
      <pre id="cmd">${esc(data.command)}</pre>
      <div class="notice" style="margin-top:14px">命令会安装面板并绑定到当前控制台账号。不需要提供 SSH 密码。</div>
      <div class="foot">
        <button class="btn btn-ghost" id="close">关闭</button>
        <button class="btn btn-primary" id="copy">复制命令</button>
      </div>
    </div>`;
  document.body.appendChild(backdrop);
  const close = () => backdrop.remove();
  backdrop.addEventListener('click', (e) => { if (e.target === backdrop) close(); });
  document.getElementById('close').addEventListener('click', close);
  document.getElementById('copy').addEventListener('click', async () => {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(data.command);
      } else {
        const ta = document.createElement('textarea');
        ta.value = data.command;
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        ta.remove();
      }
      toast('命令已复制');
    } catch {
      toast('复制失败，请手动选中复制');
    }
  });
}

boot();

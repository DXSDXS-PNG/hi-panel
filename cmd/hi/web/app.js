import { MiniTerm } from './terminal.js';

const $ = (sel) => document.querySelector(sel);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
}[c]));

const state = {
  servers: [],
  tabs: [],
  active: null,
  selected: null,
  sftpTab: null,
  sftpPath: '/root',
};

let toastTimer = 0;

function toast(message, type = '') {
  const el = $('#toast');
  el.textContent = message;
  el.className = `toast show ${type}`;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.className = 'toast'; }, 2600);
}

async function api(url, options = {}) {
  const init = { ...options, headers: { ...(options.headers || {}) } };
  if (init.body && !(init.body instanceof FormData)) {
    init.headers['Content-Type'] = 'application/json';
  }
  const res = await fetch(url, init);
  let data = {};
  try { data = await res.json(); } catch { /* ignore */ }
  if (!res.ok || data.ok === false) {
    throw new Error(data.error || `请求失败（${res.status}）`);
  }
  return data;
}

function setStatus(text, level = '') {
  $('#status-text').textContent = text;
  $('#status-dot').className = `status-dot ${level}`;
}

function modal({ title, body, submitText = '确定', cancelText = '取消', onSubmit, danger = false }) {
  const root = $('#modal-root');
  root.innerHTML = `<div class="modal-backdrop">
    <form class="modal" id="modal-form">
      <div class="modal-head"><strong>${esc(title)}</strong><button class="modal-close" type="button" data-close>×</button></div>
      <div class="modal-body">${body}</div>
      <div class="modal-foot">
        <button class="ghost" type="button" data-close>${esc(cancelText)}</button>
        <button class="${danger ? 'primary danger' : 'primary'}" type="submit">${esc(submitText)}</button>
      </div>
    </form>
  </div>`;
  const close = () => { root.innerHTML = ''; };
  root.querySelectorAll('[data-close]').forEach((b) => b.addEventListener('click', close));
  root.querySelector('.modal-backdrop').addEventListener('mousedown', (e) => {
    if (e.target === e.currentTarget) close();
  });
  const form = $('#modal-form');
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    const button = form.querySelector('button[type="submit"]');
    button.disabled = true;
    try {
      const keep = await onSubmit(new FormData(form), close);
      if (keep !== false) close();
    } catch (err) {
      toast(err.message, 'err');
    } finally {
      button.disabled = false;
    }
  });
  const first = form.querySelector('input');
  if (first) setTimeout(() => first.focus(), 50);
}

function openAddServer() {
  modal({
    title: '添加服务器',
    submitText: '保存并连接',
    body: `
      <div class="form-field"><label>服务器名称</label><input name="name" placeholder="可选，例如 服务器47" autocomplete="off" /></div>
      <div class="form-field"><label>服务器 IP / 域名</label><input name="host" placeholder="例如 193.112.101.180" required autocomplete="off" /></div>
      <div class="form-field"><label>SSH 端口</label><input name="port" type="number" value="22" min="1" max="65535" required /></div>
      <div class="form-field"><label>SSH 账号</label><input name="user" value="root" required autocomplete="username" /></div>
      <div class="form-field"><label>SSH 密码</label><input name="password" type="password" placeholder="填写后立即连接；不填则只保存服务器信息" autocomplete="new-password" /></div>
      <p class="form-hint">密码只用于本次 SSH 连接，不会保存到本机文件。</p>`,
    onSubmit: async (fd) => {
      const server = await api('/api/servers', {
        method: 'POST',
        body: JSON.stringify({
          name: String(fd.get('name') || '').trim(),
          host: String(fd.get('host') || '').trim(),
          port: Number(fd.get('port')) || 22,
          user: String(fd.get('user') || '').trim() || 'root',
        }),
      });
      await loadServers();
      state.selected = server.server.id;
      renderServers();
      const password = String(fd.get('password') || '');
      if (password) {
        await connectServer(server.server, password);
      } else {
        toast('服务器已保存', 'ok');
      }
    },
  });
}

function openPasswordModal(server) {
  modal({
    title: `连接 ${server.name}`,
    submitText: '连接',
    body: `
      <p class="form-hint" style="margin:0 0 12px">${esc(server.user)}@${esc(server.host)}:${server.port}</p>
      <div class="form-field"><label>SSH 密码</label><input name="password" type="password" required autofocus autocomplete="new-password" /></div>
      <p class="form-hint">密码只用于本次连接，不会保存到磁盘。</p>`,
    onSubmit: async (fd) => {
      const password = String(fd.get('password') || '');
      await connectServer(server, password);
    },
  });
}

async function loadServers() {
  try {
    const data = await api('/api/servers');
    state.servers = data.servers || [];
  } catch (err) {
    toast(err.message, 'err');
  }
  renderServers();
}

function renderServers() {
  const box = $('#server-list');
  $('#server-count').textContent = String(state.servers.length);
  if (!state.servers.length) {
    box.innerHTML = '<div class="server-empty">还没有服务器。<br>点击下方「添加服务器」开始。</div>';
    return;
  }
  box.innerHTML = state.servers.map((s) => {
    const tab = state.tabs.find((t) => t.server.id === s.id);
    const on = tab && tab.status === 'connected';
    const selected = state.selected === s.id || (tab && state.active === tab.key);
    return `<div class="server-item ${selected ? 'selected' : ''}" data-id="${esc(s.id)}">
      <span class="server-dot ${on ? 'on' : ''}"></span>
      <span class="server-text">
        <span class="server-name">${esc(s.name)}</span>
        <span class="server-host">${esc(s.user)}@${esc(s.host)}:${s.port}</span>
      </span>
      <button class="server-del" type="button" data-del="${esc(s.id)}" title="删除服务器">×</button>
    </div>`;
  }).join('');
  box.querySelectorAll('.server-item').forEach((el) => {
    el.addEventListener('click', (e) => {
      if (e.target.closest('[data-del]')) return;
      const server = state.servers.find((s) => s.id === el.dataset.id);
      if (server) connectOrActivate(server);
    });
  });
  box.querySelectorAll('[data-del]').forEach((btn) => {
    btn.addEventListener('click', async (e) => {
      e.stopPropagation();
      const server = state.servers.find((s) => s.id === btn.dataset.del);
      if (!server) return;
      if (!window.confirm(`删除服务器「${server.name}」？`)) return;
      closeTabsForServer(server.id);
      try {
        await api('/api/servers/delete', { method: 'POST', body: JSON.stringify({ id: server.id }) });
        await loadServers();
        toast('服务器已删除', 'ok');
      } catch (err) {
        toast(err.message, 'err');
      }
    });
  });
}

function closeTabsForServer(serverId) {
  for (const tab of [...state.tabs]) {
    if (tab.server.id === serverId) closeTab(tab, true);
  }
}

async function connectOrActivate(server) {
  state.selected = server.id;
  renderServers();
  const tab = state.tabs.find((t) => t.server.id === server.id);
  if (tab) {
    activateTab(tab.key);
    return;
  }
  openPasswordModal(server);
}

async function connectServer(server, password) {
  setStatus(`正在连接 ${server.host}…`, 'warn');
  try {
    const data = await api('/api/connect', {
      method: 'POST',
      body: JSON.stringify({ id: server.id, password }),
    });
    createTab(server, data.session, data.fingerprint);
    toast(`连接成功 · ${server.name}`, 'ok');
  } catch (err) {
    setStatus('连接失败', 'err');
    toast(err.message, 'err');
    throw err;
  }
}

function createTab(server, sessionId, fingerprint) {
  const key = sessionId;
  const pane = document.createElement('div');
  pane.className = 'term-pane';
  pane.innerHTML = '<pre class="screen" tabindex="0" aria-label="SSH 终端"></pre><textarea class="term-input" aria-hidden="true" autocapitalize="off" autocorrect="off" spellcheck="false"></textarea>';
  $('#term-panes').appendChild(pane);
  const screen = pane.querySelector('.screen');
  const input = pane.querySelector('.term-input');
  const term = new MiniTerm(screen, input, 5000);
  const tab = {
    key, server, session: sessionId, fingerprint, pane, screen, input, term,
    ws: null, status: 'connecting', cols: 120, rows: 32, closedByUser: false,
  };
  state.tabs.push(tab);
  state.active = key;
  attachTerminal(tab);
  renderTabs();
  showActive();
  connectWS(tab);
}

function attachTerminal(tab) {
  const { screen, input } = tab;
  screen.addEventListener('click', () => input.focus());
  input.addEventListener('keydown', (e) => {
    const send = (text) => {
      if (!tab.ws || tab.ws.readyState !== WebSocket.OPEN) return;
      tab.ws.send(JSON.stringify({ type: 'input', data: text }));
    };
    if (e.ctrlKey && e.key.length === 1 && e.key.toLowerCase() !== 'v') {
      const code = e.key.toUpperCase().charCodeAt(0) - 64;
      if (code >= 0 && code <= 31) {
        e.preventDefault();
        send(String.fromCharCode(code));
        return;
      }
    }
    const map = {
      Enter: '\r', Backspace: '\x7f', Tab: '\t', Escape: '\x1b',
      ArrowUp: '\x1b[A', ArrowDown: '\x1b[B', ArrowRight: '\x1b[C', ArrowLeft: '\x1b[D',
      Home: '\x1b[H', End: '\x1b[F', Delete: '\x1b[3~', PageUp: '\x1b[5~', PageDown: '\x1b[6~',
    };
    if (map[e.key]) {
      e.preventDefault();
      send(map[e.key]);
    }
  });
  input.addEventListener('input', () => {
    if (!input.value) return;
    if (tab.ws && tab.ws.readyState === WebSocket.OPEN) {
      tab.ws.send(JSON.stringify({ type: 'input', data: input.value }));
    }
    input.value = '';
  });
  const resizeObserver = new ResizeObserver(() => sendResize(tab));
  resizeObserver.observe(screen);
  window.addEventListener('resize', () => sendResize(tab));
  tab.resizeObserver = resizeObserver;
  setTimeout(() => sendResize(tab), 30);
}

function measureChar() {
  const canvas = document.createElement('canvas');
  const ctx = canvas.getContext('2d');
  ctx.font = '13px Consolas, "Cascadia Mono", "Courier New", monospace';
  return ctx.measureText('M').width || 7.8;
}

function sendResize(tab) {
  if (!tab || !tab.screen) return;
  const rect = tab.screen.getBoundingClientRect();
  if (rect.width <= 0 || rect.height <= 0) return;
  const cw = measureChar();
  const cols = Math.max(20, Math.floor((rect.width - 24) / cw));
  const rows = Math.max(4, Math.floor((rect.height - 20) / (13 * 1.45)));
  if (cols === tab.cols && rows === tab.rows && tab.ws && tab.ws.readyState === WebSocket.OPEN) {
    return;
  }
  tab.cols = cols;
  tab.rows = rows;
  if (tab.ws && tab.ws.readyState === WebSocket.OPEN) {
    tab.ws.send(JSON.stringify({ type: 'resize', cols, rows }));
  }
}

function connectWS(tab) {
  const scheme = location.protocol === 'https:' ? 'wss' : 'ws';
  const url = `${scheme}://${location.host}/api/terminal?session=${encodeURIComponent(tab.session)}&cols=${tab.cols}&rows=${tab.rows}`;
  const ws = new WebSocket(url);
  tab.ws = ws;
  ws.binaryType = 'arraybuffer';
  ws.onopen = () => {
    tab.status = 'connecting';
  };
  ws.onmessage = (ev) => {
    if (typeof ev.data === 'string') {
      let msg;
      try { msg = JSON.parse(ev.data); } catch { return; }
      if (msg.type === 'ready') {
        tab.status = 'connected';
        tab.destroyed = false;
        setStatus(`已连接 ${tab.server.user}@${tab.server.host}`, 'on');
        sendResize(tab);
        tab.input.focus();
        renderTabs();
        renderServers();
        updateConnectedTabs();
      } else if (msg.type === 'exit') {
        tab.status = 'closed';
        tab.term.write('\r\n[连接已断开]\r\n');
        renderTabs();
        renderServers();
      } else if (msg.type === 'error') {
        tab.term.write(`\r\n[错误] ${esc(msg.message || '')}\r\n`);
        toast(msg.message || '终端连接失败', 'err');
      }
    } else {
      const text = new TextDecoder().decode(ev.data);
      tab.term.write(text);
    }
  };
  ws.onclose = () => {
    if (tab.status === 'connected') tab.status = 'closed';
    renderTabs();
    renderServers();
    updateConnectedTabs();
    if (state.active === tab.key) {
      setStatus('已断开', '');
      $('#status-server').textContent = tab.server ? `${tab.server.user}@${tab.server.host}` : '';
    }
  };
  ws.onerror = () => {
    if (tab.status !== 'closed') {
      tab.status = 'closed';
      setStatus('连接出错', 'err');
    }
  };
}

function renderTabs() {
  const box = $('#tabs');
  box.innerHTML = state.tabs.map((tab) => `<div class="tab ${tab.status === 'connected' ? 'connected' : ''} ${tab.status === 'closed' ? 'closed' : ''} ${state.active === tab.key ? 'active' : ''}" data-key="${esc(tab.key)}">
    <span class="tab-dot"></span>
    <span class="tab-name">${esc(tab.server.name || tab.server.host)}</span>
    <button class="tab-close" type="button" data-close-tab="${esc(tab.key)}" title="关闭">×</button>
  </div>`).join('');
  box.querySelectorAll('.tab').forEach((el) => {
    el.addEventListener('click', (e) => {
      if (e.target.closest('[data-close-tab]')) return;
      activateTab(el.dataset.key);
    });
  });
  box.querySelectorAll('[data-close-tab]').forEach((btn) => {
    btn.addEventListener('click', (e) => {
      e.stopPropagation();
      const tab = state.tabs.find((t) => t.key === btn.dataset.closeTab);
      if (tab) closeTab(tab);
    });
  });
  $('#sftp-btn').disabled = !currentTab() || !currentTab().session;
  updateConnectedTabs();
}

function updateConnectedTabs() {
  const tab = currentTab();
  if (tab && tab.status === 'connected') {
    $('#status-server').textContent = `${tab.server.user}@${tab.server.host}`;
  } else if (tab) {
    $('#status-server').textContent = `${tab.server.user}@${tab.server.host}`;
  } else {
    $('#status-server').textContent = '';
  }
}

function currentTab() {
  return state.tabs.find((t) => t.key === state.active);
}

function activateTab(key) {
  state.active = key;
  showActive();
  renderTabs();
  renderServers();
  const tab = currentTab();
  if (tab) {
    tab.input.focus();
    if (tab.status === 'connected') {
      setStatus(`已连接 ${tab.server.user}@${tab.server.host}`, 'on');
    } else if (tab.status === 'closed') {
      setStatus('已断开', '');
    } else {
      setStatus('连接中…', 'warn');
    }
  }
}

function showActive() {
  const active = state.active;
  $('#term-panes').querySelectorAll('.term-pane').forEach((pane) => {
    const tab = state.tabs.find((t) => t.pane === pane);
    pane.hidden = !tab || tab.key !== active;
  });
  $('#welcome').hidden = state.tabs.length > 0;
}

function closeTab(tab, skipDisconnect = false) {
  if (!tab) return;
  tab.closedByUser = true;
  try { tab.ws?.close(); } catch { /* ignore */ }
  if (tab.resizeObserver) tab.resizeObserver.disconnect();
  tab.term?.destroy();
  tab.pane.remove();
  state.tabs = state.tabs.filter((t) => t !== tab);
  if (state.active === tab.key) {
    state.active = state.tabs.length ? state.tabs[state.tabs.length - 1].key : null;
  }
  if (state.sftpTab === tab) {
    state.sftpTab = null;
    $('#sftp-panel').hidden = true;
  }
  if (!skipDisconnect) {
    api('/api/disconnect', { method: 'POST', body: JSON.stringify({ session: tab.session }) }).catch(() => {});
  }
  showActive();
  renderTabs();
  renderServers();
  const now = currentTab();
  if (!now) setStatus('未连接', '');
}

/* ---------- SFTP ---------- */
function openSftp() {
  const tab = currentTab();
  if (!tab || !tab.session) {
    toast('请先连接服务器', 'err');
    return;
  }
  if (tab.status !== 'connected') {
    toast('SSH 会话尚未连接', 'err');
    return;
  }
  state.sftpTab = tab;
  state.sftpPath = tab.server.user === 'root' ? '/root' : '/';
  $('#sftp-target').textContent = `${tab.server.user}@${tab.server.host}`;
  $('#sftp-panel').hidden = false;
  loadSftp(state.sftpPath);
}

async function loadSftp(dir) {
  const tab = state.sftpTab;
  if (!tab) return;
  try {
    const data = await api(`/api/files/list?session=${encodeURIComponent(tab.session)}&path=${encodeURIComponent(dir)}`);
    state.sftpPath = data.path;
    $('#sftp-path').value = data.path;
    state.sftpItems = data.items || [];
    renderSftp();
    $('#sftp-message').textContent = `${state.sftpItems.length} 个项目`;
  } catch (err) {
    $('#sftp-message').textContent = err.message;
    toast(err.message, 'err');
  }
}

function renderSftp() {
  const box = $('#sftp-list');
  if (!state.sftpItems.length) {
    box.innerHTML = '<div class="sftp-empty">目录为空</div>';
    return;
  }
  box.innerHTML = state.sftpItems.map((it, i) => `<div class="sftp-row ${it.dir ? 'dir' : ''}" data-i="${i}">
    <span class="sftp-ico">${it.dir ? '▸' : '·'}</span>
    <span class="sftp-name">${esc(it.name)}</span>
    <span class="sftp-meta">${it.dir ? '' : formatSize(it.size)}</span>
    ${it.dir ? '' : `<button class="sftp-act" type="button" data-download="${i}">下载</button>`}
    <button class="sftp-act" type="button" data-sftp-del="${i}" title="删除">×</button>
  </div>`).join('');
  box.querySelectorAll('.sftp-row.dir').forEach((row) => {
    row.addEventListener('dblclick', () => {
      const it = state.sftpItems[Number(row.dataset.i)];
      if (it) loadSftp(it.path);
    });
  });
  box.querySelectorAll('[data-download]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const it = state.sftpItems[Number(btn.dataset.download)];
      if (it) downloadFile(it.path);
    });
  });
  box.querySelectorAll('[data-sftp-del]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const it = state.sftpItems[Number(btn.dataset.sftpDel)];
      if (!it) return;
      if (!window.confirm(`删除 ${it.path}？`)) return;
      try {
        await api(`/api/files/delete?session=${encodeURIComponent(state.sftpTab.session)}`, {
          method: 'POST',
          body: JSON.stringify({ session: state.sftpTab.session, path: it.path }),
        });
        toast('已删除', 'ok');
        await loadSftp(state.sftpPath);
      } catch (err) {
        toast(err.message, 'err');
      }
    });
  });
}

function downloadFile(path) {
  const tab = state.sftpTab;
  if (!tab) return;
  const a = document.createElement('a');
  a.href = `/api/files/download?session=${encodeURIComponent(tab.session)}&path=${encodeURIComponent(path)}`;
  a.download = path.split('/').pop() || 'download';
  document.body.appendChild(a);
  a.click();
  a.remove();
}

function parentPath(p) {
  if (!p || p === '/') return '/';
  const i = p.lastIndexOf('/');
  return i <= 0 ? '/' : p.slice(0, i);
}

function formatSize(n) {
  n = Number(n) || 0;
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

async function uploadFiles(files) {
  const tab = state.sftpTab;
  if (!tab || !files.length) return;
  for (const file of files) {
    const fd = new FormData();
    fd.append('file', file, file.name);
    $('#sftp-message').textContent = `正在上传 ${file.name}…`;
    try {
      const res = await fetch(`/api/files/upload?session=${encodeURIComponent(tab.session)}&path=${encodeURIComponent(state.sftpPath)}`, { method: 'POST', body: fd });
      const data = await res.json();
      if (!res.ok || data.ok === false) throw new Error(data.error || '上传失败');
      toast(`上传完成：${file.name}`, 'ok');
    } catch (err) {
      toast(err.message, 'err');
    }
  }
  await loadSftp(state.sftpPath);
}

/* ---------- Events ---------- */
$('#add-server').addEventListener('click', openAddServer);
$('#welcome-add').addEventListener('click', openAddServer);
$('#quit-btn').addEventListener('click', async () => {
  if (!window.confirm('关闭远程工具？所有 SSH 连接会断开。')) return;
  try { await api('/api/quit', { method: 'POST', body: '{}' }); } catch { /* ignore */ }
  window.close();
});
$('#sftp-btn').addEventListener('click', openSftp);
$('#sftp-close').addEventListener('click', () => { $('#sftp-panel').hidden = true; state.sftpTab = null; });
$('#sftp-up').addEventListener('click', () => loadSftp(parentPath(state.sftpPath)));
$('#sftp-refresh').addEventListener('click', () => loadSftp(state.sftpPath));
$('#sftp-path').addEventListener('keydown', (e) => {
  if (e.key === 'Enter') {
    e.preventDefault();
    loadSftp($('#sftp-path').value.trim() || '/');
  }
});
$('#sftp-upload').addEventListener('click', () => $('#upload-input').click());
$('#upload-input').addEventListener('change', async (e) => {
  const files = [...e.target.files];
  e.target.value = '';
  await uploadFiles(files);
});
$('#sftp-mkdir').addEventListener('click', async () => {
  if (!state.sftpTab) return;
  const name = window.prompt('目录名称');
  if (!name) return;
  try {
    await api(`/api/files/mkdir?session=${encodeURIComponent(state.sftpTab.session)}`, {
      method: 'POST',
      body: JSON.stringify({ session: state.sftpTab.session, path: `${state.sftpPath === '/' ? '' : state.sftpPath}/${name}` }),
    });
    toast('目录已创建', 'ok');
    await loadSftp(state.sftpPath);
  } catch (err) {
    toast(err.message, 'err');
  }
});

window.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') {
    const root = $('#modal-root');
    if (root.innerHTML) root.innerHTML = '';
  }
});

loadServers();

// 你好面板 · 前端 DOM 冒烟测试
//
// 用 linkedom 在 Node 里真实执行前端模块，登录后逐页渲染，捕获 JS 运行时错误。
// linkedom 是开发期依赖，不参与面板构建与运行：
//   cd .dev/uitest
//   npm install linkedom --registry http://mirrors.huaweicloud.com/repository/npm/ --cache ../npm-cache
//
// 用法（面板需已启动）：
//   HP_PASS='面板密码' node scripts/ui-dom-test.mjs

import { readFileSync } from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { pathToFileURL, fileURLToPath } from 'node:url';

const ROOT = path.resolve(fileURLToPath(new URL('..', import.meta.url)));
const BASE = process.env.HP_BASE || 'http://127.0.0.1:8888';
const USER = process.env.HP_USER || 'admin';
const PASS = process.env.HP_PASS;
if (!PASS) {
  console.error('请用 HP_PASS 提供面板登录密码');
  process.exit(2);
}

const require = createRequire(pathToFileURL(path.join(ROOT, '.dev/uitest/package.json')));
let parseHTML;
try {
  ({ parseHTML } = require('linkedom'));
} catch {
  console.error('未安装 linkedom。请执行：\n  cd .dev/uitest && npm install linkedom --registry http://mirrors.huaweicloud.com/repository/npm/ --cache ../npm-cache');
  process.exit(2);
}

const html = readFileSync(path.join(ROOT, 'web/static/index.html'), 'utf8');
const { window, document } = parseHTML(html);

// ---------- 模拟浏览器环境 ----------
const jar = new Map();
const cookieString = () => [...jar.entries()]
  .filter(([, v]) => !v.httpOnly)
  .map(([k, v]) => `${k}=${v.value}`)
  .join('; ');
const requestCookieString = () => [...jar.entries()]
  .map(([k, v]) => `${k}=${v.value}`)
  .join('; ');
try {
  Object.defineProperty(document, 'cookie', {
    configurable: true,
    get: () => cookieString(),
    set: () => {},
  });
} catch {
  // linkedom 版本不支持重定义时忽略（CSRF 读取会失败，但能暴露问题）
}

const location = {
  protocol: 'http:', host: '127.0.0.1:8888', hostname: '127.0.0.1', port: '8888',
  origin: BASE, pathname: '/', search: '', hash: '', href: BASE + '/',
  reload() {}, assign() {}, replace() {},
};
try {
  Object.defineProperty(window, 'location', { configurable: true, value: location });
} catch {
  try { window.location = location; } catch { /* ignore */ }
}

const history = {
  state: null,
  replaceState(_s, _t, url) { if (typeof url === 'string' && url.startsWith('#')) location.hash = url; },
  pushState(_s, _t, url) { if (typeof url === 'string' && url.startsWith('#')) location.hash = url; },
  back() {}, forward() {}, go() {},
};

const realFetch = globalThis.fetch;
async function browserFetch(input, init = {}) {
  const url = new URL(typeof input === 'string' ? input : input.url, BASE);
  const headers = new Headers(init.headers || {});
  if (jar.size) headers.set('cookie', requestCookieString());
  const res = await realFetch(url, { ...init, headers, redirect: 'manual' });
  if (process.env.HP_DEBUG) {
    console.log(`  [fetch] ${init.method || 'GET'} ${url.pathname} -> ${res.status}`);
  }
  for (const raw of res.headers.getSetCookie?.() || []) {
    const parts = raw.split(';').map((s) => s.trim());
    const [pair, ...attrs] = parts;
    const idx = pair.indexOf('=');
    if (idx < 0) continue;
    const name = pair.slice(0, idx);
    const value = pair.slice(idx + 1);
    let httpOnly = false;
    let maxAge = null;
    for (const a of attrs) {
      if (/^httponly$/i.test(a)) httpOnly = true;
      const m = /^max-age=(-?\d+)/i.exec(a);
      if (m) maxAge = Number(m[1]);
    }
    if (!value || (maxAge !== null && maxAge <= 0)) jar.delete(name);
    else jar.set(name, { value, httpOnly });
  }
  return res;
}

// linkedom 的 select.value 只有 getter，浏览器里是可写的；这里补一个 setter 以贴近真实环境。
if (window.HTMLSelectElement) {
  const proto = window.HTMLSelectElement.prototype;
  const desc = Object.getOwnPropertyDescriptor(proto, 'value');
  try {
    Object.defineProperty(proto, 'value', {
      configurable: true,
      get: desc?.get || function () { return this.querySelector('option')?.value || ''; },
      set(v) {
        for (const opt of this.querySelectorAll('option')) {
          if (opt.value === String(v)) opt.setAttribute('selected', '');
          else opt.removeAttribute('selected');
        }
      },
    });
  } catch { /* ignore */ }
}

const canvasCtx = new Proxy({}, {
  get(_t, prop) {
    if (prop === 'measureText') return () => ({ width: 8 });
    if (prop === 'createLinearGradient') return () => ({ addColorStop() {} });
    if (prop === 'canvas') return null;
    if (typeof prop === 'string' && ['fillStyle', 'strokeStyle', 'font', 'textAlign', 'textBaseline', 'lineWidth', 'lineJoin'].includes(prop)) return '';
    return () => {};
  },
  set() { return true; },
});

function patchCreateElement() {
  const original = document.createElement.bind(document);
  document.createElement = (tag, ...rest) => {
    const el = original(tag, ...rest);
    if (String(tag).toLowerCase() === 'canvas') {
      el.getContext = () => canvasCtx;
      el.getBoundingClientRect = () => ({ width: 800, height: 200, top: 0, left: 0, right: 800, bottom: 200 });
    }
    return el;
  };
}
patchCreateElement();

// 解析 innerHTML 得到的 canvas 也需要 getContext
const protoCandidates = [window.HTMLCanvasElement, window.Element, window.HTMLElement].filter(Boolean);
for (const proto of protoCandidates) {
  try {
    if (!proto.prototype.getContext) proto.prototype.getContext = () => canvasCtx;
    proto.prototype.getBoundingClientRect = () => ({ width: 800, height: 200, top: 0, left: 0, right: 800, bottom: 200 });
  } catch { /* ignore */ }
}

class FakeWebSocket {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSING = 2;
  static CLOSED = 3;
  constructor(url) {
    this.url = url;
    this.readyState = FakeWebSocket.OPEN;
    this.binaryType = 'arraybuffer';
    setTimeout(() => { if (this.onopen) this.onopen(); }, 0);
  }
  send() {}
  close() {
    this.readyState = FakeWebSocket.CLOSED;
    if (this.onclose) this.onclose();
  }
}

class FakeResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}

const g = globalThis;
function setGlobal(name, value) {
  try {
    Object.defineProperty(g, name, { configurable: true, writable: true, value });
  } catch {
    try { g[name] = value; } catch { /* ignore */ }
  }
}
const globals = {
  window,
  document,
  location,
  history,
  Event: window.Event,
  CustomEvent: window.CustomEvent,
  Node: window.Node,
  Element: window.Element,
  HTMLElement: window.HTMLElement,
  HTMLFormElement: window.HTMLFormElement,
  fetch: browserFetch,
  Headers,
  FormData,
  Blob,
  TextDecoder,
  WebSocket: FakeWebSocket,
  ResizeObserver: FakeResizeObserver,
  getComputedStyle: () => ({ paddingLeft: '14px', paddingRight: '14px', paddingTop: '12px', paddingBottom: '12px' }),
  devicePixelRatio: 1,
  innerWidth: 1440,
  innerHeight: 900,
  isSecureContext: true,
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
  scrollTo: () => {},
  alert: () => {},
  requestAnimationFrame: (cb) => setTimeout(() => cb(Date.now()), 0),
  cancelAnimationFrame: (id) => clearTimeout(id),
};
for (const [name, value] of Object.entries(globals)) setGlobal(name, value);
const fakeNavigator = {
  userAgent: 'node-linkedom',
  platform: 'node',
  clipboard: { writeText: async () => {} },
};
try {
  Object.defineProperty(g, 'navigator', { configurable: true, value: fakeNavigator });
} catch {
  g.navigator.clipboard = fakeNavigator.clipboard;
}
try {
  Object.defineProperty(window, 'navigator', { configurable: true, value: fakeNavigator });
} catch {
  try { window.navigator = fakeNavigator; } catch { /* ignore */ }
}
window.location = location;
window.fetch = browserFetch;
window.setTimeout = setTimeout;
window.clearTimeout = clearTimeout;
window.setInterval = setInterval;
window.clearInterval = clearInterval;
window.requestAnimationFrame = g.requestAnimationFrame;
window.ResizeObserver = FakeResizeObserver;
window.devicePixelRatio = 1;
window.innerWidth = 1440;
window.innerHeight = 900;
window.isSecureContext = true;
window.matchMedia = g.matchMedia;
window.getComputedStyle = g.getComputedStyle;

// ---------- 执行前端 ----------
const errors = [];
process.on('uncaughtException', (err) => { errors.push('uncaught: ' + err.message); });
process.on('unhandledRejection', (err) => { errors.push('unhandled: ' + (err?.message || err)); });

function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }
async function waitFor(predicate, timeout = 6000, label = '') {
  const started = Date.now();
  while (Date.now() - started < timeout) {
    try { if (predicate()) return true; } catch { /* ignore */ }
    await sleep(80);
  }
  throw new Error('等待超时' + (label ? '：' + label : ''));
}

const results = [];
function check(name, ok, detail = '') {
  results.push({ name, ok, detail });
  console.log(`${ok ? '✅' : '❌'} ${name}${detail ? ' — ' + detail : ''}`);
}

await import(pathToFileURL(path.join(ROOT, 'web/static/assets/app.js')).href + '?v=' + Date.now());

try {
  await waitFor(() => document.querySelector('#login-form'), 5000, '登录页');
  check('登录页渲染', true, document.querySelector('.auth-card h2')?.textContent || '');

  const form = document.querySelector('#login-form');
  form.querySelector('[name=username]').value = USER;
  form.querySelector('[name=password]').value = PASS;
  form.dispatchEvent(new window.Event('submit', { bubbles: true, cancelable: true }));
  try {
    await waitFor(() => document.querySelector('.shell'), 8000, '主框架');
  } catch (err) {
    console.log('\n登录失败诊断：');
    console.log('  错误提示：', document.querySelector('#auth-error')?.textContent || '(无)');
    console.log('  页面片段：', (document.querySelector('#app')?.innerHTML || '').slice(0, 600));
    console.log('  cookie：', cookieString());
    throw err;
  }
  check('登录后进入主框架', true, document.querySelector('#topbar-title')?.textContent || '');

  const pages = [
    ['overview', '概览'], ['files', '文件'], ['sites', '网站'], ['ssl', 'SSL 证书'],
    ['appstore', '应用商店'], ['system', '进程与服务'], ['tasks', '计划任务'], ['logs', '日志'],
    ['terminal', '终端'], ['settings', '设置'],
  ];
  for (const [key, label] of pages) {
    location.hash = `#/${key}`;
    window.dispatchEvent(new window.Event('hashchange'));
    await waitFor(() => document.querySelector('#page .page'), 4000, label);
    await sleep(350);
    const body = document.querySelector('#page')?.textContent || '';
    const title = document.querySelector('#topbar-title')?.textContent || '';
    const failed = body.includes('页面加载失败');
    const hasHead = !!document.querySelector('#page .page-head h2');
    check(`页面：${label}`, !failed && hasHead && title === label,
      failed ? '渲染出错' : `title=${title}`);
    if (failed) errors.push(`页面 ${label} 渲染失败：${body.slice(0, 200)}`);
  }

  // 文件页交互：新建文件夹（走真实 POST + CSRF + 刷新）
  location.hash = '#/files';
  window.dispatchEvent(new window.Event('hashchange'));
  await waitFor(() => document.querySelector('#btn-new-dir'), 4000, '文件页');
  const folderName = 'ui-test-' + Date.now();
  document.querySelector('#btn-new-dir').dispatchEvent(new window.Event('click', { bubbles: true }));
  await waitFor(() => document.querySelector('[data-prompt-input]'), 3000, '新建文件夹弹窗');
  document.querySelector('[data-prompt-input]').value = folderName;
  const confirmBtn = [...document.querySelectorAll('.modal-foot .btn')].find((b) => b.textContent.includes('确定'));
  confirmBtn.dispatchEvent(new window.Event('click', { bubbles: true }));
  await waitFor(() => document.querySelector('#files-table')?.textContent.includes(folderName), 5000, '新建文件夹结果');
  check('新建文件夹交互', true, folderName);

  // 清理测试目录
  const cwdPath = document.querySelector('#files-path')?.textContent || '';
  const csrf = jar.get('hp_csrf')?.value || '';
  await browserFetch('/api/files/delete', {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-csrf-token': csrf },
    body: JSON.stringify({ paths: [cwdPath.replace(/[\\/]$/, '') + '/' + folderName], confirm: true }),
  });

  // 打开用户菜单 → 退出登录
  document.querySelector('#sidebar-user')?.dispatchEvent(new window.Event('click', { bubbles: true }));
  await sleep(100);
  const menuButtons = [...document.querySelectorAll('.dropdown button')];
  check('用户菜单', menuButtons.length >= 3, `${menuButtons.length} 项`);
  const logoutBtn = menuButtons.find((b) => (b.textContent || '').includes('退出登录'));
  if (logoutBtn) {
    logoutBtn.dispatchEvent(new window.Event('click', { bubbles: true }));
    await waitFor(() => document.querySelector('#login-form'), 4000, '退出后登录页');
    check('退出登录', true);
  } else {
    check('退出登录', false, '未找到退出按钮');
  }
} catch (err) {
  check('前端流程', false, err.message);
}

if (errors.length) {
  console.log('\n运行时错误：');
  for (const e of errors) console.log('  -', e);
}
const failed = results.filter((r) => !r.ok);
console.log(`\n共 ${results.length} 项，通过 ${results.length - failed.length}，失败 ${failed.length}`);
process.exit(failed.length || errors.length ? 1 : 0);

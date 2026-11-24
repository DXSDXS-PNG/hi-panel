// 前端 UI 冒烟：用 Chrome DevTools Protocol 打开页面、登录、逐页截图并收集控制台错误。
// 用法：node scripts/ui-check.mjs [baseUrl]
// 依赖：本机 Chrome 以 --remote-debugging-port=9222 启动。

import { writeFileSync, mkdirSync } from 'node:fs';

const BASE = process.argv[2] || 'http://127.0.0.1:8888';
const CDP = 'http://127.0.0.1:9222';
const OUT = new URL('../.dev/shots/', import.meta.url).pathname.replace(/^\//, '').replace(/\//g, '\\');
mkdirSync(OUT, { recursive: true });

const USER = process.env.HP_USER || 'admin';
const PASS = process.env.HP_PASS || 'HelloPanel2026!x';

const version = await (await fetch(`${CDP}/json/version`)).json();
const ws = new WebSocket(version.webSocketDebuggerUrl);
await new Promise((res, rej) => {
  ws.onopen = res;
  ws.onerror = rej;
});

let nextId = 1;
const pending = new Map();
const events = [];
const consoleErrors = [];

ws.onmessage = (ev) => {
  const msg = JSON.parse(ev.data);
  if (msg.id && pending.has(msg.id)) {
    const { resolve, reject } = pending.get(msg.id);
    pending.delete(msg.id);
    if (msg.error) reject(new Error(JSON.stringify(msg.error)));
    else resolve(msg.result);
    return;
  }
  if (msg.method === 'Runtime.exceptionThrown') {
    consoleErrors.push('EXCEPTION: ' + (msg.params.exceptionDetails?.exception?.description || msg.params.exceptionDetails?.text));
  }
  if (msg.method === 'Runtime.consoleAPICalled' && msg.params.type === 'error') {
    consoleErrors.push('CONSOLE: ' + msg.params.args.map((a) => a.value || a.description || '').join(' '));
  }
  if (msg.method === 'Log.entryAdded' && msg.params.entry.level === 'error') {
    consoleErrors.push('LOG: ' + msg.params.entry.text + ' ' + (msg.params.entry.url || ''));
  }
  events.push(msg);
};

function send(method, params = {}, sessionId) {
  const id = nextId++;
  return new Promise((resolve, reject) => {
    pending.set(id, { resolve, reject });
    ws.send(JSON.stringify({ id, method, params, sessionId }));
  });
}

function waitEvent(name, timeout = 15000) {
  return new Promise((resolve, reject) => {
    const started = Date.now();
    const timer = setInterval(() => {
      const idx = events.findIndex((e) => e.method === name);
      if (idx >= 0) {
        const [e] = events.splice(idx, 1);
        clearInterval(timer);
        resolve(e);
      } else if (Date.now() - started > timeout) {
        clearInterval(timer);
        reject(new Error('等待事件超时：' + name));
      }
    }, 50);
  });
}

const { targetId } = await send('Target.createTarget', { url: 'about:blank' });
const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true });
events.length = 0;

await send('Page.enable', {}, sessionId);
await send('Runtime.enable', {}, sessionId);
await send('Log.enable', {}, sessionId);
await send('Emulation.setDeviceMetricsOverride', {
  width: 1440, height: 900, deviceScaleFactor: 1, mobile: false,
}, sessionId);

async function evaluate(expression, awaitPromise = true) {
  const r = await send('Runtime.evaluate', { expression, awaitPromise, returnByValue: true }, sessionId);
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.text + ': ' + (r.exceptionDetails.exception?.description || ''));
  return r.result?.value;
}

async function goto(url) {
  events.length = 0;
  await send('Page.navigate', { url }, sessionId);
  await waitEvent('Page.loadEventFired').catch(() => {});
  await sleep(900);
}

async function shot(name) {
  const r = await send('Page.captureScreenshot', { format: 'png' }, sessionId);
  writeFileSync(OUT + name + '.png', Buffer.from(r.data, 'base64'));
  console.log('📸', name);
}

function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

async function waitFor(selector, timeout = 10000) {
  const started = Date.now();
  while (Date.now() - started < timeout) {
    const found = await evaluate(`!!document.querySelector(${JSON.stringify(selector)})`);
    if (found) return true;
    await sleep(150);
  }
  throw new Error('等待元素超时：' + selector);
}

console.log('打开', BASE);
await goto(BASE + '/');
await shot('01-login');

// 登录
await evaluate(`
  document.querySelector('input[name=username]').value = ${JSON.stringify(USER)};
  document.querySelector('input[name=password]').value = ${JSON.stringify(PASS)};
  document.getElementById('login-form').dispatchEvent(new Event('submit', { cancelable: true }));
`);
try {
  await waitFor('.shell', 12000);
} catch (err) {
  await shot('02-login-error');
  console.error('登录后未出现主框架，可能是密码不对或前端报错');
  throw err;
}
await sleep(1200);
await shot('02-overview');

const pages = [
  ['files', '03-files'],
  ['sites', '04-sites'],
  ['ssl', '05-ssl'],
  ['system', '06-system'],
  ['tasks', '07-tasks'],
  ['logs', '08-logs'],
  ['terminal', '09-terminal'],
  ['settings', '10-settings'],
];
for (const [key, name] of pages) {
  await evaluate(`location.hash = '#/${key}'`);
  await sleep(1100);
  await shot(name);
}

// 移动端视图
await send('Emulation.setDeviceMetricsOverride', {
  width: 390, height: 844, deviceScaleFactor: 2, mobile: true,
}, sessionId);
await evaluate(`location.hash = '#/overview'`);
await sleep(1000);
await shot('11-mobile-overview');

console.log('\n控制台错误：', consoleErrors.length ? '\n' + consoleErrors.join('\n') : '无');
ws.close();
process.exit(consoleErrors.length ? 1 : 0);

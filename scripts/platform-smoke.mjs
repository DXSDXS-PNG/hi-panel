// 平台绑定链路冒烟测试：控制台注册 → 生成激活码 → 面板配置平台 → 激活 → 心跳 → 列表可见
//
// 用法（控制台与面板都已启动）：
//   HP_PASS='面板密码' node scripts/platform-smoke.mjs
// 环境变量：
//   HP_CONSOLE   控制台地址，默认 http://127.0.0.1:8899
//   HP_PANEL     面板地址，默认 http://127.0.0.1:8888
//   HP_PASS      面板管理员密码（必填）
//   HP_USER      面板用户名，默认 admin

const CONSOLE = process.env.HP_CONSOLE || 'http://127.0.0.1:8899';
const PANEL = process.env.HP_PANEL || 'http://127.0.0.1:8888';
const PANEL_USER = process.env.HP_USER || 'admin';
const PANEL_PASS = process.env.HP_PASS;
const USER = `smoke_${Math.random().toString(36).slice(2, 8)}`;
const PASS = 'PlatformSmoke!2026';

if (!PANEL_PASS) {
  console.error('请用 HP_PASS 提供面板管理员密码');
  process.exit(2);
}

function makeClient(base) {
  const cookies = new Map();
  const setCookies = (res) => {
    for (const raw of res.headers.getSetCookie?.() || []) {
      const [pair] = raw.split(';');
      const idx = pair.indexOf('=');
      const name = pair.slice(0, idx).trim();
      const value = pair.slice(idx + 1).trim();
      if (!value || /max-age=0/i.test(raw)) cookies.delete(name);
      else cookies.set(name, value);
    }
  };
  async function request(path, { method = 'GET', body } = {}) {
    const headers = {};
    if (cookies.size) headers.cookie = [...cookies].map(([k, v]) => `${k}=${v}`).join('; ');
    const csrf = cookies.get('hp_csrf') || cookies.get('cw_csrf');
    if (csrf && method !== 'GET') headers['x-csrf-token'] = csrf;
    if (body !== undefined) headers['content-type'] = 'application/json';
    const res = await fetch(base + path, {
      method, headers, body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    setCookies(res);
    let json = null;
    try { json = await res.json(); } catch { /* ignore */ }
    return { status: res.status, json, cookies };
  }
  return { request, cookies };
}

function check(name, ok, detail = '') {
  console.log(`${ok ? '✅' : '❌'} ${name}${detail ? ' — ' + detail : ''}`);
  if (!ok) process.exitCode = 1;
}

async function main() {
  const cw = makeClient(CONSOLE);
  const hp = makeClient(PANEL);

  const reg = await cw.request('/api/console/register', {
    method: 'POST', body: { username: USER, password: PASS },
  });
  check('控制台注册', reg.status === 200, reg.json?.msg || `HTTP ${reg.status}`);
  if (reg.status !== 200) throw new Error('注册失败，无法继续');

  const tok = await cw.request('/api/console/tokens', { method: 'POST', body: {} });
  const token = tok.json?.data?.token;
  check('生成激活码', tok.status === 200 && !!token, tok.json?.data?.command?.slice(0, 80));
  if (!token) throw new Error('激活码生成失败');

  const login = await hp.request('/api/auth/login', {
    method: 'POST', body: { username: PANEL_USER, password: PANEL_PASS },
  });
  check('面板登录', login.status === 200, login.json?.msg || `HTTP ${login.status}`);
  if (login.status !== 200) throw new Error('面板登录失败');

  const save = await hp.request('/api/settings', {
    method: 'POST', body: { platform_url: CONSOLE, platform_token: token },
  });
  check('写入平台地址', save.status === 200, save.json?.msg || `HTTP ${save.status}`);
  if (save.status !== 200) throw new Error('保存平台配置失败');

  // 面板会在后台立即激活，然后每 5 分钟心跳一次；这里轮询服务器列表
  let items = [];
  for (let i = 0; i < 20; i++) {
    await new Promise((r) => setTimeout(r, 500));
    const list = await cw.request('/api/console/servers');
    items = list.json?.data?.items || [];
    if (items.length > 0) break;
  }
  check('控制台出现服务器', items.length === 1, items[0]?.hostname || `items=${items.length}`);
  if (items[0]) {
    check('服务器在线', items[0].online === true, `last_seen=${items[0].last_seen}`);
    check('上报面板版本', !!items[0].version, items[0].version);
    check('上报 IP', Array.isArray(items[0].ips) && items[0].ips.length > 0, (items[0].ips || []).join(','));
  }
}

main().catch((err) => {
  console.error('平台冒烟失败：', err.message);
  process.exit(1);
});

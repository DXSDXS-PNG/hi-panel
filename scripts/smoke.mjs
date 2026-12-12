// Hi Panel · 冒烟测试脚本（Node.js 18+，无第三方依赖）
//
// 用法：
//   node scripts/smoke.mjs
//   HP_BASE=http://127.0.0.1:8888 HP_USER=admin HP_PASS=xxx node scripts/smoke.mjs
//
// 测试内容：登录 / 改密 / 概览 / 文件管理 / 站点 / 证书 / 计划任务 / 日志 / 终端 WebSocket。

import net from 'node:net';
import tls from 'node:tls';
import crypto from 'node:crypto';

const BASE = process.env.HP_BASE || 'http://127.0.0.1:8888';
const USER = process.env.HP_USER || 'admin';
const PASS = process.env.HP_PASS || '';
const NEWPASS = process.env.HP_NEWPASS || 'HiPanel2026!x';

const cookies = new Map();
let csrf = '';
const results = [];

function log(name, ok, extra = '') {
  results.push({ name, ok, extra });
  console.log(`${ok ? '✅' : '❌'} ${name}${extra ? ' — ' + extra : ''}`);
}

function cookieHeader() {
  return [...cookies.entries()].map(([k, v]) => `${k}=${v}`).join('; ');
}

async function request(path, { method = 'GET', body, form } = {}) {
  const headers = {};
  const ch = cookieHeader();
  if (ch) headers.cookie = ch;
  if (csrf && method !== 'GET') headers['x-csrf-token'] = csrf;
  let payload;
  if (form) {
    payload = form;
  } else if (body !== undefined) {
    headers['content-type'] = 'application/json';
    payload = JSON.stringify(body);
  }
  const res = await fetch(BASE + path, { method, headers, body: payload, redirect: 'manual' });
  for (const c of res.headers.getSetCookie?.() || []) {
    const [pair] = c.split(';');
    const idx = pair.indexOf('=');
    const name = pair.slice(0, idx).trim();
    const value = pair.slice(idx + 1).trim();
    if (!value || /max-age=0/i.test(c)) cookies.delete(name);
    else cookies.set(name, value);
  }
  csrf = cookies.get('hp_csrf') || csrf;
  const text = await res.text();
  let json = null;
  try { json = text ? JSON.parse(text) : null; } catch { /* 非 JSON */ }
  return { status: res.status, json, text };
}

async function login() {
  if (!PASS) throw new Error('请通过 HP_PASS 提供登录密码');
  let r = await request('/api/auth/login', { method: 'POST', body: { username: USER, password: PASS } });
  if (r.json?.code === 1002 || r.status === 401) {
    r = await request('/api/auth/login', { method: 'POST', body: { username: USER, password: NEWPASS } });
  }
  if (r.json?.data?.must_change_pwd) {
    const change = await request('/api/auth/change-password', {
      method: 'POST',
      body: { old_password: PASS || NEWPASS, new_password: NEWPASS },
    });
    if (change.json?.code === 0) {
      log('首次登录强制改密', true);
      return;
    }
    if (change.json?.code !== 1001) {
      throw new Error('改密失败：' + (change.json?.msg || change.text));
    }
  }
  if (r.json?.code !== 0) throw new Error('登录失败：' + (r.json?.msg || r.text));
  log('管理员登录', true, USER);
}

async function main() {
  console.log(`\n目标：${BASE}\n`);
  const meta = await request('/api/meta');
  log('读取面板信息', meta.json?.code === 0, meta.json?.data?.panel_name);

  await login();

  const me = await request('/api/auth/me');
  log('会话校验', me.json?.code === 0, me.json?.data?.user?.username);

  const ov = await request('/api/system/overview');
  const snap = ov.json?.data?.snapshot;
  log('系统概览', ov.json?.code === 0 && !!snap,
    snap ? `CPU ${snap.cpu?.percent?.toFixed?.(1) ?? snap.cpu?.percent}% / 内存 ${snap.mem?.percent?.toFixed?.(1) ?? snap.mem?.percent}%` : '');

  // ---------- 文件管理 ----------
  const baseDir = process.env.HP_TEST_ROOT || (await request('/api/files?path=')).json?.data?.roots?.[0];
  const rootList = await request('/api/files?path=' + encodeURIComponent(baseDir));
  log('列出根目录', rootList.json?.code === 0, `${rootList.json?.data?.entries?.length ?? 0} 项`);

  const workDir = baseDir.replace(/[\\/]+$/, '') + '/hp-smoke-' + Date.now();
  let r = await request('/api/files/mkdir', { method: 'POST', body: { path: workDir } });
  log('创建目录', r.json?.code === 0, r.json?.msg);

  r = await request('/api/files/write', { method: 'POST', body: { path: workDir + '/hello.txt', content: 'Hi Panel smoke test\n' } });
  log('写入文件', r.json?.code === 0);

  r = await request('/api/files/read?path=' + encodeURIComponent(workDir + '/hello.txt'));
  log('读取文件', r.json?.code === 0 && r.json?.data?.content?.includes('smoke test'));

  const form = new FormData();
  form.append('path', workDir);
  form.append('file', new Blob(['upload-content-123']), 'upload.txt');
  r = await request('/api/files/upload', { method: 'POST', form });
  log('上传文件', r.json?.code === 0, r.json?.msg);

  r = await request('/api/files/rename', { method: 'POST', body: { src: workDir + '/upload.txt', dst: workDir + '/uploaded.txt' } });
  log('重命名', r.json?.code === 0);

  r = await request('/api/files/chmod', { method: 'POST', body: { path: workDir + '/uploaded.txt', mode: '640' } });
  log('修改权限', r.json?.code === 0);

  r = await request('/api/files/compress', { method: 'POST', body: { paths: [workDir + '/hello.txt'], dest: workDir + '/bundle.zip' } });
  log('压缩 zip', r.json?.code === 0, r.json?.msg);

  r = await request('/api/files/extract', { method: 'POST', body: { path: workDir + '/bundle.zip', dest: workDir + '/out' } });
  log('解压 zip', r.json?.code === 0, r.json?.msg);

  const dl = await fetch(BASE + '/api/files/download?path=' + encodeURIComponent(workDir + '/hello.txt'), {
    headers: { cookie: cookieHeader() },
  });
  const dlText = await dl.text();
  log('下载文件', dl.ok && dlText.includes('smoke test'));

  r = await request('/api/files/delete', { method: 'POST', body: { paths: [workDir], confirm: true } });
  log('删除目录', r.json?.code === 0, r.json?.msg);

  // 越权检查：访问面板数据目录应被拒绝
  const cfg = await request('/api/settings');
  r = await request('/api/files?path=' + encodeURIComponent(cfg.json?.data?.data_dir || baseDir));
  const forbiddenOk = r.status === 403 || r.json?.code === 1003;
  log('拒绝访问面板数据目录', forbiddenOk, `HTTP ${r.status}`);

  // ---------- 站点 ----------
  r = await request('/api/sites');
  const nginx = r.json?.data?.nginx;
  log('读取站点列表', r.json?.code === 0, nginx?.installed ? 'Nginx 已安装' : '未安装 Nginx（预期）');

  // ---------- 证书 ----------
  r = await request('/api/ssl');
  log('读取证书状态', r.json?.code === 0, `可用=${r.json?.data?.available}`);

  // ---------- 计划任务 ----------
  r = await request('/api/tasks');
  log('读取计划任务', r.json?.code === 0, `支持=${r.json?.data?.supported}`);

  // ---------- 日志 ----------
  r = await request('/api/logs/sources');
  log('读取日志来源', r.json?.code === 0, `${r.json?.data?.sources?.length ?? 0} 个`);

  // ---------- 审计 ----------
  r = await request('/api/audit?limit=5');
  log('读取审计日志', r.json?.code === 0, `${r.json?.data?.items?.length ?? 0} 条`);

  // ---------- 终端 WebSocket ----------
  try {
    const out = await testTerminal();
    log('终端 WebSocket', out.ok, out.note);
  } catch (err) {
    log('终端 WebSocket', false, err.message);
  }

  // ---------- 退出 ----------
  r = await request('/api/auth/logout', { method: 'POST', body: {} });
  log('退出登录', r.json?.code === 0);

  const failed = results.filter((x) => !x.ok);
  console.log(`\n共 ${results.length} 项，通过 ${results.length - failed.length}，失败 ${failed.length}`);
  if (failed.length) {
    for (const f of failed) console.log(`  失败：${f.name} ${f.extra || ''}`);
    process.exit(1);
  }
}

// 手写最小 WebSocket 客户端，验证服务端的握手、掩码与帧解析。
function testTerminal() {
  return new Promise((resolve, reject) => {
    const u = new URL(BASE);
    const secure = u.protocol === 'https:';
    const key = crypto.randomBytes(16).toString('base64');
    let handshakeDone = false;
    let buffer = Buffer.alloc(0);
    let output = '';
    const timer = setTimeout(() => {
      sock.destroy();
      reject(new Error('终端连接超时'));
    }, 8000);

    const close = (ok, note) => {
      clearTimeout(timer);
      try { sock.destroy(); } catch { /* ignore */ }
      resolve({ ok, note });
    };

    const onConnect = () => {
      sock.write(
        `GET /api/terminal/ws HTTP/1.1\r\n` +
        `Host: ${u.host}\r\n` +
        `Upgrade: websocket\r\nConnection: Upgrade\r\n` +
        `Sec-WebSocket-Key: ${key}\r\nSec-WebSocket-Version: 13\r\n` +
        `Origin: ${u.origin}\r\nCookie: ${cookieHeader()}\r\n\r\n`,
      );
    };

    const tlsOptions = {
      host: u.hostname,
      port: Number(u.port) || 443,
      rejectUnauthorized: false,
    };
    if (!net.isIP(u.hostname)) {
      tlsOptions.servername = u.hostname;
    }
    const sock = secure
      ? tls.connect(tlsOptions, onConnect)
      : net.connect(Number(u.port) || 80, u.hostname, onConnect);

    sock.on('data', (chunk) => {
      buffer = Buffer.concat([buffer, chunk]);
      if (!handshakeDone) {
        const idx = buffer.indexOf('\r\n\r\n');
        if (idx < 0) return;
        const head = buffer.slice(0, idx).toString();
        if (!/101/.test(head.split('\r\n')[0])) {
          close(false, '握手失败：' + head.split('\r\n')[0]);
          return;
        }
        handshakeDone = true;
        buffer = buffer.slice(idx + 4);
        // 输入一条命令并回车
        sendFrame(sock, 0x1, Buffer.from(JSON.stringify({ type: 'input', data: 'echo HELLO_HP_42\r\n' })));
      }
      // 解析所有完整帧
      for (;;) {
        if (buffer.length < 2) return;
        const op = buffer[0] & 0x0f;
        let len = buffer[1] & 0x7f;
        let offset = 2;
        if (len === 126) {
          if (buffer.length < 4) return;
          len = buffer.readUInt16BE(2);
          offset = 4;
        } else if (len === 127) {
          if (buffer.length < 10) return;
          len = Number(buffer.readBigUInt64BE(2));
          offset = 10;
        }
        if (buffer.length < offset + len) return;
        const payload = buffer.slice(offset, offset + len);
        buffer = buffer.slice(offset + len);
        if (op === 0x2 || op === 0x1) {
          output += payload.toString('utf8');
          if (output.includes('HELLO_HP_42')) {
            close(true, '已连通 shell 并收到回显');
            return;
          }
        } else if (op === 0x8) {
          close(false, '服务端关闭了连接：' + payload.slice(2).toString());
          return;
        }
      }
    });

    sock.on('error', (err) => close(false, err.message));
    sock.on('close', () => {
      if (!handshakeDone) close(false, '连接被关闭');
    });
  });
}

function sendFrame(sock, opcode, payload) {
  const mask = crypto.randomBytes(4);
  const masked = Buffer.from(payload);
  for (let i = 0; i < masked.length; i++) masked[i] ^= mask[i % 4];
  const len = masked.length;
  let header;
  if (len < 126) {
    header = Buffer.from([0x80 | opcode, 0x80 | len]);
  } else if (len < 65536) {
    header = Buffer.alloc(4);
    header[0] = 0x80 | opcode;
    header[1] = 0x80 | 126;
    header.writeUInt16BE(len, 2);
  } else {
    header = Buffer.alloc(10);
    header[0] = 0x80 | opcode;
    header[1] = 0x80 | 127;
    header.writeBigUInt64BE(BigInt(len), 2);
  }
  sock.write(Buffer.concat([header, mask, masked]));
}

main().catch((err) => {
  console.error('冒烟测试异常：', err);
  process.exit(1);
});

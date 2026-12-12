// 网页终端：轻量终端的控制台渲染 + WebSocket 连接本机 shell

import { api } from '../api.js';
import { esc, icon, toast, badge, dropdown, confirmDialog } from '../ui.js';

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-actions">
        <button class="btn btn-ghost" id="term-quick">${icon('terminal', 15)} 快捷命令</button>
        <button class="btn btn-ghost" id="term-reconnect">${icon('refresh', 15)} 重新连接</button>
        <button class="btn btn-ghost" id="term-clear">${icon('trash', 15)} 清屏</button>
      </div>
      <div class="term-wrap">
        <div class="term-shell">
          <div class="term-bar">
            <div class="dots"><i></i><i></i><i></i></div>
            <span id="term-title">本地终端</span>
            <div class="term-status" id="term-status">${badge('连接中…', 'amber')}</div>
          </div>
          <pre class="term-screen" id="term-screen" tabindex="0" aria-label="终端"></pre>
          <div class="term-hint">
            <span>点击终端区域开始输入</span>
            <span>Ctrl+C 中断</span>
            <span>Ctrl+D 退出</span>
            <span>移动端可外接键盘</span>
            <span class="right" id="term-size">—</span>
          </div>
        </div>
        <textarea id="term-input" aria-hidden="true" autocapitalize="off" autocorrect="off" spellcheck="false"
          style="position:absolute;left:-9999px;top:0;width:10px;height:10px;opacity:0"></textarea>
      </div>
    </div>`;

  const screen = document.getElementById('term-screen');
  const statusBox = document.getElementById('term-status');
  const title = document.getElementById('term-title');
  const sizeBox = document.getElementById('term-size');
  const hidden = document.getElementById('term-input');
  const term = new MiniTerm(screen, 500);

  let ws = null;
  let closedByUser = false;
  let ready = false;
  let cols = 0;
  let rows = 0;

  function setStatus(text, type) {
    statusBox.innerHTML = badge(text, type, type === 'green');
  }

  function computeSize() {
    const rect = screen.getBoundingClientRect();
    const style = getComputedStyle(screen);
    const padX = parseFloat(style.paddingLeft) + parseFloat(style.paddingRight);
    const padY = parseFloat(style.paddingTop) + parseFloat(style.paddingBottom);
    const cw = charWidth();
    const lh = 13 * 1.45;
    cols = Math.max(20, Math.floor((rect.width - padX) / cw));
    rows = Math.max(6, Math.floor((rect.height - padY) / lh));
    if (sizeBox) sizeBox.textContent = `${cols} × ${rows}`;
  }

  let cachedCharWidth = 0;
  function charWidth() {
    if (cachedCharWidth) return cachedCharWidth;
    const c = document.createElement('canvas').getContext('2d');
    c.font = '13px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace';
    cachedCharWidth = c.measureText('M').width || 7.8;
    return cachedCharWidth;
  }

  function sendInput(data) {
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    ws.send(JSON.stringify({ type: 'input', data }));
  }

  function sendResize() {
    computeSize();
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type: 'resize', cols, rows }));
    }
  }

  function connect() {
    closedByUser = false;
    ready = false;
    setStatus('连接中…', 'amber');
    title.textContent = '本地终端';
    const scheme = location.protocol === 'https:' ? 'wss' : 'ws';
    try {
      ws = new WebSocket(`${scheme}://${location.host}/api/terminal/ws`);
    } catch (err) {
      setStatus('连接失败', 'red');
      term.write(`\r\n无法建立连接：${err.message}\r\n`);
      return;
    }
    ws.binaryType = 'arraybuffer';
    ws.onopen = () => {
      setStatus('已连接', 'green');
      sendResize();
    };
    ws.onmessage = (ev) => {
      if (typeof ev.data === 'string') {
        let msg;
        try { msg = JSON.parse(ev.data); } catch { return; }
        if (msg.type === 'ready') {
          ready = true;
          title.textContent = `本地终端 · ${msg.shell || 'shell'} · PID ${msg.pid || ''}`;
          term.focus();
        } else if (msg.type === 'exit') {
          term.write('\r\n\r\n[连接已结束]\r\n');
          setStatus('已断开', 'gray');
        } else if (msg.type === 'error') {
          term.write(`\r\n[错误] ${msg.message}\r\n`);
          setStatus('连接失败', 'red');
        }
      } else {
        const text = new TextDecoder().decode(ev.data);
        term.write(text);
      }
    };
    ws.onclose = () => {
      ready = false;
      if (!closedByUser) setStatus('已断开', 'gray');
      ws = null;
    };
    ws.onerror = () => {
      setStatus('连接出错', 'red');
    };
  }

  function disconnect() {
    closedByUser = true;
    try { ws?.close(); } catch { /* ignore */ }
    ws = null;
  }

  // ---------- 交互 ----------
  screen.addEventListener('click', () => term.focus());
  document.getElementById('term-reconnect').addEventListener('click', () => {
    disconnect();
    term.reset();
    connect();
  });
  document.getElementById('term-clear').addEventListener('click', () => {
    term.reset();
    term.focus();
  });

  const runQuick = (cmd) => {
    if (!ws || ws.readyState !== WebSocket.OPEN) {
      toast('终端还未连接，请先重新连接', 'warn');
      return;
    }
    sendInput(cmd + '\r');
    term.focus();
  };
  const runCleanup = async (title, message, cmd) => {
    const ok = await confirmDialog({
      title,
      message,
      confirmText: '执行清理',
      danger: true,
    });
    if (ok) runQuick(cmd);
  };
  document.getElementById('term-quick').addEventListener('click', (e) => {
    dropdown(e.currentTarget, [
      { label: '磁盘占用', icon: 'disk', onClick: () => runQuick('df -h') },
      { label: '目录占用', icon: 'folder', onClick: () => runQuick('du -sh /var/log /tmp /var/cache /var/lib/docker 2>/dev/null | sort -h') },
      { label: '内存与负载', icon: 'activity', onClick: () => runQuick('free -h; uptime') },
      { label: '系统日志占用', icon: 'file-text', onClick: () => runQuick('journalctl --disk-usage') },
      { label: 'Docker 磁盘占用', icon: 'box', onClick: () => runQuick('docker system df') },
      { sep: true },
      {
        label: '清理包缓存', icon: 'trash', danger: true,
        onClick: () => runCleanup('清理包缓存', '将清理 apt / dnf / yum 的软件包缓存，不会删除已安装软件。', 'if command -v apt-get >/dev/null 2>&1; then apt-get clean; elif command -v dnf >/dev/null 2>&1; then dnf clean all; elif command -v yum >/dev/null 2>&1; then yum clean all; else echo "未找到包管理器"; fi'),
      },
      {
        label: '清理 7 天前日志', icon: 'file-text', danger: true,
        onClick: () => runCleanup('清理系统日志', '将清理 7 天前的 systemd journal 日志，不影响应用日志文件。', 'journalctl --vacuum-time=7d'),
      },
      {
        label: '清理未使用镜像', icon: 'box', danger: true,
        onClick: () => runCleanup('清理 Docker 镜像', '将删除没有被任何容器使用的 Docker 镜像，正在运行的容器不受影响。', 'docker image prune -f'),
      },
    ]);
  });

  hidden.addEventListener('input', () => {
    const v = hidden.value;
    if (v) sendInput(v);
    hidden.value = '';
  });

  hidden.addEventListener('paste', (e) => {
    const text = e.clipboardData?.getData('text');
    if (text) {
      e.preventDefault();
      sendInput(text.replace(/\r\n/g, '\r').replace(/\n/g, '\r'));
    }
  });

  hidden.addEventListener('keydown', (e) => {
    if (!ready && e.key !== 'Tab') return;
    const k = e.key;
    const ctrl = e.ctrlKey && !e.altKey && !e.metaKey;
    if (ctrl) {
      const map = {
        c: '\x03', d: '\x04', l: '\x0c', z: '\x1a', a: '\x01', e: '\x05',
        u: '\x15', k: '\x0b', w: '\x17', r: '\x12', p: '\x10', n: '\x0e',
      };
      const ch = map[k.toLowerCase()];
      if (ch) {
        e.preventDefault();
        sendInput(ch);
        if (k.toLowerCase() === 'l') term.reset();
        return;
      }
    }
    switch (k) {
      case 'Enter': e.preventDefault(); sendInput('\r'); break;
      case 'Backspace': e.preventDefault(); sendInput('\x7f'); break;
      case 'Tab': e.preventDefault(); sendInput('\t'); break;
      case 'Escape': e.preventDefault(); sendInput('\x1b'); break;
      case 'ArrowUp': e.preventDefault(); sendInput('\x1b[A'); break;
      case 'ArrowDown': e.preventDefault(); sendInput('\x1b[B'); break;
      case 'ArrowRight': e.preventDefault(); sendInput('\x1b[C'); break;
      case 'ArrowLeft': e.preventDefault(); sendInput('\x1b[D'); break;
      case 'Home': e.preventDefault(); sendInput('\x1b[H'); break;
      case 'End': e.preventDefault(); sendInput('\x1b[F'); break;
      case 'Delete': e.preventDefault(); sendInput('\x1b[3~'); break;
      case 'PageUp': e.preventDefault(); screen.scrollTop -= screen.clientHeight * 0.9; break;
      case 'PageDown': e.preventDefault(); screen.scrollTop += screen.clientHeight * 0.9; break;
      default:
        break;
    }
  });

  const onResize = () => {
    if (ready) sendResize();
  };
  window.addEventListener('resize', onResize);
  const observer = new ResizeObserver(() => { if (ready) sendResize(); });
  observer.observe(screen);

  ctx.onCleanup(() => {
    disconnect();
    term.destroy();
    window.removeEventListener('resize', onResize);
    observer.disconnect();
  });

  try {
    const info = await api.terminalInfo();
    if (!info.enabled) {
      setStatus('不可用', 'red');
      term.write('终端功能未启用。\r\n');
      return;
    }
  } catch (err) {
    toast(err.message, 'error');
  }
  computeSize();
  connect();
  setTimeout(() => term.focus(), 200);
}

// ---------- 轻量终端渲染器 ----------
// 支持常用控制序列（换行、退格、光标移动、清行/清屏、SGR 颜色忽略），
// 足以运行 ls / cat / apt 等日常命令；vim、htop 等全屏程序建议用 SSH。

class MiniTerm {
  constructor(el, maxLines = 500) {
    this.el = el;
    this.maxLines = maxLines;
    this.lines = [''];
    this.row = 0;
    this.col = 0;
    this.pending = '';
    this.frame = 0;
    this.saved = { row: 0, col: 0 };
  }

  focus() {
    const input = document.getElementById('term-input');
    if (input) input.focus({ preventScroll: true });
  }

  reset() {
    this.lines = [''];
    this.row = 0;
    this.col = 0;
    this.pending = '';
    this.render();
  }

  destroy() {
    if (this.frame) cancelAnimationFrame(this.frame);
    this.frame = 0;
    this.el.innerHTML = '';
  }

  write(text) {
    if (!text) return;
    this.pending += text;
    this.process();
    this.schedule();
  }

  line() {
    while (this.lines.length <= this.row) this.lines.push('');
    return this.lines[this.row];
  }

  putChar(ch) {
    let line = this.line();
    if (this.col > line.length) line += ' '.repeat(this.col - line.length);
    line = line.slice(0, this.col) + ch + line.slice(this.col + 1);
    this.lines[this.row] = line;
    this.col++;
  }

  newline() {
    this.row++;
    this.col = 0;
    while (this.lines.length <= this.row) this.lines.push('');
    this.trim();
  }

  trim() {
    if (this.lines.length > this.maxLines) {
      const drop = this.lines.length - this.maxLines;
      this.lines.splice(0, drop);
      this.row = Math.max(0, this.row - drop);
    }
  }

  process() {
    let i = 0;
    const s = this.pending;
    while (i < s.length) {
      const ch = s[i];
      if (ch === '\x1b') {
        const rest = s.slice(i);
        const consumed = this.escape(rest);
        if (consumed === -1) break; // 序列不完整，等待下一批数据
        i += consumed;
        continue;
      }
      i++;
      if (ch === '\r') {
        this.col = 0;
      } else if (ch === '\n') {
        this.newline();
      } else if (ch === '\b') {
        this.col = Math.max(0, this.col - 1);
      } else if (ch === '\t') {
        const target = (Math.floor(this.col / 8) + 1) * 8;
        let line = this.line();
        if (line.length < target) line += ' '.repeat(target - line.length);
        this.lines[this.row] = line;
        this.col = target;
      } else if (ch === '\x07') {
        // 响铃忽略
      } else if (ch.charCodeAt(0) >= 32 || ch === '\u00a0') {
        if (ch === '\ufe0f') continue;
        this.putChar(ch);
      }
    }
    this.pending = s.slice(i);
  }

  // 返回消耗的字符数；-1 表示不完整
  escape(s) {
    if (s.length < 2) return -1;
    const type = s[1];
    if (type === '[') {
      const re = /^\x1b\[([0-9;?]*)([@-~])/;
      const m = s.match(re);
      if (!m) return s.length > 32 ? 2 : -1;
      this.csi(m[1], m[2]);
      return m[0].length;
    }
    if (type === ']') {
      const m = s.match(/^\x1b\][^\x07\x1b]*(\x07|\x1b\\)/);
      if (m) return m[0].length;
      return s.length > 512 ? 2 : -1;
    }
    if (type === '(' || type === ')' || type === '#') return Math.min(s.length, 3);
    if (type === '7') { this.saved = { row: this.row, col: this.col }; return 2; }
    if (type === '8') { this.row = this.saved.row; this.col = this.saved.col; return 2; }
    return 2;
  }

  csi(rawParams, final) {
    const parts = rawParams.replace(/[?]/g, '').split(';').map((p) => (p === '' ? 0 : parseInt(p, 10)));
    const n = (idx, def = 1) => {
      const v = parts[idx];
      return Number.isFinite(v) && v > 0 ? v : def;
    };
    switch (final) {
      case 'A': this.row = Math.max(0, this.row - n(0)); break;
      case 'B': this.row = Math.min(this.lines.length - 1, this.row + n(0)); break;
      case 'C': this.col += n(0); break;
      case 'D': this.col = Math.max(0, this.col - n(0)); break;
      case 'E': this.row = Math.min(this.lines.length - 1, this.row + n(0)); this.col = 0; break;
      case 'F': this.row = Math.max(0, this.row - n(0)); this.col = 0; break;
      case 'G': this.col = Math.max(0, n(0) - 1); break;
      case 'H':
      case 'f':
        this.row = Math.max(0, (parts[0] || 1) - 1);
        this.col = Math.max(0, (parts[1] || 1) - 1);
        while (this.lines.length <= this.row) this.lines.push('');
        break;
      case 'd': this.row = Math.max(0, n(0) - 1); break;
      case 'J':
        if ((parts[0] || 0) === 2 || (parts[0] || 0) === 3) {
          this.lines = [''];
          this.row = 0;
          this.col = 0;
        } else if ((parts[0] || 0) === 0) {
          this.lines[this.row] = this.line().slice(0, this.col);
          this.lines = this.lines.slice(0, this.row + 1);
        } else {
          this.lines[this.row] = ' '.repeat(this.col) + this.line();
          for (let r = 0; r < this.row; r++) this.lines[r] = '';
        }
        break;
      case 'K': {
        const mode = parts[0] || 0;
        const line = this.line();
        if (mode === 2) this.lines[this.row] = '';
        else if (mode === 0) this.lines[this.row] = line.slice(0, this.col);
        else this.lines[this.row] = ' '.repeat(this.col) + line.slice(this.col);
        break;
      }
      case 'P': {
        const line = this.line();
        this.lines[this.row] = line.slice(0, this.col) + line.slice(this.col + n(0));
        break;
      }
      case 'X': {
        const line = this.line();
        const cnt = n(0);
        this.lines[this.row] = line.slice(0, this.col) + ' '.repeat(cnt) + line.slice(this.col + cnt);
        break;
      }
      case 'S':
        for (let k = 0; k < n(0); k++) { this.lines.shift(); this.row = Math.max(0, this.row - 1); }
        break;
      case 'T': {
        const cnt = n(0);
        for (let k = 0; k < cnt; k++) this.lines.splice(this.row, 0, '');
        this.trim();
        break;
      }
      case 's': this.saved = { row: this.row, col: this.col }; break;
      case 'u': this.row = this.saved.row; this.col = this.saved.col; break;
      default: break; // 'm' 颜色、'h'/'l' 模式等忽略
    }
    if (this.row >= this.lines.length) {
      while (this.lines.length <= this.row) this.lines.push('');
    }
  }

  schedule() {
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.render();
    });
  }

  render() {
    const shown = this.lines.slice(-this.maxLines);
    const rowOffset = this.lines.length - shown.length;
    const rendered = shown.map((line, idx) => {
      const realRow = idx + rowOffset;
      if (realRow !== this.row) return esc(line);
      let cursorRow = line;
      if (cursorRow.length < this.col) cursorRow += ' '.repeat(this.col - cursorRow.length);
      const before = esc(cursorRow.slice(0, this.col));
      const after = esc(cursorRow.slice(this.col));
      return `${before}<span class="cursor"></span>${after}`;
    });
    this.el.innerHTML = rendered.join('\n');
    this.el.scrollTop = this.el.scrollHeight;
  }
}

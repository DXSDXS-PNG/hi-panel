// Hi Panel · 前端基础组件与工具

const ICONS = {
  overview: '<rect x="3" y="3" width="7" height="9" rx="1.5"/><rect x="14" y="3" width="7" height="5" rx="1.5"/><rect x="14" y="12" width="7" height="9" rx="1.5"/><rect x="3" y="16" width="7" height="5" rx="1.5"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>',
  'folder-open': '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v1H3Z"/><path d="M3 10h18l-2.4 8.2a2 2 0 0 1-1.9 1.4H5.3a2 2 0 0 1-1.9-1.4Z"/>',
  'folder-plus': '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/><path d="M12 11v6M9 14h6"/>',
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a15 15 0 0 1 0 18 15 15 0 0 1 0-18Z"/>',
  shield: '<path d="M12 3 5 6v5c0 5 3.5 8 7 10 3.5-2 7-5 7-10V6Z"/><path d="m9 12 2 2 4-4"/>',
  activity: '<path d="M3 12h4l3-7 4 14 3-7h4"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  'file-text': '<path d="M14 3v5h5"/><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z"/><path d="M9 13h6M9 17h6"/>',
  file: '<path d="M14 3v5h5"/><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z"/>',
  'file-plus': '<path d="M14 3v5h5"/><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z"/><path d="M12 12v6M9 15h6"/>',
  terminal: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 9 3 3-3 3M13 15h4"/>',
  settings: '<path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3"/><path d="M1 14h6M9 8h6M17 16h6"/>',
  cpu: '<rect x="6" y="6" width="12" height="12" rx="2"/><path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4"/>',
  memory: '<rect x="3" y="7" width="18" height="10" rx="2"/><path d="M7 7V4M12 7V4M17 7V4M7 20v-3M12 20v-3M17 20v-3"/>',
  disk: '<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/>',
  wifi: '<path d="M5 12.5a11 11 0 0 1 14 0M8.5 16a6 6 0 0 1 7 0M12 19.5h.01"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  upload: '<path d="M12 16V4M7 9l5-5 5 5"/><path d="M4 16v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3"/>',
  download: '<path d="M12 4v12M7 11l5 5 5-5"/><path d="M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2"/>',
  trash: '<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5"/>',
  edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/>',
  refresh: '<path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/>',
  more: '<circle cx="12" cy="5" r="1.4"/><circle cx="12" cy="12" r="1.4"/><circle cx="12" cy="19" r="1.4"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
  x: '<path d="M18 6 6 18M6 6l12 12"/>',
  check: '<path d="m20 6-11 11-5-5"/>',
  alert: '<path d="M12 9v4M12 17h.01"/><path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z"/>',
  lock: '<rect x="4" y="10" width="16" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>',
  server: '<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/>',
  play: '<path d="M7 4v16l13-8Z"/>',
  pause: '<path d="M8 5v14M16 5v14"/>',
  power: '<path d="M12 3v8"/><path d="M6.3 6.3a8 8 0 1 0 11.4 0"/>',
  external: '<path d="M14 4h6v6M20 4l-9 9"/><path d="M18 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h5"/>',
  copy: '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h8"/>',
  back: '<path d="M19 12H5M12 19l-7-7 7-7"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="M16 17l5-5-5-5M21 12H9"/>',
  key: '<circle cx="8" cy="15" r="4"/><path d="m11 12 9-9M17 3l3 3M14 6l3 3"/>',
  archive: '<rect x="3" y="4" width="18" height="4" rx="1"/><path d="M5 8v11a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8M10 12h4"/>',
  database: '<ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5v14c0 1.7 4 3 9 3s9-1.3 9-3V5"/><path d="M3 12c0 1.7 4 3 9 3s9-1.3 9-3"/>',
  box: '<path d="m21 8-9-5-9 5v8l9 5 9-5Z"/><path d="m3 8 9 5 9-5M12 13v8"/>',
  eye: '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>',
  'eye-off': '<path d="m3 3 18 18"/><path d="M10.6 5.1A10.8 10.8 0 0 1 12 5c6.5 0 10 7 10 7a17.6 17.6 0 0 1-2.6 3.6M6.6 6.6C3.8 8.5 2 12 2 12s3.5 7 10 7a10.4 10.4 0 0 0 5.4-1.6"/><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2"/>',
  'chevron-right': '<path d="m9 6 6 6-6 6"/>',
  'chevron-left': '<path d="m15 6-6 6 6 6"/>',
  'chevron-down': '<path d="m6 9 6 6 6-6"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21c0-4 3.6-6 8-6s8 2 8 6"/>',
  save: '<path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2Z"/><path d="M7 3v6h8M7 21v-7h10v7"/>',
  code: '<path d="m8 7-5 5 5 5M16 7l5 5-5 5"/>',
  link: '<path d="M10 13a5 5 0 0 0 7 0l2-2a5 5 0 0 0-7-7l-1 1"/><path d="M14 11a5 5 0 0 0-7 0l-2 2a5 5 0 0 0 7 7l1-1"/>',
  'arrow-up-right': '<path d="M7 17 17 7M8 7h9v9"/>',
  image: '<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-5-5L5 21"/>',
  filter: '<path d="M4 5h16l-6 7v6l-4 2v-8Z"/>',
  'upload-cloud': '<path d="M16 16l-4-4-4 4M12 12v9"/><path d="M20.4 17.5A5 5 0 0 0 18 8.2 7 7 0 0 0 4 10.5a4.5 4.5 0 0 0 .5 9H8"/>',
  wrench: '<path d="M14.7 6.3a4 4 0 0 0 5 5L21 21l-2 2-9.7-9.7a4 4 0 0 1-5-5L3 3l2-2Z"/>',
  zap: '<path d="M13 2 3 14h8l-1 8 10-12h-8Z"/>',
  home: '<path d="M3 11 12 3l9 8"/><path d="M5 10v10h14V10"/>',
};

export function esc(value) {
  return String(value ?? '').replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
}

export function icon(name, size = 18, cls = '') {
  const body = ICONS[name] || ICONS.file;
  return `<svg class="${cls}" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
}

export function el(html) {
  const tpl = document.createElement('template');
  tpl.innerHTML = html.trim();
  return tpl.content.firstElementChild;
}

export function fmtBytes(bytes, digits = 1) {
  const n = Number(bytes) || 0;
  if (n < 1024) return `${n < 10 ? n.toFixed(digits) : Math.round(n)} B`;
  const units = ['KB', 'MB', 'GB', 'TB', 'PB'];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return `${v.toFixed(digits)} ${units[i]}`;
}

export function fmtRate(bytesPerSec) {
  return `${fmtBytes(bytesPerSec, 1)}/s`;
}

export function fmtNum(n, digits = 0) {
  const v = Number(n) || 0;
  return v.toLocaleString('zh-CN', { maximumFractionDigits: digits, minimumFractionDigits: digits });
}

export function fmtDate(value, withTime = true) {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return String(value);
  const pad = (x) => String(x).padStart(2, '0');
  const date = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  return withTime ? `${date} ${pad(d.getHours())}:${pad(d.getMinutes())}` : date;
}

export function timeAgo(value) {
  if (!value) return '—';
  const t = new Date(value).getTime();
  if (Number.isNaN(t)) return '—';
  const diff = Math.max(0, Date.now() - t) / 1000;
  if (diff < 60) return '刚刚';
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`;
  if (diff < 86400 * 30) return `${Math.floor(diff / 86400)} 天前`;
  return fmtDate(value, false);
}

export function fmtDuration(seconds) {
  const s = Math.max(0, Math.floor(Number(seconds) || 0));
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d} 天 ${h} 小时`;
  if (h > 0) return `${h} 小时 ${m} 分`;
  return `${m} 分钟`;
}

export function daysLeft(expireAt) {
  const t = new Date(expireAt).getTime();
  if (Number.isNaN(t)) return 0;
  return Math.max(0, Math.floor((t - Date.now()) / 86400000));
}

export function clampPct(n) {
  const v = Number(n) || 0;
  return Math.min(100, Math.max(0, v));
}

export function levelClass(pct) {
  const v = Number(pct) || 0;
  if (v >= 90) return 'danger';
  if (v >= 70) return 'warn';
  return '';
}

// ---------- Toast ----------

let toastWrap = null;

export function toast(message, type = 'success', timeout = 3600) {
  if (!toastWrap) {
    toastWrap = document.createElement('div');
    toastWrap.className = 'toast-wrap';
    document.body.appendChild(toastWrap);
  }
  const item = document.createElement('div');
  item.className = `toast ${type}`;
  const ico = { success: 'check', error: 'alert', warn: 'alert', info: 'info' }[type] || 'info';
  item.innerHTML = `${icon(ico, 18)}<div>${esc(message)}</div>`;
  toastWrap.appendChild(item);
  setTimeout(() => {
    item.style.transition = 'opacity .2s ease, transform .2s ease';
    item.style.opacity = '0';
    item.style.transform = 'translateY(6px)';
    setTimeout(() => item.remove(), 220);
  }, timeout);
}

// ---------- 弹窗 ----------

export function modal(options) {
  const {
    title = '', subtitle = '', body = '', footer = [], size = '', onClose = null, dismissible = true,
  } = options;
  const backdrop = document.createElement('div');
  backdrop.className = 'modal-backdrop';
  const wrap = document.createElement('div');
  wrap.className = `modal ${size}`;
  wrap.setAttribute('role', 'dialog');
  wrap.setAttribute('aria-modal', 'true');
  wrap.innerHTML = `
    <div class="modal-head">
      <div>
        <h3>${esc(title)}</h3>
        ${subtitle ? `<p>${esc(subtitle)}</p>` : ''}
      </div>
      <button class="btn-icon" data-close aria-label="关闭">${icon('x', 17)}</button>
    </div>
    <div class="modal-body"></div>
    <div class="modal-foot"></div>`;
  const bodyEl = wrap.querySelector('.modal-body');
  const footEl = wrap.querySelector('.modal-foot');
  if (typeof body === 'string') bodyEl.innerHTML = body;
  else if (body instanceof Node) bodyEl.appendChild(body);

  let closed = false;
  const close = (result) => {
    if (closed) return;
    closed = true;
    document.removeEventListener('keydown', onKey);
    backdrop.remove();
    if (onClose) onClose(result);
  };
  const buttons = [];
  (Array.isArray(footer) ? footer : [footer]).filter(Boolean).forEach((cfg) => {
    const btn = document.createElement('button');
    btn.className = `btn ${cfg.variant || 'btn-ghost'}`;
    btn.type = 'button';
    if (cfg.left) btn.classList.add('left');
    btn.innerHTML = cfg.icon ? `${icon(cfg.icon, 15)}<span>${esc(cfg.label)}</span>` : esc(cfg.label);
    btn.addEventListener('click', async () => {
      if (!cfg.onClick) { close(); return; }
      btn.disabled = true;
      try {
        const r = await cfg.onClick(close, wrap);
        if (r !== false && cfg.close !== false) close(r);
      } catch (err) {
        toast(err?.message || String(err), 'error');
      } finally {
        btn.disabled = false;
      }
    });
    footEl.appendChild(btn);
    buttons.push(btn);
  });

  const onKey = (e) => {
    if (e.key === 'Escape' && dismissible) close();
  };
  backdrop.addEventListener('click', (e) => {
    // 只允许通过关闭按钮、取消按钮或 Esc 退出，点击遮罩不关闭，避免误触。
    if (e.target === backdrop) e.stopPropagation();
  });
  wrap.querySelector('[data-close]').addEventListener('click', () => close());
  document.addEventListener('keydown', onKey);
  backdrop.appendChild(wrap);
  document.body.appendChild(backdrop);
  const first = wrap.querySelector('input:not([type=hidden]), textarea, select');
  if (first) setTimeout(() => first.focus(), 30);
  return { root: wrap, body: bodyEl, footer: footEl, close, buttons };
}

export function confirmDialog(options = {}) {
  const {
    title = '请确认操作', message = '', detail = '', confirmText = '确认', cancelText = '取消',
    danger = true, requireText = '',
  } = options;
  return new Promise((resolve) => {
    const body = document.createElement('div');
    body.style.display = 'grid';
    body.style.gap = '12px';
    body.innerHTML = `
      ${message ? `<div style="font-size:13.5px;line-height:1.7">${esc(message)}</div>` : ''}
      ${detail ? `<div class="notice warn">${icon('alert', 17)}<div>${esc(detail)}</div></div>` : ''}
      ${requireText ? `<label class="field"><span class="label">请输入 <code>${esc(requireText)}</code> 以继续</span><input class="input" data-confirm-input autocomplete="off" /></label>` : ''}`;
    let done = false;
    const finish = (v) => { if (!done) { done = true; resolve(v); m.close(); } };
    const m = modal({
      title, body, dismissible: true,
      footer: [
        { label: cancelText, variant: 'btn-ghost', onClick: () => finish(false) },
        {
          label: confirmText,
          variant: danger ? 'btn-danger' : 'btn-primary',
          onClick: () => {
            if (requireText) {
              const input = body.querySelector('[data-confirm-input]');
              if (!input || input.value.trim() !== requireText) {
                toast(`请输入 ${requireText} 以确认`, 'warn');
                return false;
              }
            }
            finish(true);
            return false;
          },
        },
      ],
      onClose: () => finish(false),
    });
  });
}

export function promptDialog(options = {}) {
  const { title = '', label = '', value = '', placeholder = '', confirmText = '确定', hint = '', type = 'text' } = options;
  return new Promise((resolve) => {
    let done = false;
    const finish = (v) => { if (!done) { done = true; resolve(v); m.close(); } };
    const body = `
      <label class="field"><span class="label">${esc(label)}</span>
        <input class="input" data-prompt-input type="${esc(type)}" value="${esc(value)}" placeholder="${esc(placeholder)}" autocomplete="off" />
        ${hint ? `<span class="hint">${esc(hint)}</span>` : ''}
      </label>`;
    const m = modal({
      title, body,
      footer: [
        { label: '取消', variant: 'btn-ghost', onClick: () => finish(null) },
        {
          label: confirmText, variant: 'btn-primary',
          onClick: (close) => {
            const input = m.root.querySelector('[data-prompt-input]');
            const v = input.value.trim();
            if (!v) { toast('内容不能为空', 'warn'); return false; }
            finish(v);
            return false;
          },
        },
      ],
      onClose: () => finish(null),
    });
  });
}

// ---------- 下拉菜单 ----------

export function dropdown(anchor, items) {
  const menu = document.createElement('div');
  menu.className = 'dropdown';
  items.filter(Boolean).forEach((item) => {
    if (item.sep) { menu.appendChild(el('<div class="sep"></div>')); return; }
    const btn = document.createElement('button');
    btn.type = 'button';
    if (item.danger) btn.classList.add('danger');
    btn.innerHTML = `${icon(item.icon || 'chevron-right', 15)}<span>${esc(item.label)}</span>`;
    btn.addEventListener('click', () => {
      close();
      if (item.onClick) item.onClick();
    });
    menu.appendChild(btn);
  });
  document.body.appendChild(menu);
  const rect = anchor.getBoundingClientRect();
  const mw = menu.offsetWidth;
  const mh = menu.offsetHeight;
  let left = rect.right - mw;
  let top = rect.bottom + 6;
  if (left < 8) left = 8;
  if (top + mh > window.innerHeight - 8) top = Math.max(8, rect.top - mh - 6);
  menu.style.left = `${left}px`;
  menu.style.top = `${top}px`;

  const close = () => {
    menu.remove();
    document.removeEventListener('mousedown', onDown, true);
    document.removeEventListener('keydown', onKey, true);
    window.removeEventListener('scroll', close, true);
  };
  const onDown = (e) => { if (!menu.contains(e.target) && !anchor.contains(e.target)) close(); };
  const onKey = (e) => { if (e.key === 'Escape') close(); };
  setTimeout(() => {
    document.addEventListener('mousedown', onDown, true);
    document.addEventListener('keydown', onKey, true);
    window.addEventListener('scroll', close, true);
  }, 0);
  return { close };
}

// ---------- 剪贴板 ----------

export async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
    } else {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
    }
    toast('已复制到剪贴板');
  } catch {
    toast('复制失败，请手动选中复制', 'error');
  }
}

// ---------- 图表（原生 Canvas，无第三方依赖） ----------

function setupCanvas(canvas) {
  const dpr = window.devicePixelRatio || 1;
  const rect = canvas.getBoundingClientRect();
  const w = Math.max(10, rect.width);
  const h = Math.max(10, rect.height);
  canvas.width = Math.round(w * dpr);
  canvas.height = Math.round(h * dpr);
  const ctx = canvas.getContext('2d');
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, w, h);
  return { ctx, w, h };
}

export function sparkline(canvas, values, color = '#3b82f6') {
  if (!canvas) return;
  const { ctx, w, h } = setupCanvas(canvas);
  const data = (values || []).filter((v) => Number.isFinite(Number(v))).map(Number);
  if (data.length < 2) return;
  const max = Math.max(1, ...data);
  const pad = 2;
  const step = w / (data.length - 1);
  ctx.beginPath();
  data.forEach((v, i) => {
    const x = i * step;
    const y = h - pad - (v / max) * (h - pad * 2);
    if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
  });
  ctx.strokeStyle = color;
  ctx.lineWidth = 1.6;
  ctx.lineJoin = 'round';
  ctx.stroke();
  ctx.lineTo(w, h);
  ctx.lineTo(0, h);
  ctx.closePath();
  const grad = ctx.createLinearGradient(0, 0, 0, h);
  grad.addColorStop(0, color + '33');
  grad.addColorStop(1, color + '00');
  ctx.fillStyle = grad;
  ctx.fill();
}

export function lineChart(canvas, series, options = {}) {
  if (!canvas) return;
  const { max = 100, points = [], yUnit = '%' } = options;
  const { ctx, w, h } = setupCanvas(canvas);
  const padL = 36;
  const padR = 10;
  const padT = 12;
  const padB = 22;
  const plotW = w - padL - padR;
  const plotH = h - padT - padB;
  if (plotW <= 0 || plotH <= 0) return;

  ctx.font = '11px ui-sans-serif, -apple-system, "Microsoft YaHei", sans-serif';
  ctx.fillStyle = '#94a3b8';
  ctx.strokeStyle = '#e8edf5';
  ctx.lineWidth = 1;

  const gridCount = 4;
  for (let i = 0; i <= gridCount; i++) {
    const y = padT + (plotH / gridCount) * i;
    ctx.beginPath();
    ctx.moveTo(padL, y);
    ctx.lineTo(w - padR, y);
    ctx.stroke();
    const val = max - (max / gridCount) * i;
    ctx.textAlign = 'right';
    ctx.textBaseline = 'middle';
    ctx.fillText(`${Math.round(val)}${yUnit}`, padL - 7, y);
  }

  const len = points.length;
  if (!len) {
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.fillStyle = '#94a3b8';
    ctx.fillText('正在采集数据…', w / 2, h / 2);
    return;
  }

  // x 轴时间标签
  const tickCount = Math.min(5, len);
  ctx.textAlign = 'center';
  ctx.textBaseline = 'top';
  ctx.fillStyle = '#94a3b8';
  for (let i = 0; i < tickCount; i++) {
    const idx = Math.round((len - 1) * (i / Math.max(1, tickCount - 1)));
    const t = points[idx]?.t;
    if (!t) continue;
    const d = new Date(t * 1000);
    const label = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
    const x = padL + (plotW * idx) / Math.max(1, len - 1);
    ctx.fillText(label, Math.min(w - padR - 10, Math.max(padL + 10, x)), h - padB + 7);
  }

  series.forEach((s) => {
    const vals = (s.values || []).map(Number);
    if (vals.length < 2) return;
    ctx.beginPath();
    vals.forEach((v, i) => {
      const x = padL + (plotW * i) / Math.max(1, vals.length - 1);
      const y = padT + plotH - (Math.min(max, Math.max(0, v)) / max) * plotH;
      if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = s.color;
    ctx.lineWidth = 2;
    ctx.lineJoin = 'round';
    ctx.stroke();
    if (s.fill) {
      ctx.lineTo(padL + plotW, padT + plotH);
      ctx.lineTo(padL, padT + plotH);
      ctx.closePath();
      const grad = ctx.createLinearGradient(0, padT, 0, padT + plotH);
      grad.addColorStop(0, s.color + '2e');
      grad.addColorStop(1, s.color + '00');
      ctx.fillStyle = grad;
      ctx.fill();
    }
  });
}

// ---------- 其他 ----------

export function emptyState({ iconName = 'folder', title = '暂无数据', desc = '', action = '' } = {}) {
  return `<div class="empty">
    <div class="ico">${icon(iconName, 24)}</div>
    <h4>${esc(title)}</h4>
    ${desc ? `<p>${esc(desc)}</p>` : ''}
    ${action}
  </div>`;
}

export function badge(text, type = 'gray', dot = false) {
  return `<span class="badge badge-${type}">${dot ? '<i></i>' : ''}${esc(text)}</span>`;
}

export function switchHtml(checked, attrs = '') {
  return `<label class="switch"><input type="checkbox" ${checked ? 'checked' : ''} ${attrs} /><span class="track"></span></label>`;
}

export function debounce(fn, ms = 300) {
  let timer = 0;
  return (...args) => {
    clearTimeout(timer);
    timer = setTimeout(() => fn(...args), ms);
  };
}

export function highlightText(text, keyword) {
  if (!keyword) return esc(text);
  const k = keyword.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const re = new RegExp(k, 'gi');
  let out = '';
  let last = 0;
  String(text).replace(re, (m, offset) => {
    out += esc(String(text).slice(last, offset));
    out += `<mark class="hl">${esc(m)}</mark>`;
    last = offset + m.length;
    return m;
  });
  out += esc(String(text).slice(last));
  return out;
}

export function fileIcon(name, isDir) {
  if (isDir) return 'folder';
  const ext = (name.split('.').pop() || '').toLowerCase();
  if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico', 'bmp'].includes(ext)) return 'image';
  if (['zip', 'gz', 'tgz', 'tar', 'rar', '7z', 'bz2', 'xz'].includes(ext)) return 'archive';
  if (['js', 'ts', 'jsx', 'tsx', 'vue', 'php', 'py', 'go', 'rs', 'java', 'c', 'cpp', 'h', 'css', 'scss', 'html', 'json', 'yml', 'yaml', 'sh', 'conf', 'ini', 'sql'].includes(ext)) return 'code';
  if (['log', 'txt', 'md'].includes(ext)) return 'file-text';
  return 'file';
}

export function setPressed(btn, busy, busyText = '处理中…') {
  if (!btn) return;
  if (busy) {
    btn.dataset.label = btn.innerHTML;
    btn.disabled = true;
    btn.innerHTML = `<span class="spin"></span>${esc(busyText)}`;
  } else {
    btn.disabled = false;
    if (btn.dataset.label) btn.innerHTML = btn.dataset.label;
  }
}

export function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

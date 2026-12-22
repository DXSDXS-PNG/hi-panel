// 面板在线更新入口（右下角）
import { api } from './api.js';
import { esc, icon, toast, modal } from './ui.js';

let bound = false;
let checking = false;

export function initUpdater() {
  const btn = document.getElementById('panel-update-fab');
  if (!btn || bound) return;
  bound = true;
  btn.addEventListener('click', () => openUpdate());
  // 静默检查一次，有更新时高亮右下角按钮。
  setTimeout(() => silentCheck(btn), 1200);
}

async function silentCheck(btn) {
  try {
    const res = await api.checkUpdate();
    if (res.update_available) {
      btn.innerHTML = `${icon('download', 15)} 发现新版本 ${esc(res.version)}`;
      btn.classList.add('has-update');
    }
  } catch {
    // 检查失败不打扰用户，点击按钮时再显示错误。
  }
}

function updateButton(btn) {
  const el = document.getElementById('panel-update-fab');
  if (el) el.innerHTML = `${icon('refresh', 15)} 检查更新`;
  btn?.classList.remove('has-update');
}

async function openUpdate() {
  const btn = document.getElementById('panel-update-fab');
  if (checking) return;
  checking = true;
  updateButton(btn);
  let res;
  try {
    res = await api.checkUpdate();
  } catch (err) {
    checking = false;
    toast(err.message, 'error');
    return;
  }
  checking = false;
  const body = document.createElement('div');
  body.innerHTML = `
    <div class="update-summary">
      <div><span>当前版本</span><strong>${esc(res.current_version || '—')}</strong></div>
      <div><span>最新版本</span><strong>${esc(res.version || '—')}</strong></div>
      <div><span>更新时间</span><strong>${esc(formatTime(res.published_at))}</strong></div>
    </div>
    ${res.update_available
      ? `<div class="notice" style="margin-top:14px">${icon('download', 18)}<div>发现新版本，升级时面板会自动替换程序并重启。</div></div>
         <pre class="log-view" style="max-height:240px;white-space:pre-wrap">${esc(res.notes || '暂无更新说明')}</pre>`
      : `<div class="notice" style="margin-top:14px">${icon('check', 18)}<div>当前已经是最新版本。</div></div>`}`;
  const footer = [{ label: '关闭', variant: 'btn-ghost' }];
  if (res.update_available) {
    footer.push({
      label: '立即升级', variant: 'btn-primary', icon: 'download',
      onClick: async (close) => {
        try {
          await api.applyUpdate();
          close();
          openUpdateProgress();
          return false;
        } catch (err) {
          toast(err.message, 'error');
          return false;
        }
      },
    });
  }
  modal({ title: '在线更新', subtitle: 'Hi Panel · 检查更新', size: 'wide', body, footer });
}

function formatTime(value) {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleString();
}

function openUpdateProgress() {
  const body = document.createElement('div');
  body.innerHTML = `<pre class="log-view" id="update-progress-log" style="max-height:300px">正在准备升级…</pre>`;
  const m = modal({
    title: '正在升级',
    subtitle: '请不要关闭页面，升级完成后面板会自动重启',
    size: 'wide',
    body,
    footer: [{ label: '关闭提示', variant: 'btn-ghost' }],
  });
  const log = body.querySelector('#update-progress-log');
  const started = Date.now();
  const tick = async () => {
    let st = null;
    try {
      const res = await api.updateStatus();
      st = res.status || {};
    } catch {
      log.textContent = '面板正在重启，正在重新连接…';
    }
    if (st) {
      const lines = [];
      if (st.target_version) lines.push(`目标版本：${st.target_version}`);
      if (st.message) lines.push(st.message);
      lines.push(`状态：${stateLabel(st.state)}`);
      log.textContent = lines.join('\n');
      if (st.state === 'success') {
        setTimeout(() => location.reload(), 1500);
        return;
      }
      if (st.state === 'failed') {
        log.textContent += '\n升级失败，请查看系统日志或重新执行安装脚本。';
        return;
      }
    }
    if (Date.now() - started > 10 * 60 * 1000) {
      log.textContent += '\n等待超时，请检查 hello-panel 服务状态。';
      return;
    }
    setTimeout(tick, 2000);
  };
  tick();
  // 页面关闭时停止轮询（通过 modal 元素移除判断）
  const timer = setInterval(() => {
    if (!document.body.contains(body)) clearInterval(timer);
  }, 5000);
}

function stateLabel(state) {
  switch (state) {
    case 'downloading': return '正在下载';
    case 'restarting': return '正在替换并重启';
    case 'success': return '升级完成';
    case 'failed': return '升级失败';
    default: return '等待中';
  }
}

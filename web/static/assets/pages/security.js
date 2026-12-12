// 安全中心：访问控制概览与登录/操作审计

import { api } from '../api.js';
import {
  esc, icon, toast, badge, emptyState, fmtDate, confirmDialog,
} from '../ui.js';

const ACTION_LABELS = {
  login: '登录',
  login_2fa: '两步验证',
  setup: '初始化',
  logout: '退出登录',
  change_password: '修改密码',
  '2fa_enable': '启用两步验证',
  '2fa_disable': '关闭两步验证',
  '2fa_recovery_regenerate': '重置恢复码',
  security_settings: '访问控制',
  session_revoke: '下线会话',
};

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-actions">
        <button class="btn btn-ghost" id="sec-refresh">${icon('refresh', 15)} 刷新</button>
      </div>
      <div id="sec-notice"></div>
      <div class="card">
        <div class="card-head"><div><h3>访问控制</h3></div><button class="btn btn-ghost btn-sm" id="sec-settings">${icon('settings', 14)} 设置</button></div>
        <div class="card-body"><dl class="kv" id="sec-access"></dl></div>
      </div>
      <div class="card">
        <div class="card-head"><div><h3>文件完整性</h3></div><div class="actions"><button class="btn btn-ghost btn-sm" id="sec-pause">暂停 30 分钟</button><button class="btn btn-ghost btn-sm" id="sec-rescan">${icon('refresh', 14)} 立即扫描</button></div></div>
        <div class="card-body" id="sec-fim"></div>
      </div>
      <div class="card">
        <div class="card-head"><div><h3>安全事件</h3></div></div>
        <div id="sec-events"></div>
      </div>
      <div class="card">
        <div class="card-head"><div><h3>登录与操作审计</h3></div></div>
        <div id="sec-audit"></div>
      </div>
    </div>`;

  let fimStatus = {};
  document.getElementById('sec-refresh').addEventListener('click', () => load(true));
  document.getElementById('sec-settings').addEventListener('click', () => ctx.navigate('settings'));
  document.getElementById('sec-pause').addEventListener('click', async () => {
    const paused = fimStatus.paused_until && new Date(fimStatus.paused_until).getTime() > Date.now();
    try {
      const res = await api.securityPause(paused ? { resume: true } : { minutes: 30 });
      renderFIM(res.status || {});
      toast(paused ? '文件监控已恢复' : '文件监控已暂停 30 分钟');
      await load();
    } catch (err) {
      toast(err.message, 'error');
    }
  });
  document.getElementById('sec-rescan').addEventListener('click', async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      const res = await api.securityRescan();
      renderFIM(res.status);
      toast('文件完整性扫描完成');
      await load();
    } catch (err) {
      toast(err.message, 'error');
    } finally {
      btn.disabled = false;
    }
  });

  async function load(notify = false) {
    try {
      const [security, audit, secNews] = await Promise.all([
        api.security(), api.audit(120), api.securityEvents(100),
      ]);
      renderAccess(security);
      renderFIM(secNews.status || {});
      renderEvents(secNews.events || []);
      renderAudit(audit.items || []);
      if (notify) toast('已刷新');
    } catch (err) {
      document.getElementById('sec-notice').innerHTML = `<div class="notice danger">${icon('alert', 18)}<div>${esc(err.message)}</div></div>`;
    }
  }

  function renderAccess(sec) {
    const ips = sec.allowed_ips || [];
    document.getElementById('sec-access').innerHTML = [
      ['当前 IP', sec.current_ip || '—'],
      ['IP 白名单', ips.length ? ips.join('、') : '未限制'],
      ['安全入口', sec.security_path ? '已启用' : '未启用'],
    ].map(([k, v]) => `<dt>${esc(k)}</dt><dd class="mono">${esc(v)}</dd>`).join('');
  }

  function renderFIM(status) {
    fimStatus = status || {};
    const hasScan = status.last_scan && !String(status.last_scan).startsWith('0001-');
    const paused = status.paused_until && new Date(status.paused_until).getTime() > Date.now();
    const pauseBtn = document.getElementById('sec-pause');
    if (pauseBtn) pauseBtn.textContent = paused ? '恢复监控' : '暂停 30 分钟';
    document.getElementById('sec-fim').innerHTML = `
      <dl class="kv">
        <dt>扫描状态</dt><dd>${paused ? `已暂停至 ${esc(fmtDate(status.paused_until))}` : (hasScan ? '已扫描' : '等待首次扫描')}</dd>
        <dt>基线文件</dt><dd>${status.files || 0} 个</dd>
        <dt>最近变更</dt><dd>${status.changes || 0} 个</dd>
        <dt>白名单</dt><dd>${status.whitelist || 0} 项</dd>
        <dt>最近扫描</dt><dd>${hasScan ? esc(fmtDate(status.last_scan)) : '—'}</dd>
      </dl>`;
  }

  function renderEvents(items) {
    const box = document.getElementById('sec-events');
    if (!items.length) {
      box.innerHTML = emptyState({ iconName: 'shield', title: '暂无安全事件' });
      return;
    }
    const sev = { critical: ['严重', 'red'], warning: ['警告', 'amber'], info: ['提示', 'gray'] };
    const kind = { login: '登录', file: '文件', system: '系统' };
    box.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>时间</th><th>级别</th><th>事件</th><th class="hide-sm">对象</th></tr></thead>
      <tbody>${items.slice(0, 60).map((ev) => {
        const [label, color] = sev[ev.severity] || sev.info;
        const canAct = ev.kind === 'file' && ev.path && !String(ev.title || '').includes('删除');
        return `<tr>
          <td class="tiny mono">${esc(fmtDate(ev.time))}</td>
          <td>${badge(label, color)}</td>
          <td><div>${esc(ev.title)}</div><div class="tiny muted">${esc(ev.detail || '')}</div></td>
          <td class="hide-sm tiny muted">${esc(kind[ev.kind] || ev.kind || '')}${ev.site ? ` · ${esc(ev.site)}` : ''}${ev.ip ? ` · <span class="mono">${esc(ev.ip)}</span>` : ''}
            ${canAct ? `<div class="actions" style="margin-top:6px"><button class="btn btn-ghost btn-sm" data-fim-whitelist="${esc(ev.path)}">加白</button><button class="btn btn-ghost btn-sm" data-fim-quarantine="${esc(ev.path)}">隔离</button></div>` : ''}
          </td>
        </tr>`;
      }).join('')}</tbody>
    </table></div>`;
    box.querySelectorAll('[data-fim-whitelist]').forEach((b) => b.addEventListener('click', async () => {
      try {
        await api.securityWhitelist(b.dataset.fimWhitelist);
        toast('已加入白名单');
        await load();
      } catch (err) {
        toast(err.message, 'error');
      }
    }));
    box.querySelectorAll('[data-fim-quarantine]').forEach((b) => b.addEventListener('click', async () => {
      const ok = await confirmDialog({
        title: '隔离文件',
        message: `确认把 ${b.dataset.fimQuarantine} 移动到隔离目录？`,
        confirmText: '隔离',
      });
      if (!ok) return;
      try {
        await api.securityQuarantine(b.dataset.fimQuarantine);
        toast('文件已隔离');
        await load();
      } catch (err) {
        toast(err.message, 'error');
      }
    }));
  }

  function renderAudit(items) {
    const box = document.getElementById('sec-audit');
    const rows = items.filter((it) => ACTION_LABELS[it.action]).slice(0, 30);
    if (!rows.length) {
      box.innerHTML = emptyState({ iconName: 'shield', title: '暂无安全审计记录' });
      return;
    }
    box.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>时间</th><th>操作</th><th class="hide-sm">账号 / IP</th><th>结果</th></tr></thead>
      <tbody>${rows.map((it) => `<tr>
        <td class="tiny mono">${esc(fmtDate(it.time))}</td>
        <td>${esc(ACTION_LABELS[it.action] || it.action)}</td>
        <td class="hide-sm tiny muted">${esc(it.user || '—')} · <span class="mono">${esc(it.ip || '—')}</span></td>
        <td>${it.ok ? badge('成功', 'green') : badge('失败', 'red')}${it.msg ? `<div class="tiny muted">${esc(it.msg)}</div>` : ''}</td>
      </tr>`).join('')}</tbody>
    </table></div>`;
  }

  await load();
}

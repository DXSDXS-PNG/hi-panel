// 安全中心：访问控制概览与登录/操作审计

import { api } from '../api.js';
import {
  esc, icon, toast, badge, emptyState, fmtDate, fmtBytes, confirmDialog, modal,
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
  security_fim_rescan: '文件扫描',
  security_fim_whitelist: 'FIM 白名单',
  security_fim_quarantine: '隔离文件',
  security_fim_pause: '文件监控',
};

let auditRows = [];
let auditPage = 1;
const AUDIT_PAGE_SIZE = 10;
let sitesData = [];
let backupsData = [];
let eventItems = [];
let eventFilter = 'all';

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
        <div class="card-head">
          <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">
            <h3>站点备份</h3>
            <label class="checkbox"><input type="checkbox" id="backup-enabled" checked /> 自动备份</label>
            <span class="tiny muted">每天</span>
            <input class="input" type="time" id="backup-time" style="width:120px;height:30px" />
            <button class="btn btn-ghost btn-sm" id="backup-time-save">保存</button>
          </div>
          <button class="btn btn-primary btn-sm" id="backup-create">${icon('download', 14)} 立即备份</button>
        </div>
        <div id="backup-table"></div>
      </div>
      <div class="card">
        <div class="card-head"><div><h3>文件完整性</h3></div><div class="card-actions"><button class="btn btn-ghost btn-sm" id="sec-pause">暂停 30 分钟</button><button class="btn btn-ghost btn-sm" id="sec-rescan">${icon('refresh', 14)} 立即扫描</button></div></div>
        <div class="card-body" id="sec-fim"></div>
      </div>
      <div class="card">
        <div class="card-head">
          <div><h3>安全事件</h3></div>
          <div class="card-actions">
            <select class="select" id="sec-event-filter" style="width:120px;height:32px">
              <option value="all">全部等级</option>
              <option value="info">提示</option>
              <option value="warning">警告</option>
              <option value="critical">高危</option>
            </select>
          </div>
        </div>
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
  document.getElementById('backup-create').addEventListener('click', openBackupModal);
  document.getElementById('backup-time-save').addEventListener('click', async () => {
    try {
      const res = await api.saveBackupTime(
        document.getElementById('backup-time').value,
        document.getElementById('backup-enabled').checked,
      );
      document.getElementById('backup-time').value = res.time;
      document.getElementById('backup-enabled').checked = res.enabled;
      toast(res.enabled ? `每天 ${res.time} 自动备份` : '自动备份已关闭');
    } catch (err) {
      toast(err.message, 'error');
    }
  });
  document.getElementById('sec-event-filter').addEventListener('change', (e) => {
    eventFilter = e.target.value;
    renderEvents(eventItems);
  });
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
      const [security, audit, secNews, siteRes, backupRes] = await Promise.all([
        api.security(), api.audit(120), api.securityEvents(100), api.sites(), api.backups(),
      ]);
      sitesData = siteRes.sites || [];
      backupsData = backupRes.backups || [];
      document.getElementById('backup-time').value = backupRes.time || '03:45';
      document.getElementById('backup-enabled').checked = backupRes.enabled !== false;
      renderAccess(security);
      renderBackups();
      renderFIM(secNews.status || {});
      eventItems = secNews.events || [];
      renderEvents(eventItems);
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

  function renderBackups() {
    const box = document.getElementById('backup-table');
    if (!backupsData.length) {
      box.innerHTML = emptyState({ iconName: 'download', title: '还没有站点备份' });
      return;
    }
    box.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>站点</th><th>时间</th><th>大小</th><th>内容</th><th>操作</th></tr></thead>
      <tbody>${backupsData.map((b) => `<tr>
        <td><strong>${esc(b.domain)}</strong><div class="tiny muted">${esc(b.kind === 'manual' ? '手动' : b.kind === 'pre-restore' ? '恢复前快照' : '自动')}</div></td>
        <td class="tiny mono">${esc(fmtDate(b.created_at))}</td>
        <td class="tiny">${esc(fmtBytes(b.size || 0))}</td>
        <td class="tiny muted">${b.include_files ? '文件' : ''}${b.include_files && b.include_db ? ' + ' : ''}${b.include_db ? '数据库' : ''}</td>
        <td><div class="actions">
          <button class="btn btn-ghost btn-sm" data-backup-restore="${esc(b.id)}">恢复</button>
          <button class="btn-icon danger" data-backup-delete="${esc(b.id)}" title="删除">${icon('trash', 15)}</button>
        </div></td>
      </tr>`).join('')}</tbody>
    </table></div>`;
    box.querySelectorAll('[data-backup-restore]').forEach((btn) => btn.addEventListener('click', async () => {
      const b = backupsData.find((x) => x.id === btn.dataset.backupRestore);
      if (!b) return;
      const ok = await confirmDialog({
        title: '恢复站点备份',
        message: `将覆盖 ${b.domain} 当前文件${b.include_db ? '和数据库' : ''}，恢复前会自动创建快照。`,
        requireText: b.domain,
        confirmText: '恢复',
      });
      if (!ok) return;
      try {
        await api.restoreBackup(b.id, b.domain);
        toast('恢复完成');
        await load();
      } catch (err) {
        toast(err.message, 'error');
      }
    }));
    box.querySelectorAll('[data-backup-delete]').forEach((btn) => btn.addEventListener('click', async () => {
      const b = backupsData.find((x) => x.id === btn.dataset.backupDelete);
      if (!b) return;
      const ok = await confirmDialog({ title: '删除备份', message: `确认删除 ${b.domain} 的这份备份？`, confirmText: '删除' });
      if (!ok) return;
      try {
        await api.deleteBackup(b.id);
        toast('备份已删除');
        await load();
      } catch (err) {
        toast(err.message, 'error');
      }
    }));
  }

  function openBackupModal() {
    if (!sitesData.length) {
      toast('还没有站点', 'warn');
      return;
    }
    const body = document.createElement('div');
    body.innerHTML = `<div class="grid" style="gap:8px" id="backup-rows">
      ${sitesData.map((s, i) => {
        const hasDB = !!(s.db_container && s.db_name);
        return `<div class="backup-row" data-row="${i}">
          <label class="checkbox"><input type="checkbox" data-backup-site="${esc(s.domain)}" checked /> ${esc(s.domain)}</label>
          <label class="checkbox"><input type="checkbox" data-backup-files="${esc(s.domain)}" checked /> 文件</label>
          <label class="checkbox"><input type="checkbox" data-backup-db="${esc(s.domain)}" ${hasDB ? 'checked' : 'disabled'} /> 数据库</label>
        </div>`;
      }).join('')}
    </div>
    <div class="pager" id="backup-pager" style="border:0;padding:6px 0 0"></div>
    <div class="tiny muted">每个站点最多保留最近两份备份。</div>`;
    const rows = [...body.querySelectorAll('.backup-row')];
    const perPage = 5;
    let page = 1;
    const renderPage = () => {
      const total = Math.max(1, Math.ceil(rows.length / perPage));
      page = Math.min(Math.max(1, page), total);
      rows.forEach((row, i) => {
        row.hidden = i < (page - 1) * perPage || i >= page * perPage;
      });
      const pager = body.querySelector('#backup-pager');
      pager.innerHTML = total > 1
        ? `<button class="btn btn-ghost btn-sm" data-backup-prev ${page <= 1 ? 'disabled' : ''}>上一页</button><span>第 ${page} / ${total} 页</span><button class="btn btn-ghost btn-sm" data-backup-next ${page >= total ? 'disabled' : ''}>下一页</button>`
        : '';
      pager.querySelector('[data-backup-prev]')?.addEventListener('click', () => { page--; renderPage(); });
      pager.querySelector('[data-backup-next]')?.addEventListener('click', () => { page++; renderPage(); });
    };
    renderPage();
    const m = modal({
      title: '创建站点备份',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '开始备份', variant: 'btn-primary',
          onClick: async () => {
            const sites = [...body.querySelectorAll('[data-backup-site]:checked')].map((x) => {
              const domain = x.dataset.backupSite;
              const files = [...body.querySelectorAll('[data-backup-files]')].find((el) => el.dataset.backupFiles === domain);
              const db = [...body.querySelectorAll('[data-backup-db]')].find((el) => el.dataset.backupDb === domain);
              return {
                domain,
                include_files: files?.checked ?? false,
                include_db: db?.checked ?? false,
              };
            });
            if (!sites.length) {
              toast('请选择站点', 'warn');
              return false;
            }
            try {
              await api.createBackup({ sites });
              toast('备份完成');
              m.close();
              await load();
            } catch (err) {
              toast(err.message, 'error');
            }
            return false;
          },
        },
      ],
    });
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
    const filtered = eventFilter === 'all' ? items : items.filter((ev) => ev.severity === eventFilter);
    if (!filtered.length) {
      box.innerHTML = emptyState({ iconName: 'shield', title: eventFilter === 'all' ? '暂无安全事件' : '没有符合条件的事件' });
      return;
    }
    const sev = { critical: ['高危', 'red'], warning: ['警告', 'amber'], info: ['提示', 'gray'] };
    const kind = { login: '登录', file: '文件', system: '系统' };
    box.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>时间</th><th>等级</th><th>事件</th><th class="hide-sm">对象 / 处置</th></tr></thead>
      <tbody>${filtered.slice(0, 60).map((ev) => {
        const [label, color] = sev[ev.severity] || sev.info;
        const canAct = ev.kind === 'file' && ev.path && !String(ev.title || '').includes('删除');
        const source = ev.kind === 'login'
          ? `登录${ev.ip ? ` · ${ev.ip}` : ''}`
          : ev.kind === 'file'
            ? `文件 · ${ev.ip ? `来源 IP ${ev.ip}` : '来源 IP 未知'}${ev.site && ev.site !== 'system' ? ` · ${ev.site}` : ''}`
            : `系统${ev.site && ev.site !== 'system' ? ` · ${ev.site}` : ''}`;
        const aiAction = ev.handled
          ? badge('已处理', 'green')
          : ev.analyzed
            ? `<button class="btn btn-primary btn-sm" data-event-handle="${esc(ev.id)}">处理该事件</button>`
            : `<button class="btn btn-ghost btn-sm" data-event-ai="${esc(ev.id)}">AI 分析</button>`;
        return `<tr>
          <td class="tiny mono">${esc(fmtDate(ev.time))}</td>
          <td>${badge(label, color)}</td>
          <td>
            <div>${esc(ev.title)}</div>
            <div class="tiny muted">${esc(ev.detail || '')}</div>
            ${ev.analysis ? `<div class="tiny" style="margin-top:6px;white-space:pre-line;color:var(--text-2)">${esc(ev.analysis)}</div>` : ''}
          </td>
          <td class="hide-sm tiny muted">${esc(source)}
            <div class="actions" style="margin-top:6px;justify-content:flex-start;flex-wrap:wrap">
              ${aiAction}
              ${canAct ? `<button class="btn btn-ghost btn-sm" data-fim-whitelist="${esc(ev.path)}">加白</button><button class="btn btn-ghost btn-sm" data-fim-quarantine="${esc(ev.path)}">隔离</button>` : ''}
            </div>
          </td>
        </tr>`;
      }).join('')}</tbody>
    </table></div>`;

    box.querySelectorAll('[data-event-ai]').forEach((b) => b.addEventListener('click', async () => {
      b.disabled = true;
      b.textContent = '分析中…';
      try {
        await api.analyzeSecurityEvent(b.dataset.eventAi);
        toast('AI 分析完成');
        await load();
      } catch (err) {
        toast(err.message, 'error');
        b.disabled = false;
        b.textContent = 'AI 分析';
      }
    }));
    box.querySelectorAll('[data-event-handle]').forEach((b) => b.addEventListener('click', async () => {
      const ev = filtered.find((x) => x.id === b.dataset.eventHandle);
      if (!ev) return;
      const body = document.createElement('div');
      body.innerHTML = `<div style="display:grid;gap:10px">
        <div><strong>${esc(ev.title)}</strong><div class="tiny muted">${esc(ev.detail || '')}</div></div>
        ${ev.analysis ? `<div class="notice warn" style="margin:0"><div style="white-space:pre-line">${esc(ev.analysis)}</div></div>` : ''}
        <label class="checkbox"><input type="checkbox" id="event-repair" /> 针对该事件执行修复处理</label>
      </div>`;
      const m = modal({
        title: '处理安全事件',
        body,
        footer: [
          { label: '取消', variant: 'btn-ghost' },
          {
            label: '确认处理', variant: 'btn-primary',
            onClick: async () => {
              try {
                const res = await api.handleSecurityEvent(ev.id, body.querySelector('#event-repair').checked);
                toast(res.action || '已处理');
                m.close();
                await load();
              } catch (err) {
                toast(err.message, 'error');
              }
              return false;
            },
          },
        ],
      });
    }));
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
    auditRows = items.filter((it) => ACTION_LABELS[it.action]);
    auditPage = 1;
    renderAuditPage();
  }

  function renderAuditPage() {
    const box = document.getElementById('sec-audit');
    if (!auditRows.length) {
      box.innerHTML = emptyState({ iconName: 'shield', title: '暂无安全审计记录' });
      return;
    }
    const totalPages = Math.max(1, Math.ceil(auditRows.length / AUDIT_PAGE_SIZE));
    auditPage = Math.min(Math.max(1, auditPage), totalPages);
    const start = (auditPage - 1) * AUDIT_PAGE_SIZE;
    const rows = auditRows.slice(start, start + AUDIT_PAGE_SIZE);
    box.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>时间</th><th>操作</th><th class="hide-sm">账号 / IP</th><th>结果</th></tr></thead>
      <tbody>${rows.map((it) => `<tr>
        <td class="tiny mono">${esc(fmtDate(it.time))}</td>
        <td>${esc(ACTION_LABELS[it.action] || it.action)}</td>
        <td class="hide-sm tiny muted">${esc(it.user || '—')} · <span class="mono">${esc(it.ip || '—')}</span></td>
        <td>${it.ok ? badge('成功', 'green') : badge('失败', 'red')}${it.msg ? `<div class="tiny muted">${esc(it.msg)}</div>` : ''}</td>
      </tr>`).join('')}</tbody>
    </table></div>
    <div class="pager">
      <button class="btn btn-ghost btn-sm" data-audit-prev ${auditPage <= 1 ? 'disabled' : ''}>上一页</button>
      <span>第 ${auditPage} / ${totalPages} 页 · 共 ${auditRows.length} 条</span>
      <button class="btn btn-ghost btn-sm" data-audit-next ${auditPage >= totalPages ? 'disabled' : ''}>下一页</button>
    </div>`;
    box.querySelector('[data-audit-prev]')?.addEventListener('click', () => {
      auditPage--;
      renderAuditPage();
    });
    box.querySelector('[data-audit-next]')?.addEventListener('click', () => {
      auditPage++;
      renderAuditPage();
    });
  }

  await load();
}

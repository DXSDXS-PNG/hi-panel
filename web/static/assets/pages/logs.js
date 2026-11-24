// 日志：服务日志、日志文件、操作审计

import { api } from '../api.js';
import {
  esc, icon, fmtDate, toast, emptyState, badge, highlightText, copyText,
} from '../ui.js';

let sources = [];
let activeTab = 'logs';
let currentLines = [];
let currentSource = '';

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>日志</h2>
          <p>排查网站打不开、服务启动失败时，先来这里看日志。支持按关键字过滤。</p>
        </div>
        <div class="actions">
          <button class="btn btn-ghost" id="log-refresh">${icon('refresh', 15)} 刷新</button>
          <button class="btn btn-ghost" id="log-copy">${icon('copy', 15)} 复制日志</button>
        </div>
      </div>
      <div class="card">
        <div class="tabs" id="log-tabs">
          <button class="tab active" data-tab="logs">运行日志</button>
          <button class="tab" data-tab="audit">操作审计</button>
        </div>
        <div id="log-content"></div>
      </div>
    </div>`;

  const tabs = root.querySelectorAll('[data-tab]');
  const content = document.getElementById('log-content');
  tabs.forEach((t) => t.addEventListener('click', () => {
    activeTab = t.dataset.tab;
    tabs.forEach((x) => x.classList.toggle('active', x === t));
    if (activeTab === 'logs') renderLogsTab(); else renderAuditTab();
  }));
  document.getElementById('log-refresh').addEventListener('click', () => {
    if (activeTab === 'logs') loadLogs(); else loadAudit();
  });
  document.getElementById('log-copy').addEventListener('click', () => {
    if (activeTab === 'logs') copyText(currentLines.join('\n'));
    else toast('审计日志请在表格中查看', 'info');
  });

  try {
    const res = await api.logSources();
    sources = res.sources || [];
  } catch (err) {
    content.innerHTML = `<div style="padding:20px">${notice('danger', err.message)}</div>`;
    return;
  }
  renderLogsTab();

  function renderLogsTab() {
    if (!sources.length) {
      content.innerHTML = emptyState({
        iconName: 'file-text', title: '没有可查看的日志',
        desc: '没有检测到 systemd 服务日志或 /var/log 下的日志文件。',
      });
      return;
    }
    const groups = [
      { name: '服务日志（systemd journal）', items: sources.filter((s) => s.type === 'journal') },
      { name: '日志文件', items: sources.filter((s) => s.type === 'file') },
    ].filter((g) => g.items.length);
    content.innerHTML = `
      <div class="card-body" style="display:grid;gap:14px">
        <div class="toolbar">
          <select class="select" id="log-source" style="max-width:420px">
            ${groups.map((g) => `<optgroup label="${esc(g.name)}">
              ${g.items.map((s) => `<option value="${esc(s.type)}:${esc(s.id)}">${esc(s.label)}${s.size ? ` · ${formatSize(s.size)}` : ''}</option>`).join('')}
            </optgroup>`).join('')}
          </select>
          <select class="select" id="log-lines" style="width:120px">
            <option value="100">最近 100 行</option>
            <option value="200" selected>最近 200 行</option>
            <option value="500">最近 500 行</option>
            <option value="1000">最近 1000 行</option>
          </select>
          <div class="input-group" style="max-width:260px">
            <input class="input" id="log-q" placeholder="输入关键字过滤，例如 error" />
          </div>
          <button class="btn btn-primary btn-sm" id="log-apply">${icon('search', 14)} 查询</button>
          <span class="right muted tiny" id="log-meta"></span>
        </div>
        <pre class="log-view" id="log-view">正在读取日志…</pre>
      </div>`;
    const sel = content.querySelector('#log-source');
    const linesSel = content.querySelector('#log-lines');
    const qInput = content.querySelector('#log-q');
    if (!currentSource && sel.options.length) currentSource = sel.options[0].value;
    if (currentSource) sel.value = currentSource;
    content.querySelector('#log-apply').addEventListener('click', () => loadLogs());
    qInput.addEventListener('keydown', (e) => { if (e.key === 'Enter') loadLogs(); });
    linesSel.addEventListener('change', () => loadLogs());
    sel.addEventListener('change', () => loadLogs());
    loadLogs();
  }

  async function loadLogs() {
    const sel = content.querySelector('#log-source');
    const pre = content.querySelector('#log-view');
    if (!sel || !pre) return;
    const source = sel.value;
    currentSource = source;
    const lines = Number(content.querySelector('#log-lines').value) || 200;
    const q = content.querySelector('#log-q').value.trim();
    pre.textContent = '正在读取日志…';
    try {
      const res = await api.logs(source, lines, q);
      currentLines = res.lines || [];
      const meta = content.querySelector('#log-meta');
      if (meta) {
        meta.textContent = `${currentLines.length} 行${res.truncated ? ' · 已截断' : ''}${q ? ` · 关键字「${q}」` : ''}`;
      }
      if (!currentLines.length) {
        pre.innerHTML = `<span class="muted">${q ? '没有匹配关键字的日志' : '日志为空'}</span>`;
        return;
      }
      pre.innerHTML = currentLines.map((line) => `<span class="log-line">${highlightText(line, q)}</span>`).join('\n');
      pre.scrollTop = pre.scrollHeight;
    } catch (err) {
      pre.textContent = err.message;
    }
  }

  async function renderAuditTab() {
    content.innerHTML = `
      <div class="card-body tight">
        <div class="card-head" style="border-bottom:1px solid var(--border)">
          <div><h3>操作审计</h3><div class="sub">只记录动作与对象，不记录密码、命令输出或文件内容</div></div>
          <span class="right muted tiny" id="audit-meta"></span>
        </div>
        <div id="audit-table"><div class="empty"><div class="ico">${icon('shield', 24)}</div><h4>正在读取…</h4></div></div>
      </div>`;
    loadAudit();
  }

  async function loadAudit() {
    const box = document.getElementById('audit-table');
    if (!box) return;
    try {
      const res = await api.audit(100);
      const items = res.items || [];
      document.getElementById('audit-meta').textContent = `最近 ${items.length} 条`;
      if (!items.length) {
        box.innerHTML = emptyState({ iconName: 'shield', title: '还没有审计记录', desc: '登录、删除文件、改配置等操作会记录在这里。' });
        return;
      }
      box.innerHTML = `<div class="table-wrap"><table class="table">
        <thead><tr><th>时间</th><th>用户</th><th>操作</th><th class="hide-sm">对象</th><th>结果</th><th class="hide-sm">来源 IP</th></tr></thead>
        <tbody>${items.map((a) => `<tr>
          <td class="tiny muted nowrap">${fmtDate(a.time)}</td>
          <td class="tiny">${esc(a.user || '—')}</td>
          <td>${esc(actionLabel(a.action))}</td>
          <td class="tiny mono hide-sm" style="max-width:300px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${esc(a.target || '')}">${esc(a.target || '—')}</td>
          <td>${a.ok ? badge('成功', 'green') : badge('失败', 'red')}</td>
          <td class="tiny mono hide-sm">${esc(a.ip || '—')}</td>
        </tr>`).join('')}</tbody>
      </table></div>`;
    } catch (err) {
      box.innerHTML = `<div style="padding:20px">${notice('danger', err.message)}</div>`;
    }
  }
}

const ACTION_LABELS = {
  login: '登录', logout: '退出登录', setup: '初始化面板', change_password: '修改密码',
  settings_save: '修改设置', file_write: '保存文件', file_mkdir: '新建目录',
  file_rename: '重命名', file_chmod: '修改权限', file_delete: '删除文件',
  file_upload: '上传文件', file_compress: '压缩', file_extract: '解压',
  site_create: '创建站点', site_update: '修改站点', site_delete: '删除站点',
  site_toggle: '启停站点', site_config_save: '修改 Nginx 配置', site_import: '导入站点',
  nginx_reload: '重载 Nginx', ssl_issue: '申请证书', ssl_renew: '续签证书',
  ssl_auto_renew: '自动续签', install_acme: '安装 acme.sh',
  kill_process: '结束进程', service_start: '启动服务', service_stop: '停止服务',
  service_restart: '重启服务', service_enable: '设置开机自启', service_disable: '取消开机自启',
  task_create: '创建任务', task_update: '修改任务', task_delete: '删除任务',
  task_run: '运行任务', docker_start: '启动容器', docker_stop: '停止容器',
  docker_restart: '重启容器', docker_remove: '删除容器',
};

function actionLabel(action) {
  return ACTION_LABELS[action] || action || '—';
}

function formatSize(n) {
  if (!n) return '';
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

function notice(type, html) {
  return `<div class="notice ${type}">${icon(type === 'danger' ? 'alert' : 'info', 18)}<div>${html}</div></div>`;
}

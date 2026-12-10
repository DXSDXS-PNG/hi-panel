// SSL 证书：免费 DV 证书申请、状态与自动续签

import { api } from '../api.js';
import {
  esc, icon, fmtDate, toast, modal, confirmDialog, emptyState, badge,
} from '../ui.js';

let data = null;

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>SSL 证书</h2>
        </div>
        <div class="actions">
          <button class="btn btn-ghost" id="ssl-acme">${icon('download', 15)} 安装 acme.sh</button>
          <button class="btn btn-ghost" id="ssl-refresh">${icon('refresh', 15)} 刷新</button>
          <button class="btn btn-primary" id="ssl-issue">${icon('shield', 15)} 申请证书</button>
        </div>
      </div>
      <div id="ssl-notice"></div>
      <div class="grid grid-3" id="ssl-summary"></div>
      <div class="card">
        <div class="card-head">
          <div><h3>域名与证书</h3></div>
        </div>
        <div id="ssl-table"><div class="empty"><div class="ico">${icon('shield', 24)}</div><h4>正在读取证书状态…</h4></div></div>
      </div>
    </div>`;

  document.getElementById('ssl-refresh').addEventListener('click', () => load(true));
  document.getElementById('ssl-issue').addEventListener('click', () => openIssue());
  document.getElementById('ssl-acme').addEventListener('click', () => openInstallAcme());

  async function load(notify = false) {
    try {
      data = await api.ssl();
      renderNotice();
      renderSummary();
      renderTable();
      if (notify) toast('已刷新');
    } catch (err) {
      document.getElementById('ssl-table').innerHTML = notice('danger', err.message);
    }
  }

  function renderNotice() {
    const box = document.getElementById('ssl-notice');
    const parts = [];
    if (!data.available) {
      parts.push(notice('warn', `${esc(data.hint)}`));
    } else if (!data.acme_installed) {
      parts.push(notice('warn', '未检测到 acme.sh。'));
    }
    const failing = (data.certs || []).filter((c) => c.fail_count >= 3);
    if (failing.length) {
      parts.push(notice('danger', `以下域名的自动续签连续失败，请尽快处理：${failing.map((c) => `<strong>${esc(c.domain)}</strong>`).join('、')}。`));
    }
    box.innerHTML = parts.join('');
  }

  function renderSummary() {
    const certs = data.certs || [];
    const valid = certs.filter((c) => c.days_left > 7).length;
    const soon = certs.filter((c) => c.days_left >= 0 && c.days_left <= 30).length;
    const failing = certs.filter((c) => c.fail_count >= 3 || c.days_left <= 7).length;
    document.getElementById('ssl-summary').innerHTML = `
      <div class="card stat"><div class="stat-top"><div class="stat-icon">${icon('shield', 18)}</div><div class="stat-label">有效证书</div></div>
        <div class="stat-value">${valid}<small>张</small></div><div class="stat-sub">已安装并投入使用</div></div>
      <div class="card stat"><div class="stat-top"><div class="stat-icon">${icon('clock', 18)}</div><div class="stat-label">30 天内到期</div></div>
        <div class="stat-value">${soon}<small>张</small></div><div class="stat-sub">面板会自动续签</div></div>
      <div class="card stat"><div class="stat-top"><div class="stat-icon">${icon('alert', 18)}</div><div class="stat-label">需要处理</div></div>
        <div class="stat-value">${failing}<small>张</small></div><div class="stat-sub">续签失败或即将过期</div></div>`;
  }

  function renderTable() {
    const box = document.getElementById('ssl-table');
    const rows = buildRows();
    if (!rows.length) {
      box.innerHTML = emptyState({
        iconName: 'globe', title: '还没有可申请证书的域名',
      });
      return;
    }
    box.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>域名</th><th>证书状态</th><th class="hide-sm">签发机构</th><th class="hide-sm">到期时间</th><th>剩余</th><th>自动续签</th><th></th></tr></thead>
      <tbody>${rows.map(rowHtml).join('')}</tbody>
    </table></div>`;
    box.querySelectorAll('[data-issue-domain]').forEach((b) => b.addEventListener('click', () => openIssue(b.dataset.issueDomain)));
    box.querySelectorAll('[data-renew]').forEach((b) => b.addEventListener('click', () => renew(b.dataset.renew)));
    box.querySelectorAll('[data-cert-manage]').forEach((b) => b.addEventListener('click', () => openCertManager(b.dataset.certManage)));
    box.querySelectorAll('[data-check]').forEach((b) => b.addEventListener('click', () => checkDomain(b.dataset.check)));
  }

  function buildRows() {
    const map = new Map();
    for (const d of data.domains || []) {
      map.set(d.domain, { domain: d.domain, root: d.root, site: true, cert: null, imported: !!d.imported });
    }
    for (const c of data.certs || []) {
      const row = map.get(c.domain) || { domain: c.domain, root: '', site: false, cert: null };
      row.cert = c;
      map.set(c.domain, row);
    }
    return [...map.values()].sort((a, b) => a.domain.localeCompare(b.domain));
  }

  function rowHtml(row) {
    const c = row.cert;
    let status = badge('未申请', 'gray');
    let days = '—';
    let exp = '—';
    let ca = '—';
    if (c) {
      exp = fmtDate(c.expire_at, false);
      ca = c.ca || '—';
      days = `${c.days_left} 天`;
      if (c.fail_count >= 3) status = badge('续签异常', 'red');
      else if (c.days_left <= 7) status = badge('即将过期', 'red');
      else if (c.days_left <= 30) status = badge('待续签', 'amber');
      else status = badge('有效', 'green');
      if (!c.installed) status = badge('文件缺失', 'red');
    }
    if (row.imported) status = badge('导入（只读）', 'gray');
    const actions = [];
    if (row.site && !row.imported) {
      if (c) {
        actions.push(`<button class="btn btn-ghost btn-sm" data-cert-manage="${esc(row.domain)}">${icon('settings', 13)} 管理</button>`);
        if (c.method !== 'import') {
          actions.push(`<button class="btn btn-ghost btn-sm" data-renew="${esc(row.domain)}">${icon('refresh', 13)} 续签</button>`);
        }
      } else {
        actions.push(`<button class="btn btn-primary btn-sm" data-issue-domain="${esc(row.domain)}">${icon('shield', 13)} 申请</button>`);
      }
      actions.push(`<button class="btn-icon" data-check="${esc(row.domain)}" title="检查域名解析">${icon('search', 15)}</button>`);
    }
    return `<tr>
      <td>
        <div style="display:flex;align-items:center;gap:8px"><strong>${esc(row.domain)}</strong>
        ${row.site ? '' : badge('站点已删除', 'gray')}</div>
        <div class="tiny muted mono">${esc(row.root || '')}</div>
      </td>
      <td>${status}${c?.in_use ? ' ' + badge('HTTPS 已启用', 'blue') : ''}</td>
      <td class="hide-sm tiny">${esc(ca)}</td>
      <td class="hide-sm tiny muted">${exp}</td>
      <td class="tiny ${c && c.days_left <= 7 ? 'warn-text' : ''}">${days}</td>
      <td>${c ? (c.auto_renew ? badge('已开启', 'green') : badge('已关闭', 'gray')) : '—'}</td>
      <td><div class="actions">${actions.join('')}</div></td>
    </tr>`;
  }

  function openIssue(presetDomain = '') {
    if (!data?.available) {
      toast('证书模块当前不可用，请先安装 acme.sh', 'warn');
      return;
    }
    const domains = (data.domains || []).filter((d) => d.enabled !== false && !d.imported);
    if (!domains.length) {
      toast('没有可由面板管理的站点。导入的站点是只读的，请先在本面板新建站点', 'warn');
      return;
    }
    const body = document.createElement('div');
    body.style.display = 'grid';
    body.style.gap = '14px';
    body.innerHTML = `
      <label class="field"><span class="label">选择域名</span>
        <select class="select" id="iss-domain">
          ${domains.map((d) => `<option value="${esc(d.domain)}">${esc(d.domain)}</option>`).join('')}
        </select>
      </label>
      <div id="iss-warn"></div>
      <label class="field"><span class="label">验证方式</span>
        <select class="select" id="iss-method">
          <option value="http01">HTTP-01</option>
          <option value="dns01" disabled>DNS-01（暂不支持）</option>
        </select>
      </label>
      <label class="field"><span class="label">证书机构</span>
        <select class="select" id="iss-ca">
          ${(data.ca_options || []).map((o) => `<option value="${esc(o.value)}" ${o.value === data.ca ? 'selected' : ''}>${esc(o.label)}</option>`).join('')}
        </select>
      </label>
      <label class="field"><span class="label">验证用网站根目录</span>
        <input class="input mono" id="iss-root" />
      </label>
      <div id="iss-log" class="hidden"><pre class="log-view" style="max-height:220px"></pre></div>`;
    const sel = body.querySelector('#iss-domain');
    const rootInput = body.querySelector('#iss-root');
    const warnBox = body.querySelector('#iss-warn');
    const syncRoot = () => {
      const d = domains.find((x) => x.domain === sel.value);
      rootInput.value = d?.root || '';
    };
    const syncWarn = () => {
      const c = (data.certs || []).find((x) => x.domain === sel.value);
      if (c && c.days_left > 30) {
        warnBox.innerHTML = notice('warn', `该域名已有证书，剩余 ${c.days_left} 天。重新申请会消耗 CA 配额。`);
      } else {
        warnBox.innerHTML = '';
      }
    };
    sel.addEventListener('change', () => { syncRoot(); syncWarn(); });
    if (presetDomain) sel.value = presetDomain;
    syncRoot();
    syncWarn();

    const m = modal({
      title: '申请免费证书',
      size: 'wide',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '开始申请', variant: 'btn-primary', icon: 'shield',
          onClick: async (close) => {
            const domain = sel.value;
            const method = body.querySelector('#iss-method').value;
            const ca = body.querySelector('#iss-ca').value;
            const webroot = rootInput.value.trim();
            body.querySelector('#iss-log').classList.remove('hidden');
            const pre = body.querySelector('#iss-log pre');
            pre.textContent = `正在向 CA 申请 ${domain} 的证书，请稍候…\n（HTTP-01 验证需要外网可以访问 80 端口）`;
            try {
              const res = await api.issueSSL(domain, method, ca, webroot);
              pre.textContent = `✅ ${res.days_left} 天后到期（${fmtDate(res.expire_at)}）${res.warning ? '\n\n⚠️ ' + res.warning : ''}\n\n${res.log || ''}`;
              toast(`证书申请成功，有效期 ${res.days_left} 天`);
              load();
              return true;
            } catch (err) {
              pre.textContent = `❌ ${err.message}\n\n${err.data?.log || ''}`;
              load();
              return false;
            }
          },
        },
      ],
    });
    return m;
  }

  function openCertManager(domain) {
    const c = (data.certs || []).find((x) => x.domain === domain);
    if (!c) return;
    const certPath = c.cert_path || `/var/lib/hello-panel/certs/${domain}/fullchain.pem`;
    const keyPath = c.key_path || `/var/lib/hello-panel/certs/${domain}/key.pem`;
    const imported = c.method === 'import';
    const body = document.createElement('div');
    body.innerHTML = `
      <dl class="kv">
        <dt>域名</dt><dd class="mono">${esc(domain)}</dd>
        <dt>状态</dt><dd>${c.installed ? badge('证书文件存在', 'green') : badge('文件缺失', 'red')}${c.in_use ? ' ' + badge('HTTPS 已启用', 'blue') : ''}</dd>
        <dt>签发机构</dt><dd>${esc(c.ca || '—')}</dd>
        <dt>签发时间</dt><dd>${c.issued_at ? fmtDate(c.issued_at) : '—'}</dd>
        <dt>到期时间</dt><dd>${c.expire_at ? fmtDate(c.expire_at) : '—'}（剩余 ${c.days_left} 天）</dd>
        <dt>自动续签</dt><dd>${imported ? badge('导入证书，不支持', 'gray') : (c.auto_renew ? badge('已开启', 'green') : badge('已关闭', 'gray'))}</dd>
        <dt>证书路径</dt><dd class="mono tiny" style="word-break:break-all">${esc(certPath)}</dd>
        <dt>私钥路径</dt><dd class="mono tiny" style="word-break:break-all">${esc(keyPath)}</dd>
      </dl>
      <div class="actions" style="margin-top:16px;display:flex;gap:8px;flex-wrap:wrap">
        <button class="btn btn-ghost btn-sm" data-cert-download="cert">${icon('download', 13)} 下载证书</button>
        <button class="btn btn-ghost btn-sm" data-cert-download="key">${icon('download', 13)} 下载私钥</button>
        ${!imported ? `<button class="btn btn-ghost btn-sm" data-cert-auto>${icon('refresh', 13)} ${c.auto_renew ? '关闭自动续签' : '开启自动续签'}</button>` : ''}
        <button class="btn btn-ghost btn-sm" data-cert-reissue>${icon('shield', 13)} 重新申请</button>
        ${!c.in_use ? `<button class="btn btn-danger btn-sm" data-cert-delete>${icon('trash', 13)} 删除记录</button>` : ''}
      </div>`;
    const m = modal({
      title: `证书管理 · ${domain}`,
      size: 'wide',
      body,
      footer: [{ label: '关闭', variant: 'btn-ghost' }],
    });
    body.querySelectorAll('[data-cert-download]').forEach((b) => {
      b.addEventListener('click', () => {
        const q = new URLSearchParams({ domain, file: b.dataset.certDownload });
        window.open('/api/ssl/download?' + q.toString(), '_blank');
      });
    });
    body.querySelector('[data-cert-auto]')?.addEventListener('click', async () => {
      try {
        await api.autoRenewSSL(domain, !c.auto_renew);
        toast(c.auto_renew ? '已关闭自动续签' : '已开启自动续签');
        m.close();
        await load();
      } catch (err) {
        toast(err.message, 'error');
      }
    });
    body.querySelector('[data-cert-reissue]')?.addEventListener('click', () => {
      m.close();
      openIssue(domain);
    });
    body.querySelector('[data-cert-delete]')?.addEventListener('click', async () => {
      const ok = await confirmDialog({
        title: '删除证书记录',
        message: `确认删除 ${domain} 的证书记录？证书文件会保留。`,
        confirmText: '删除',
        danger: true,
      });
      if (!ok) return;
      try {
        await api.deleteSSL(domain);
        toast('证书记录已删除');
        m.close();
        await load();
      } catch (err) {
        toast(err.message, 'error');
      }
    });
  }

  async function renew(domain) {
    const ok = await confirmDialog({
      title: '续签证书',
      message: `确认续签 ${domain} 的证书吗？如果证书还有较长时间，CA 可能会拒绝重复签发。`,
      confirmText: '开始续签',
      danger: false,
    });
    if (!ok) return;
    const m = modal({
      title: `续签 ${domain}`,
      body: `<p class="muted" style="margin:0">正在续签，请保持页面打开…</p><pre class="log-view" style="max-height:260px" id="renew-log">正在执行 acme.sh --renew</pre>`,
      footer: [{ label: '关闭', variant: 'btn-ghost' }],
    });
    try {
      const res = await api.renewSSL(domain, false);
      m.root.querySelector('#renew-log').textContent = res.log || '续签成功';
      m.root.querySelector('.muted').textContent = `✅ 续签成功，剩余 ${res.days_left} 天`;
      toast('证书已续签');
      load();
    } catch (err) {
      m.root.querySelector('#renew-log').textContent = `${err.message}\n\n${err.data?.log || ''}`;
      m.root.querySelector('.muted').textContent = '❌ 续签失败，请根据下方日志排查';
      toast('续签失败', 'error');
      load();
    }
  }

  async function checkDomain(domain) {
    try {
      const res = await api.checkDomain(domain);
      modal({
        title: `域名解析检查 · ${domain}`,
        body: `${notice(res.points_here ? 'ok' : 'warn', esc(res.hint))}
          <dl class="kv" style="margin-top:14px">
            <dt>域名解析到</dt><dd class="mono">${esc((res.resolved_ips || []).join(', ') || '解析失败')}</dd>
            <dt>本机 IP</dt><dd class="mono">${esc((res.local_ips || []).join(', ') || '—')}</dd>
          </dl>`,
        footer: [{ label: '知道了', variant: 'btn-primary' }],
      });
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function openInstallAcme() {
    const body = `<label class="field"><span class="label">联系邮箱（用于 CA 注册，可选）</span>
      <input class="input" id="acme-email" type="email" placeholder="you@example.com" value="${esc(data?.email || '')}" /></label>
      <div id="acme-log" class="hidden"><pre class="log-view" style="max-height:240px"></pre></div>`;
    const m = modal({
      title: '安装 acme.sh',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '开始安装', variant: 'btn-primary', icon: 'download',
          onClick: async () => {
            const email = m.root.querySelector('#acme-email').value.trim();
            const box = m.root.querySelector('#acme-log');
            const pre = box.querySelector('pre');
            box.classList.remove('hidden');
            pre.textContent = '正在下载并安装 acme.sh…';
            try {
              const res = await api.installAcme(email);
              pre.textContent = res.log || '安装完成';
              toast('acme.sh 安装成功');
              load();
              return true;
            } catch (err) {
              pre.textContent = `${err.message}\n\n${err.data?.log || ''}`;
              return false;
            }
          },
        },
      ],
    });
    return m;
  }

  ctx.onCleanup(() => { data = null; });
  await load();
}

function notice(type, html) {
  return `<div class="notice ${type}">${icon(type === 'danger' ? 'alert' : type === 'ok' ? 'check' : 'info', 18)}<div>${html}</div></div>`;
}

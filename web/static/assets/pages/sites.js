// 网站管理：一键建站、Nginx 配置可视化与校验、启停、导入已有站点

import { api } from '../api.js';
import {
  esc, icon, fmtBytes, toast, modal, confirmDialog, dropdown, emptyState, badge,
} from '../ui.js';

let data = null;
const APP_TYPES = ['java', 'node', 'go', 'python', 'dotnet'];

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-actions">
        <input class="input" id="site-search" type="search" placeholder="搜索域名 / 目录 / 备注" style="width:240px;max-width:100%" />
        <button class="btn btn-ghost" id="site-refresh">${icon('refresh', 15)} 刷新</button>
        <button class="btn btn-primary" id="site-create">${icon('plus', 15)} 新建网站</button>
      </div>
      <div id="site-notice"></div>
      <div class="tabs project-tabs" id="site-tabs">
        ${[
          ['all', '全部'], ['php', 'PHP项目'], ['java', 'Java项目'], ['node', 'Node项目'],
          ['go', 'Go项目'], ['python', 'Python项目'], ['dotnet', 'Net项目'],
          ['proxy', '反向代理'], ['html', 'HTML项目'], ['other', '其他项目'],
        ].map(([key, label]) => `<button class="tab${key === 'all' ? ' active' : ''}" type="button" data-project="${key}">${label}</button>`).join('')}
      </div>
      <div id="site-list"></div>
    </div>`;

  document.getElementById('site-refresh').addEventListener('click', () => load(true));
  let activeType = 'all';
  let siteQuery = '';
  document.getElementById('site-search').addEventListener('input', (e) => {
    siteQuery = e.target.value.trim().toLowerCase();
    renderList();
  });
  const projectType = (site) => {
    if (site.type === 'static' || site.type === 'html') return 'html';
    return site.type || 'php';
  };
  document.getElementById('site-tabs').addEventListener('click', (e) => {
    const b = e.target.closest('[data-project]');
    if (!b) return;
    activeType = b.dataset.project;
    document.querySelectorAll('#site-tabs .tab').forEach((t) => t.classList.toggle('active', t === b));
    renderList();
  });
  document.getElementById('site-create').addEventListener('click', () => {
    if (!data?.nginx?.installed) {
      toast('需要先安装 Nginx 才能建站', 'warn');
      return;
    }
    openSiteModal(null, activeType === 'all' ? 'php' : activeType);
  });
  if (data) {
    renderNotice();
    renderList();
  }

  async function load(notify = false) {
    try {
      data = await api.sites();
      renderNotice();
      renderList();
      if (notify) toast('已刷新');
    } catch (err) {
      document.getElementById('site-list').innerHTML = noticeHtml('danger', err.message);
    }
  }

  function renderNotice() {
    const box = document.getElementById('site-notice');
    const n = data?.nginx || {};
    if (!n.installed) {
      box.innerHTML = noticeHtml('warn', '未检测到 Nginx。');
      document.getElementById('site-create').disabled = true;
      return;
    }
    document.getElementById('site-create').disabled = false;
    if (n.test_error) {
      box.innerHTML = noticeHtml('danger', `Nginx 配置检查未通过，新改动可能无法生效：<br><span class="mono tiny">${esc(n.test_error)}</span>`);
      return;
    }
    if (!n.running) {
      box.innerHTML = noticeHtml('warn', 'Nginx 已安装但未运行。');
      return;
    }
    box.innerHTML = '';
  }

  function renderList() {
    const box = document.getElementById('site-list');
    const allSites = data?.sites || [];
    const sites = allSites.filter((s) => {
      if (activeType !== 'all' && projectType(s) !== activeType) return false;
      if (!siteQuery) return true;
      return [s.domain, s.root_path, s.remark, ...(s.domains || [])]
        .filter(Boolean).join(' ').toLowerCase().includes(siteQuery);
    });
    if (!allSites.length) {
      box.innerHTML = emptyState({
        iconName: 'globe', title: '还没有网站',
        action: data?.nginx?.installed
          ? '<button class="btn btn-primary" id="empty-create">新建第一个网站</button>'
          : '',
      });
      box.querySelector('#empty-create')?.addEventListener('click', () => openSiteModal(null));
      return;
    }
    if (!sites.length) {
      box.innerHTML = emptyState({
        iconName: 'globe', title: siteQuery ? '没有匹配的网站' : '这个分类下还没有项目',
        action: data?.nginx?.installed
          ? '<button class="btn btn-primary" id="empty-create">新建项目</button>'
          : '',
      });
      box.querySelector('#empty-create')?.addEventListener('click', () => openSiteModal(null, activeType));
      return;
    }
    box.innerHTML = `<div class="site-rows">${sites.map(siteRow).join('')}</div>`;
    box.querySelectorAll('[data-manage]').forEach((b) => b.addEventListener('click', () => {
      const site = sites.find((s) => s.domain === b.dataset.manage);
      if (site) openSiteModal(site);
    }));
    box.querySelectorAll('[data-toggle]').forEach((b) => b.addEventListener('click', () => toggleSite(b)));
    box.querySelectorAll('[data-dir]').forEach((b) => b.addEventListener('click', () => {
      location.hash = `#/files?path=${encodeURIComponent(b.dataset.dir)}`;
    }));
    box.querySelectorAll('[data-del]').forEach((b) => b.addEventListener('click', () => {
      const site = sites.find((s) => s.domain === b.dataset.del);
      if (site) deleteSite(site);
    }));
  }

  function siteRow(site) {
    const running = site.enabled && site.enabled_now;
    const typeLabel = {
      php: 'PHP', html: 'HTML', proxy: '反向代理', java: 'Java', node: 'Node',
      go: 'Go', python: 'Python', dotnet: '.NET', other: '其他', static: 'HTML',
    }[site.type] || '项目';
    return `<div class="site-row">
      <div class="site-main">
        <div class="globe">${icon('globe', 19)}</div>
        <div class="site-title">
          <h4>${esc(site.domain)}</h4>
          ${site.domains?.length > 1 ? `<div class="tiny muted">${esc(site.domains.slice(1).join(', '))}</div>` : ''}
        </div>
      </div>
      <button class="site-path" type="button" data-dir="${esc(site.root_path)}" title="打开网站目录">${icon('folder', 13)} ${esc(site.root_path)}</button>
      <div class="site-meta">
        ${running ? badge('运行中', 'green', true) : badge('已停用', 'gray')}
        ${badge(site.type === 'php' ? `PHP ${site.php_version || ''}`.trim() : typeLabel, 'gray')}
        ${site.ssl ? badge('HTTPS', 'blue') : badge('未启用 SSL', 'amber')}
        ${site.cert_days >= 0 ? `<span class="tiny ${site.cert_days < 7 ? 'warn-text' : 'muted'}">证书 ${site.cert_days} 天</span>` : ''}
        ${site.imported ? badge('导入', 'gray') : ''}
        ${site.config_exists ? '' : badge('配置缺失', 'red')}
      </div>
      <div class="site-actions">
        <a class="btn-icon" href="${site.ssl ? 'https' : 'http'}://${esc(site.domain)}" target="_blank" rel="noreferrer" title="打开网站">${icon('external', 16)}</a>
        ${site.imported
          ? '<span class="tiny muted">只读</span>'
          : `<button class="btn btn-ghost btn-sm" data-manage="${esc(site.domain)}">${icon('settings', 14)} 管理</button>
             <button class="btn-icon" data-toggle="${esc(site.domain)}" title="${site.enabled ? '停用' : '启用'}">${icon(site.enabled ? 'pause' : 'play', 15)}</button>
             <button class="btn-icon danger" data-del="${esc(site.domain)}" title="删除">${icon('trash', 15)}</button>`}
      </div>
    </div>`;
  }

  async function toggleSite(btn) {
    const site = (data?.sites || []).find((s) => s.domain === btn.dataset.toggle);
    if (!site) return;
    const enable = !site.enabled;
    if (!enable) {
      const ok = await confirmDialog({
        title: '停用站点',
        message: `停用后，访问 ${site.domain} 会返回错误页面，网站文件和证书都会保留。`,
        confirmText: '停用',
        danger: false,
      });
      if (!ok) return;
    }
    try {
      await api.toggleSite(site.domain, enable);
      toast(enable ? '站点已启用' : '站点已停用');
      load();
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function deleteSite(site) {
    const body = document.createElement('div');
    body.style.display = 'grid';
    body.style.gap = '14px';
    body.innerHTML = `
      <label class="checkbox"><input type="checkbox" id="del-root" /> 同时删除网站目录 ${esc(site.root_path)}</label>
      <label class="field"><span class="label">请输入域名 <code>${esc(site.domain)}</code> 确认</span>
        <input class="input" id="del-confirm" autocomplete="off" /></label>`;
    const m = modal({
      title: '删除站点',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '删除站点', variant: 'btn-danger',
          onClick: async (close) => {
            const typed = body.querySelector('#del-confirm').value.trim();
            if (typed !== site.domain) {
              toast('请完整输入域名以确认', 'warn');
              return false;
            }
            const removeRoot = body.querySelector('#del-root').checked;
            await api.deleteSite(site.domain, removeRoot);
            toast('站点已删除');
            close();
            load();
            return false;
          },
        },
      ],
    });
    return m;
  }

  function openSiteModal(site, presetType = 'php') {
    const isEdit = !!site;
    const templates = data?.templates || [];
    const phpVersions = data?.nginx?.php_versions || [];
    const phpRuntimes = data?.php_runtimes || [];
    const seenPHP = new Set();
    const phpOptions = [
      `<option value="sys:">系统默认 PHP</option>`,
      ...phpRuntimes.filter((rt) => {
        if (seenPHP.has(rt.version)) return false;
        seenPHP.add(rt.version);
        return true;
      }).map((rt) => `<option value="docker:${esc(rt.version)}|${esc(rt.addr)}">PHP ${esc(rt.version)}</option>`),
      ...phpVersions.filter((v) => {
        if (seenPHP.has(v)) return false;
        seenPHP.add(v);
        return true;
      }).map((v) => `<option value="sys:${esc(v)}">PHP ${esc(v)}</option>`),
    ].join('');
    const body = document.createElement('div');
    body.innerHTML = `
      <div style="display:flex;gap:6px;flex-wrap:wrap;border-bottom:1px solid var(--line);padding-bottom:10px;margin-bottom:16px">
        <button class="btn btn-primary btn-sm" type="button" data-site-tab="domain">域名管理</button>
        <button class="btn btn-ghost btn-sm" type="button" data-site-tab="directory">网站目录</button>
        <button class="btn btn-ghost btn-sm" type="button" data-site-tab="rewrite">伪静态</button>
        <button class="btn btn-ghost btn-sm" type="button" data-site-tab="config">配置文件</button>
        ${isEdit ? '<button class="btn btn-ghost btn-sm" type="button" data-site-tab="ssl">SSL 证书</button>' : ''}
        <button class="btn btn-ghost btn-sm" type="button" data-site-tab="php">PHP 版本</button>
        <button class="btn btn-ghost btn-sm" type="button" data-site-tab="proxy">反向代理</button>
      </div>

      <div data-site-panel="domain">
        <div class="form-grid">
          <label class="field span-2"><span class="label">主域名</span>
            <input class="input" id="f-domain" placeholder="example.com" value="${esc(site?.domain || '')}" ${isEdit ? 'disabled' : ''} />
          </label>
          <label class="field span-2"><span class="label">域名管理</span>
            <div style="border:1px solid var(--line);border-radius:10px;overflow:hidden">
              <div style="display:flex;gap:8px;padding:10px">
                <input class="input" id="f-domain-add" placeholder="www.example.com" />
                <button class="btn btn-primary btn-sm" type="button" id="f-domain-add-btn">${icon('plus', 13)} 添加</button>
              </div>
              <div id="f-domain-list"></div>
            </div>
          </label>
        </div>
      </div>

      <div data-site-panel="directory" style="display:none">
        <div class="form-grid">
          <label class="field span-2"><span class="label">网站目录</span>
            <input class="input mono" id="f-root" placeholder="${esc((data?.web_root || '/www/wwwroot') + '/example.com')}" value="${esc(site?.root_path || '')}" />
          </label>
          <label class="field"><span class="label">网站类型</span>
            <select class="select" id="f-type">
              <option value="php">PHP 项目</option>
              <option value="html">HTML / 静态项目</option>
              <option value="java">Java 项目</option>
              <option value="node">Node 项目</option>
              <option value="go">Go 项目</option>
              <option value="python">Python 项目</option>
              <option value="dotnet">.NET 项目</option>
              <option value="proxy">反向代理</option>
              <option value="other">其他项目</option>
            </select>
          </label>
          <label class="field span-2" id="f-app-proxy-wrap" style="display:none"><span class="label">项目地址</span>
            <input class="input mono" id="f-app-proxy" placeholder="http://127.0.0.1:8080" value="${esc(site?.proxy_to || '')}" />
          </label>
          <label class="field"><span class="label">关联数据库容器（可选）</span>
            <input class="input mono" id="f-db-container" placeholder="hello-panel-db-mysql-80-3308" value="${esc(site?.db_container || '')}" />
          </label>
          <label class="field"><span class="label">数据库名（可选）</span>
            <input class="input mono" id="f-db-name" placeholder="wordpress" value="${esc(site?.db_name || '')}" />
          </label>
          <label class="field span-2"><span class="label">备份排除规则（按行填写，支持 * 通配）</span>
            <textarea class="textarea mono" id="f-backup-excludes" style="min-height:70px" placeholder="*.log&#10;runtime/cache">${esc((site?.backup_excludes || []).join('\n'))}</textarea>
          </label>
          <label class="field"><span class="label">备注（可选）</span>
            <input class="input" id="f-remark" placeholder="例如：公司官网" value="${esc(site?.remark || '')}" />
          </label>
        </div>
      </div>

      <div data-site-panel="rewrite" style="display:none">
        <div class="form-grid">
          <label class="field span-2"><span class="label">伪静态规则</span>
            <select class="select" id="f-template">
              ${templates.map((t) => `<option value="${esc(t.key)}" title="${esc(t.desc)}">${esc(t.label)}</option>`).join('')}
            </select>
          </label>
          <label class="field span-2" id="f-rewrite-wrap"><span class="label">规则内容（可编辑）
            <button class="btn btn-ghost btn-sm" type="button" id="f-rewrite-reset">恢复模板</button></span>
            <textarea class="textarea mono" id="f-rewrite" style="min-height:220px" spellcheck="false" placeholder="try_files $uri $uri/ /index.php?$args;"></textarea>
          </label>
        </div>
      </div>

      <div data-site-panel="config" style="display:none">
        <div class="form-grid">
          <label class="field span-2"><span class="label">自定义 Nginx 配置（可选，高级）</span>
            <textarea class="textarea mono" id="f-custom" style="min-height:220px" spellcheck="false" placeholder="location /api/ { proxy_pass http://127.0.0.1:8080; }">${esc(site?.custom || '')}</textarea>
          </label>
          ${isEdit ? `<div class="field span-2"><button class="btn btn-ghost btn-sm" type="button" id="f-raw-edit">${icon('code', 13)} 编辑完整配置文件</button></div>` : ''}
        </div>
      </div>

      ${isEdit ? `<div data-site-panel="ssl" style="display:none">
        <div class="form-grid">
          <div class="field span-2" style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
            ${site.ssl ? badge('HTTPS 已启用', 'green') : badge('HTTPS 未启用', 'gray')}
            ${site.cert_days >= 0 ? `<span class="tiny muted">证书剩余 ${site.cert_days} 天</span>` : ''}
          </div>
          <div class="field span-2 actions" style="display:flex;gap:8px;flex-wrap:wrap">
            <button class="btn btn-ghost btn-sm" type="button" id="f-cert-apply">${icon('shield', 13)} 申请证书</button>
            <button class="btn btn-ghost btn-sm" type="button" id="f-cert-manual">${icon('key', 13)} 手动填写证书</button>
          </div>
        </div>
      </div>` : ''}

      <div data-site-panel="php" style="display:none">
        <div class="form-grid">
          <label class="field span-2"><span class="label">PHP 版本</span>
            <select class="select" id="f-php">
              ${phpOptions}
            </select>
          </label>
        </div>
      </div>

      <div data-site-panel="proxy" style="display:none">
        <div class="form-grid">
          <label class="field span-2"><span class="label">转发地址</span>
            <input class="input mono" id="f-proxy" placeholder="http://127.0.0.1:3000" value="${esc(site?.proxy_to || '')}" />
          </label>
        </div>
      </div>`;

    body.querySelector('#f-type').value = site?.type === 'static' ? 'html' : (site?.type || presetType || 'php');
    const phpSel = body.querySelector('#f-php');
    const wantedPHP = site?.php_addr
      ? `docker:${site.php_version || ''}|${site.php_addr}`
      : `sys:${site?.php_version || ''}`;
    phpSel.value = wantedPHP || 'sys:';
    if (phpSel.value !== wantedPHP && site?.php_addr) {
      const opt = document.createElement('option');
      opt.value = wantedPHP;
      opt.textContent = `PHP ${site.php_version || ''}`;
      phpSel.appendChild(opt);
      phpSel.value = wantedPHP;
    }
    const templateSel = body.querySelector('#f-template');
    const rewriteInput = body.querySelector('#f-rewrite');
    const templateByKey = new Map(templates.map((t) => [t.key, t]));
    templateSel.value = site?.template || 'default';
    const initialTpl = templateByKey.get(templateSel.value);
    rewriteInput.value = site?.rewrite || initialTpl?.content || '';
    const fillTemplate = () => {
      const t = templateByKey.get(templateSel.value);
      rewriteInput.value = t?.content || '';
    };
    templateSel.addEventListener('change', fillTemplate);
    body.querySelector('#f-rewrite-reset').addEventListener('click', fillTemplate);

    const tabs = [...body.querySelectorAll('[data-site-tab]')];
    const panels = [...body.querySelectorAll('[data-site-panel]')];
    const typeSel = body.querySelector('#f-type');
    const showTab = (name) => {
      tabs.forEach((b) => {
        b.className = `btn ${b.dataset.siteTab === name ? 'btn-primary' : 'btn-ghost'} btn-sm`;
      });
      panels.forEach((p) => { p.style.display = p.dataset.sitePanel === name ? '' : 'none'; });
    };
    tabs.forEach((b) => b.addEventListener('click', () => showTab(b.dataset.siteTab)));
    showTab(!isEdit && APP_TYPES.includes(typeSel.value) ? 'directory' : 'domain');
    const appProxyWrap = body.querySelector('#f-app-proxy-wrap');
    const syncAppProxy = () => {
      appProxyWrap.style.display = APP_TYPES.includes(typeSel.value) ? '' : 'none';
    };
    typeSel.addEventListener('change', syncAppProxy);
    syncAppProxy();

    const domainInput = body.querySelector('#f-domain');
    const rootInput = body.querySelector('#f-root');
    let rootTouched = !!site;
    rootInput.addEventListener('input', () => { rootTouched = true; });
    domainInput.addEventListener('blur', () => {
      if (rootTouched || isEdit) return;
      const domain = domainInput.value.trim().toLowerCase();
      if (!domain) return;
      const base = (data?.web_root || '/www/wwwroot').replace(/[/\\]+$/, '');
      rootInput.value = `${base}/${domain}`;
    });

    const aliases = (site?.domains || []).filter((d) => d !== site?.domain);
    const domainListEl = body.querySelector('#f-domain-list');
    const domainAddInput = body.querySelector('#f-domain-add');
    const domainRe = /^(?=.{1,253}$)(?!-)[a-z0-9-]+(\.[a-z0-9-]+)+$/i;
    const renderDomainList = () => {
      const primary = domainInput.value.trim().toLowerCase();
      domainListEl.innerHTML = `<div class="table-wrap"><table class="table">
        <thead><tr><th>域名</th><th>类型</th><th></th></tr></thead>
        <tbody>
          <tr><td class="mono">${esc(primary || '未填写')}</td><td>${badge('主域名', 'blue')}</td><td></td></tr>
          ${aliases.map((d, i) => `<tr><td class="mono">${esc(d)}</td><td>${badge('附加', 'gray')}</td>
            <td class="actions"><button class="btn-icon danger" type="button" data-domain-remove="${i}" title="移除">${icon('trash', 15)}</button></td></tr>`).join('')}
        </tbody>
      </table></div>`;
      domainListEl.querySelectorAll('[data-domain-remove]').forEach((b) => {
        b.addEventListener('click', () => {
          aliases.splice(Number(b.dataset.domainRemove), 1);
          renderDomainList();
        });
      });
    };
    domainInput.addEventListener('input', renderDomainList);
    body.querySelector('#f-domain-add-btn').addEventListener('click', () => {
      const raw = domainAddInput.value.trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/.*$/, '');
      if (!raw) return;
      if (raw.includes(':')) {
        toast('域名不要带端口', 'warn');
        return;
      }
      if (!domainRe.test(raw)) {
        toast('域名格式不正确，例如 www.example.com', 'warn');
        return;
      }
      if (raw === domainInput.value.trim().toLowerCase() || aliases.includes(raw)) {
        toast('这个域名已经添加过了', 'warn');
        return;
      }
      aliases.push(raw);
      domainAddInput.value = '';
      renderDomainList();
    });
    domainAddInput.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        body.querySelector('#f-domain-add-btn').click();
      }
    });
    renderDomainList();

    const m = modal({
      title: isEdit ? `管理站点 · ${site.domain}` : '新建网站',
      size: 'wide',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: isEdit ? '保存修改' : '创建网站', variant: 'btn-primary', icon: 'check',
          onClick: async (close) => {
            const payload = {
              domain: domainInput.value.trim().toLowerCase(),
              domains: [
                domainInput.value.trim().toLowerCase(),
                ...aliases,
              ],
              root_path: rootInput.value.trim(),
              type: typeSel.value,
              proxy_to: APP_TYPES.includes(typeSel.value)
                ? body.querySelector('#f-app-proxy').value.trim()
                : body.querySelector('#f-proxy').value.trim(),
              db_container: body.querySelector('#f-db-container').value.trim(),
              db_name: body.querySelector('#f-db-name').value.trim(),
              backup_excludes: body.querySelector('#f-backup-excludes').value.split(/[\n,，]+/).map((s) => s.trim()).filter(Boolean),
              php_version: body.querySelector('#f-php')?.value || '',
              template: templateSel.value,
              rewrite: typeSel.value === 'proxy' || APP_TYPES.includes(typeSel.value) ? '' : rewriteInput.value.trim(),
              php_version: phpSel.value.startsWith('sys:') ? phpSel.value.slice(4) : phpSel.value.split('|')[0].replace(/^docker:/, ''),
              php_addr: phpSel.value.startsWith('docker:') ? phpSel.value.split('|')[1] : '',
              custom: body.querySelector('#f-custom').value,
              remark: body.querySelector('#f-remark').value.trim(),
            };
            if (!payload.domain) {
              toast('请填写域名', 'warn');
              return false;
            }
            if (!payload.root_path) {
              toast('请填写网站目录', 'warn');
              return false;
            }
            if (isEdit) {
              const res = await api.updateSite(payload);
              toast(res?.message || '站点配置已更新');
            } else {
              await api.createSite(payload);
              toast('网站创建成功');
            }
            close();
            load();
            return false;
          },
        },
      ],
    });
    body.querySelector('#f-cert-apply')?.addEventListener('click', () => { m.close(); openSiteSSLModal(site); });
    body.querySelector('#f-cert-manual')?.addEventListener('click', () => { m.close(); openManualCertModal(site); });
    body.querySelector('#f-raw-edit')?.addEventListener('click', () => { m.close(); openRawConfig(site); });
  }

  async function openSiteSSLModal(site) {
    const domains = site.domains?.length ? site.domains : [site.domain];
    let ca = '';
    let caOptions = [];
    try {
      const sslData = await api.ssl();
      ca = sslData.ca || 'letsencrypt';
      caOptions = sslData.ca_options || [];
    } catch { /* 使用默认 CA */ }
    const body = document.createElement('div');
    body.style.display = 'grid';
    body.style.gap = '12px';
    body.innerHTML = `
      <div id="site-ssl-msg" class="tiny muted"></div>
      <div class="field"><span class="label">申请域名</span>
        <div style="display:grid;gap:6px">${domains.map((d) => `<label class="checkbox"><input type="checkbox" value="${esc(d)}" checked /> ${esc(d)}</label>`).join('')}</div>
      </div>
      <label class="field"><span class="label">证书机构</span>
        <select class="select" id="site-ssl-ca">
          ${(caOptions.length ? caOptions : [{ value: 'letsencrypt', label: 'Let\'s Encrypt' }]).map((o) => `<option value="${esc(o.value || o.key || o)}" ${((o.value || o.key || o) === ca) ? 'selected' : ''}>${esc(o.label || o.value || o)}</option>`).join('')}
        </select>
      </label>
      <pre class="log-view" id="site-ssl-log" style="max-height:260px;margin:0">等待开始…</pre>`;
    const m = modal({
      title: `申请证书 · ${site.domain}`,
      size: 'wide',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '开始申请', variant: 'btn-primary', icon: 'shield',
          onClick: async () => {
            const selected = [...body.querySelectorAll('input[type=checkbox]:checked')].map((x) => x.value);
            if (selected.length !== domains.length) {
              toast('启用 HTTPS 的证书必须覆盖站点的全部域名', 'warn');
              return false;
            }
            const caSel = body.querySelector('#site-ssl-ca').value;
            const log = body.querySelector('#site-ssl-log');
            const msg = body.querySelector('#site-ssl-msg');
            msg.textContent = '正在申请，请保持页面打开…';
            log.textContent = '正在准备证书申请…';
            let stopped = false;
            const poll = setInterval(async () => {
              if (stopped) return;
              try {
                const live = await api.sslLiveLog();
                if (!stopped && live.log) {
                  log.textContent = live.log;
                  log.scrollTop = log.scrollHeight;
                }
              } catch { /* 忽略 */ }
            }, 800);
            try {
              const res = await api.issueSSL(site.domain, 'http01', caSel, site.root_path, selected);
              stopped = true;
              clearInterval(poll);
              log.textContent = res.log || '申请成功';
              msg.textContent = `证书申请成功，剩余 ${res.days_left} 天`;
              toast('证书已申请并启用 HTTPS');
              setTimeout(() => { m.close(); load(); }, 800);
            } catch (err) {
              stopped = true;
              clearInterval(poll);
              log.textContent = `${err.message}\n\n${err.data?.log || ''}`;
              msg.textContent = '申请失败';
              toast('证书申请失败', 'error');
            }
            return false;
          },
        },
      ],
    });
  }

  function openManualCertModal(site) {
    const domains = site.domains?.length ? site.domains : [site.domain];
    const body = document.createElement('div');
    body.style.display = 'grid';
    body.style.gap = '12px';
    body.innerHTML = `
      <div class="field"><span class="label">证书覆盖域名（必须全选）</span>
        <div style="display:grid;gap:6px">${domains.map((d) => `<label class="checkbox"><input type="checkbox" value="${esc(d)}" checked /> ${esc(d)}</label>`).join('')}</div>
      </div>
      <label class="field"><span class="label">证书（PEM，包含完整证书链）</span>
        <textarea class="textarea mono" id="site-cert-pem" style="min-height:150px" spellcheck="false" placeholder="-----BEGIN CERTIFICATE-----"></textarea>
      </label>
      <label class="field"><span class="label">私钥（PEM）</span>
        <textarea class="textarea mono" id="site-key-pem" style="min-height:150px" spellcheck="false" placeholder="-----BEGIN PRIVATE KEY-----"></textarea>
      </label>`;
    const m = modal({
      title: `填写证书 · ${site.domain}`,
      size: 'wide',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '保存并启用', variant: 'btn-primary', icon: 'save',
          onClick: async () => {
            const selected = [...body.querySelectorAll('input[type=checkbox]:checked')].map((x) => x.value);
            if (selected.length !== domains.length) {
              toast('证书必须覆盖站点的全部域名', 'warn');
              return false;
            }
            const cert = body.querySelector('#site-cert-pem').value.trim();
            const key = body.querySelector('#site-key-pem').value.trim();
            if (!cert || !key) {
              toast('请粘贴证书和私钥', 'warn');
              return false;
            }
            try {
              await api.importSSL(site.domain, selected, cert, key);
              toast('证书已保存并启用 HTTPS');
              m.close();
              load();
            } catch (err) {
              toast(err.message, 'error');
            }
            return false;
          },
        },
      ],
    });
  }

  async function openRawConfig(site) {
    let conf;
    try {
      conf = await api.siteConfig(site.domain);
    } catch (err) {
      toast(err.message, 'error');
      return;
    }
    const m = modal({
      title: `Nginx 配置 · ${site.domain}`,
      subtitle: conf.path,
      size: 'xwide',
      body: `<textarea class="textarea file-editor" id="raw-conf" spellcheck="false">${esc(conf.content)}</textarea>`,
      footer: [
        { label: '返回', variant: 'btn-ghost' },
        {
          label: '保存并重载', variant: 'btn-primary', icon: 'save',
          onClick: async (close) => {
            const content = m.root.querySelector('#raw-conf').value;
            await api.saveSiteConfig(site.domain, content);
            toast('配置已保存并通过 Nginx 校验');
            close();
            load();
            return false;
          },
        },
      ],
    });
  }

  async function openScan() {
    let res;
    try {
      res = await api.scanSites();
    } catch (err) {
      toast(err.message, 'error');
      return;
    }
    const items = res.items || [];
    const body = `${items.length ? `<div class="table-wrap"><table class="table">
      <thead><tr><th>域名</th><th>网站目录</th><th>状态</th><th></th></tr></thead>
      <tbody>${items.map((it) => `<tr>
        <td class="mono">${esc(it.domain)}</td>
        <td class="mono tiny">${esc(it.root || '—')}</td>
        <td>${it.enabled ? badge('启用中', 'green') : badge('已停用', 'gray')}</td>
        <td class="actions">${it.imported
          ? badge('已导入', 'gray')
          : `<button class="btn btn-ghost btn-sm" data-import="${esc(it.domain)}" data-root="${esc(it.root || '')}">导入</button>`}</td>
      </tr>`).join('')}</tbody>
    </table></div>` : emptyState({ iconName: 'search', title: '没有扫描到其他站点' })}`;
    const m = modal({ title: '扫描已有站点', size: 'wide', body, footer: [{ label: '关闭', variant: 'btn-ghost' }] });
    m.root.querySelectorAll('[data-import]').forEach((b) => b.addEventListener('click', async () => {
      try {
        await api.importSite(b.dataset.import, b.dataset.root);
        toast('已导入站点');
        b.replaceWith(document.createTextNode('已导入'));
        load();
      } catch (err) {
        toast(err.message, 'error');
      }
    }));
  }

  ctx.onCleanup(() => { data = null; });
  await load();
}

function noticeHtml(type, html) {
  return `<div class="notice ${type}">${icon(type === 'danger' ? 'alert' : 'info', 18)}<div>${html}</div></div>`;
}

export { noticeHtml };

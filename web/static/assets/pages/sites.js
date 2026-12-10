// 网站管理：一键建站、Nginx 配置可视化与校验、启停、导入已有站点

import { api } from '../api.js';
import {
  esc, icon, fmtBytes, toast, modal, confirmDialog, dropdown, emptyState, badge,
} from '../ui.js';

let data = null;

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>网站</h2>
          <p>填个域名、选个目录，面板自动生成 Nginx 配置并做语法校验，改坏了会自动回滚。</p>
        </div>
        <div class="actions">
          <button class="btn btn-ghost" id="site-scan">${icon('search', 15)} 扫描已有站点</button>
          <button class="btn btn-ghost" id="site-refresh">${icon('refresh', 15)} 刷新</button>
          <button class="btn btn-primary" id="site-create">${icon('plus', 15)} 新建网站</button>
        </div>
      </div>
      <div id="site-notice"></div>
      <div id="site-list"><div class="grid grid-auto">
        ${Array.from({ length: 3 }).map(() => '<div class="card"><div class="card-body"><div class="skeleton" style="height:110px"></div></div></div>').join('')}
      </div></div>
    </div>`;

  document.getElementById('site-refresh').addEventListener('click', () => load(true));
  document.getElementById('site-scan').addEventListener('click', openScan);
  document.getElementById('site-create').addEventListener('click', () => {
    if (!data?.nginx?.installed) {
      toast('需要先安装 Nginx 才能建站', 'warn');
      return;
    }
    openSiteModal(null);
  });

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
      box.innerHTML = noticeHtml('warn', `未检测到 Nginx。安装后才能建站：<code>apt install -y nginx</code>（Debian/Ubuntu）或 <code>dnf install -y nginx</code>（Rocky/AlmaLinux/CentOS）。`);
      document.getElementById('site-create').disabled = true;
      return;
    }
    document.getElementById('site-create').disabled = false;
    if (n.test_error) {
      box.innerHTML = noticeHtml('danger', `Nginx 配置检查未通过，新改动可能无法生效：<br><span class="mono tiny">${esc(n.test_error)}</span>`);
      return;
    }
    if (!n.running) {
      box.innerHTML = noticeHtml('warn', 'Nginx 已安装但当前没有运行。可以到「进程与服务」里启动 Nginx，或执行 <code>systemctl start nginx</code>。');
      return;
    }
    box.innerHTML = '';
  }

  function renderList() {
    const box = document.getElementById('site-list');
    const sites = data?.sites || [];
    if (!sites.length) {
      box.innerHTML = emptyState({
        iconName: 'globe', title: '还没有网站',
        desc: data?.nginx?.installed
          ? '点击右上角「新建网站」，填入域名和目录，一分钟完成建站。'
          : '先安装 Nginx，然后就可以在面板里一键建站了。',
        action: data?.nginx?.installed
          ? '<button class="btn btn-primary" id="empty-create">新建第一个网站</button>'
          : '',
      });
      box.querySelector('#empty-create')?.addEventListener('click', () => openSiteModal(null));
      return;
    }
    box.innerHTML = `<div class="grid grid-auto">${sites.map(siteCard).join('')}</div>`;
    box.querySelectorAll('[data-manage]').forEach((b) => b.addEventListener('click', () => {
      const site = sites.find((s) => s.domain === b.dataset.manage);
      if (site) openSiteModal(site);
    }));
    box.querySelectorAll('[data-toggle]').forEach((b) => b.addEventListener('click', () => toggleSite(b)));
    box.querySelectorAll('[data-del]').forEach((b) => b.addEventListener('click', () => {
      const site = sites.find((s) => s.domain === b.dataset.del);
      if (site) deleteSite(site);
    }));
  }

  function siteCard(site) {
    const running = site.enabled && site.enabled_now;
    const badges = [
      running ? badge('运行中', 'green', true) : badge('已停用', 'gray'),
      site.ssl ? badge('HTTPS', 'blue') : badge('未启用 SSL', 'amber'),
      site.type === 'php' ? badge(`PHP ${site.php_version || ''}`.trim(), 'gray') : '',
      site.type === 'proxy' ? badge('反向代理', 'gray') : '',
      site.imported ? badge('导入（只读）', 'gray') : '',
      site.config_exists ? '' : badge('配置缺失', 'red'),
    ].filter(Boolean).join('');
    return `<div class="card site-card">
      <div class="head">
        <div class="globe">${icon('globe', 20)}</div>
        <div class="grow">
          <h4>${esc(site.domain)}</h4>
          <div class="path">${esc(site.root_path)}</div>
        </div>
        <a class="btn-icon" href="${site.ssl ? 'https' : 'http'}://${esc(site.domain)}" target="_blank" rel="noreferrer" title="打开网站">${icon('external', 16)}</a>
      </div>
      <div class="foot">
        ${badges}
        ${site.cert_days >= 0 ? `<span class="tiny ${site.cert_days < 7 ? 'warn-text' : 'muted'}">证书 ${site.cert_days} 天</span>` : ''}
        <span class="right">
          ${site.imported
            ? `<span class="tiny muted">原配置由外部管理，面板只读</span>`
            : `<button class="btn btn-ghost btn-sm" data-manage="${esc(site.domain)}">${icon('settings', 14)} 管理</button>
               <button class="btn-icon" data-toggle="${esc(site.domain)}" title="${site.enabled ? '停用' : '启用'}">${icon(site.enabled ? 'pause' : 'play', 15)}</button>
               <button class="btn-icon danger" data-del="${esc(site.domain)}" title="删除">${icon('trash', 15)}</button>`}
        </span>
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
      ${noticeHtml('warn', `将删除 <strong>${esc(site.domain)}</strong> 的 Nginx 配置，网站会立即无法访问。`)}
      <label class="checkbox"><input type="checkbox" id="del-root" /> 同时删除网站目录 ${esc(site.root_path)}（不可恢复）</label>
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

  function openSiteModal(site) {
    const isEdit = !!site;
    const templates = data?.templates || [];
    const phpVersions = data?.nginx?.php_versions || [];
    const phpRuntimes = data?.php_runtimes || [];
    const phpOptions = [
      `<option value="sys:">系统默认（未检测到也可手动填 127.0.0.1:9000）</option>`,
      ...phpVersions.map((v) => `<option value="sys:${esc(v)}">PHP ${esc(v)}（系统）</option>`),
      ...phpRuntimes.map((rt) => `<option value="docker:${esc(rt.version)}|${esc(rt.addr)}">PHP ${esc(rt.version)}（Docker :${rt.port}）</option>`),
    ].join('');
    const body = document.createElement('div');
    body.innerHTML = `
      <div class="form-grid">
        <label class="field span-2"><span class="label">域名</span>
          <input class="input" id="f-domain" placeholder="example.com" value="${esc(site?.domain || '')}" ${isEdit ? 'disabled' : ''} />
          <span class="hint">不要带 http:// 或路径。域名需要先解析到这台服务器的公网 IP。</span>
        </label>
        <label class="field span-2"><span class="label">网站目录</span>
          <input class="input mono" id="f-root" placeholder="${esc((data?.web_root || '/www/wwwroot') + '/example.com')}" value="${esc(site?.root_path || '')}" />
          <span class="hint">不存在会自动创建。程序文件上传到这个目录即可。</span>
        </label>
        <label class="field"><span class="label">网站类型</span>
          <select class="select" id="f-type">
            <option value="static">静态网站（HTML / Vue / React）</option>
            <option value="php">PHP 网站（WordPress / ThinkPHP）</option>
            <option value="proxy">反向代理（Node / Java / Python 服务）</option>
          </select>
        </label>
        <label class="field"><span class="label">伪静态规则</span>
          <select class="select" id="f-template">
            ${templates.map((t) => `<option value="${esc(t.key)}" title="${esc(t.desc)}">${esc(t.label)}</option>`).join('')}
          </select>
        </label>
        <label class="field span-2" id="f-rewrite-wrap"><span class="label">规则内容（可编辑）
          <button class="btn btn-ghost btn-sm" type="button" id="f-rewrite-reset">恢复模板</button></span>
          <textarea class="textarea mono" id="f-rewrite" style="min-height:130px" spellcheck="false" placeholder="try_files $uri $uri/ /index.php?$args;"></textarea>
          <span class="hint">这里的规则会插入 <code>location / { ... }</code>。切换模板会重新填充，也可以直接改成自己的规则。</span>
        </label>
        <label class="field" id="f-proxy-wrap" style="display:none"><span class="label">转发地址</span>
          <input class="input mono" id="f-proxy" placeholder="http://127.0.0.1:3000" value="${esc(site?.proxy_to || '')}" />
          <span class="hint">网站收到的请求会转发给这个本地服务</span>
        </label>
        <label class="field" id="f-php-wrap" style="display:none"><span class="label">PHP 版本</span>
          <select class="select" id="f-php">
            ${phpOptions}
          </select>
          <span class="hint">Docker 版本由「应用商店 → PHP」安装，端口只监听 127.0.0.1。</span>
        </label>
        <label class="field span-2"><span class="label">备注（可选）</span>
          <input class="input" id="f-remark" placeholder="例如：公司官网" value="${esc(site?.remark || '')}" />
        </label>
        <label class="field span-2"><span class="label">自定义 Nginx 配置（可选，高级）</span>
          <textarea class="textarea mono" id="f-custom" style="min-height:110px" spellcheck="false" placeholder="location /api/ { proxy_pass http://127.0.0.1:8080; }">${esc(site?.custom || '')}</textarea>
          <span class="hint">会原样插入 server 块内。保存前面板会执行 nginx -t，配置有误会自动回滚。</span>
        </label>
      </div>
      ${isEdit && site.ssl ? noticeHtml('info', '该站点已启用 HTTPS。证书由「SSL 证书」页面管理，续签后会自动重载 Nginx。') : ''}`;
    body.querySelector('#f-type').value = site?.type || 'static';
    const phpSel = body.querySelector('#f-php');
    const wantedPHP = site?.php_addr
      ? `docker:${site.php_version || ''}|${site.php_addr}`
      : `sys:${site?.php_version || ''}`;
    phpSel.value = wantedPHP || 'sys:';
    if (phpSel.value !== wantedPHP && site?.php_addr) {
      const opt = document.createElement('option');
      opt.value = wantedPHP;
      opt.textContent = `PHP ${site.php_version || ''}（Docker ${site.php_addr}）`;
      phpSel.appendChild(opt);
      phpSel.value = wantedPHP;
    }
    const templateSel = body.querySelector('#f-template');
    const rewriteInput = body.querySelector('#f-rewrite');
    const rewriteWrap = body.querySelector('#f-rewrite-wrap');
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

    const typeSel = body.querySelector('#f-type');
    const proxyWrap = body.querySelector('#f-proxy-wrap');
    const phpWrap = body.querySelector('#f-php-wrap');
    const syncType = () => {
      const t = typeSel.value;
      proxyWrap.style.display = t === 'proxy' ? '' : 'none';
      phpWrap.style.display = t === 'php' ? '' : 'none';
      rewriteWrap.style.display = t === 'proxy' ? 'none' : '';
    };
    typeSel.addEventListener('change', syncType);
    syncType();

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

    const m = modal({
      title: isEdit ? `管理站点 · ${site.domain}` : '新建网站',
      subtitle: isEdit ? '修改后会自动校验并重载 Nginx' : '填好域名和目录，剩下的交给面板',
      size: 'wide',
      body,
      footer: [
        ...(isEdit ? [{
          label: '编辑配置文件', icon: 'code', variant: 'btn-ghost',
          onClick: () => { m.close(); openRawConfig(site); return false; },
        }] : []),
        { label: '取消', variant: 'btn-ghost' },
        {
          label: isEdit ? '保存修改' : '创建网站', variant: 'btn-primary', icon: 'check',
          onClick: async (close) => {
            const payload = {
              domain: domainInput.value.trim().toLowerCase(),
              root_path: rootInput.value.trim(),
              type: typeSel.value,
              proxy_to: body.querySelector('#f-proxy').value.trim(),
              php_version: body.querySelector('#f-php')?.value || '',
              template: templateSel.value,
              rewrite: typeSel.value === 'proxy' ? '' : rewriteInput.value.trim(),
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
            if (isEdit) await api.updateSite(payload);
            else await api.createSite(payload);
            toast(isEdit ? '站点配置已更新' : '网站创建成功');
            close();
            load();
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
    const body = `<div class="notice">${icon('info', 18)}<div>
      扫描到 ${items.length} 个已有站点配置。导入后可在面板里统一管理（不会修改现有配置）。
    </div></div>
    ${items.length ? `<div class="table-wrap"><table class="table">
      <thead><tr><th>域名</th><th>网站目录</th><th>状态</th><th></th></tr></thead>
      <tbody>${items.map((it) => `<tr>
        <td class="mono">${esc(it.domain)}</td>
        <td class="mono tiny">${esc(it.root || '—')}</td>
        <td>${it.enabled ? badge('启用中', 'green') : badge('已停用', 'gray')}</td>
        <td class="actions">${it.imported
          ? badge('已导入', 'gray')
          : `<button class="btn btn-ghost btn-sm" data-import="${esc(it.domain)}" data-root="${esc(it.root || '')}">导入</button>`}</td>
      </tr>`).join('')}</tbody>
    </table></div>` : emptyState({ iconName: 'search', title: '没有扫描到其他站点', desc: 'Nginx 配置目录里没有找到可导入的 server 配置。' })}`;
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

// 设置：账号安全、面板信息、证书机构、平台绑定

import { api } from '../api.js';
import {
  esc, icon, fmtDate, toast, modal, badge,
} from '../ui.js';

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>设置</h2>
          <p>面板的基础信息、证书机构与账号安全。修改面板名称后刷新页面即可看到新标题。</p>
        </div>
      </div>
      <div id="set-notice"></div>
      <div class="grid grid-2">
        <div class="card">
          <div class="card-head"><div><h3>账号安全</h3><div class="sub">修改登录密码</div></div></div>
          <div class="card-body">
            <form id="pwd-form" class="grid" style="gap:14px">
              <label class="field"><span class="label">当前密码</span>
                <input class="input" type="password" id="pwd-old" autocomplete="current-password" required /></label>
              <label class="field"><span class="label">新密码</span>
                <input class="input" type="password" id="pwd-new" autocomplete="new-password" minlength="8" required />
                <span class="hint">至少 8 位，不要使用 admin、12345678 等常见密码</span></label>
              <label class="field"><span class="label">确认新密码</span>
                <input class="input" type="password" id="pwd-new2" autocomplete="new-password" required /></label>
              <div><button class="btn btn-primary" type="submit" id="pwd-save">${icon('key', 15)} 修改密码</button></div>
            </form>
          </div>
        </div>

        <div class="card">
          <div class="card-head"><div><h3>面板信息</h3><div class="sub">当前运行状态</div></div></div>
          <div class="card-body"><dl class="kv" id="info-kv">正在读取…</dl></div>
        </div>
      </div>

      <div class="card">
        <div class="card-head"><div><h3>基础设置</h3><div class="sub">修改后立即生效</div></div></div>
        <div class="card-body">
          <div class="form-grid">
            <label class="field"><span class="label">面板名称</span>
              <input class="input" id="set-name" maxlength="20" placeholder="你好面板" />
              <span class="hint">显示在浏览器标题和登录页</span></label>
            <label class="field"><span class="label">证书联系邮箱</span>
              <input class="input" id="set-email" type="email" placeholder="you@example.com" />
              <span class="hint">申请免费证书时使用，ZeroSSL 必须填写</span></label>
            <label class="field"><span class="label">证书机构</span>
              <select class="select" id="set-ca">
                <option value="letsencrypt">Let's Encrypt（推荐）</option>
                <option value="zerossl">ZeroSSL</option>
                <option value="buypass">Buypass</option>
                <option value="google">Google Trust Services</option>
              </select></label>
            <div class="field">
              <span class="label">操作</span>
              <button class="btn btn-primary" id="set-save">${icon('save', 15)} 保存设置</button>
            </div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <div><h3>平台绑定（可选）</h3><div class="sub">只有你自己部署了平台端时才需要填写</div></div>
          <div class="card-actions" id="platform-badge"></div>
        </div>
        <div class="card-body">
          <div class="notice">${icon('info', 18)}<div>
            填写平台地址和激活 Token 后，面板会每 5 分钟向平台发送一次心跳（主机名、版本、IP、运行时长），
            用于在平台侧展示服务器在线状态。<strong>不会上传文件、命令、日志或任何凭证。</strong>
            留空则完全本地运行。
          </div></div>
          <div class="form-grid" style="margin-top:14px">
            <label class="field"><span class="label">平台地址</span>
              <input class="input" id="set-platform" placeholder="https://panel.example.com" /></label>
            <label class="field"><span class="label">激活 Token</span>
              <input class="input" id="set-token" placeholder="留空则不修改" autocomplete="off" /></label>
            <div class="field span-2">
              <span class="label">操作</span>
              <button class="btn btn-primary" id="platform-save">${icon('link', 15)} 保存并绑定</button>
            </div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head"><div><h3>安全建议</h3><div class="sub">花一分钟，少很多坑</div></div></div>
        <div class="card-body">
          <div class="list">
            <div class="list-row"><span class="icon">${icon('shield', 15)}</span>
              <div class="meta"><strong>使用强密码，并只为面板开放必要端口</strong><span>建议在云厂商安全组里限制面板端口的来源 IP，只允许你自己的网络访问。</span></div></div>
            <div class="list-row"><span class="icon">${icon('lock', 15)}</span>
              <div class="meta"><strong>优先使用 HTTPS 访问</strong><span>面板默认生成自签证书；也可以把域名证书配置到 config.json 的 tls 段。</span></div></div>
            <div class="list-row"><span class="icon">${icon('key', 15)}</span>
              <div class="meta"><strong>不要与他人共用管理员账号</strong><span>当前版本为单管理员模式，多人协作将在后续版本提供。</span></div></div>
            <div class="list-row"><span class="icon">${icon('file-text', 15)}</span>
              <div class="meta"><strong>定期查看操作审计</strong><span>在「日志 → 操作审计」里可以查看登录、删除、改配置等敏感操作记录。</span></div></div>
          </div>
        </div>
      </div>
    </div>`;

  const data = await api.settings();
  document.getElementById('info-kv').innerHTML = [
    ['面板名称', data.panel_name],
    ['版本', data.version],
    ['监听地址', data.listen],
    ['数据目录', data.data_dir],
    ['网站根目录', data.web_root],
    ['HTTPS', data.tls_mode === 'off' ? '未启用' : data.tls_mode === 'selfsigned' ? '自签证书' : '自定义证书'],
    ['安装时间', data.installed_at ? fmtDate(data.installed_at) : '—'],
    ['会话有效期', `${data.session_hours} 小时`],
    ['acme.sh', data.acme_path || '未安装'],
  ].map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v ?? '—')}</dd>`).join('');

  document.getElementById('set-name').value = data.panel_name || '';
  document.getElementById('set-email').value = data.acme_email || '';
  document.getElementById('set-ca').value = data.acme_ca || 'letsencrypt';
  document.getElementById('set-platform').value = data.platform_url || '';
  document.getElementById('set-token').value = data.platform_token_masked || '';
  document.getElementById('platform-badge').innerHTML = data.platform_bound
    ? badge('已激活', 'green', true) : badge('未绑定', 'gray');

  document.getElementById('pwd-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const oldPwd = document.getElementById('pwd-old').value;
    const newPwd = document.getElementById('pwd-new').value;
    const new2 = document.getElementById('pwd-new2').value;
    if (newPwd !== new2) {
      toast('两次输入的新密码不一致', 'warn');
      return;
    }
    try {
      await api.changePassword(oldPwd, newPwd);
      toast('密码已更新，其他设备需要重新登录');
      document.getElementById('pwd-form').reset();
    } catch (err) {
      toast(err.message, 'error');
    }
  });

  document.getElementById('set-save').addEventListener('click', async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      await api.saveSettings({
        panel_name: document.getElementById('set-name').value.trim(),
        acme_email: document.getElementById('set-email').value.trim(),
        acme_ca: document.getElementById('set-ca').value,
      });
      toast('设置已保存');
      const name = document.getElementById('set-name').value.trim();
      document.querySelector('.brand-name').textContent = name;
      document.title = `设置 · ${name}`;
      ctx.meta.panel_name = name;
    } catch (err) {
      toast(err.message, 'error');
    } finally {
      btn.disabled = false;
    }
  });

  document.getElementById('platform-save').addEventListener('click', async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      await api.saveSettings({
        platform_url: document.getElementById('set-platform').value.trim(),
        platform_token: document.getElementById('set-token').value.trim(),
      });
      toast('平台设置已保存，稍后会尝试激活');
    } catch (err) {
      toast(err.message, 'error');
    } finally {
      btn.disabled = false;
    }
  });
}

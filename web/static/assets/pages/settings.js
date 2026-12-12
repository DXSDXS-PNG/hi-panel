// 设置：账号安全、面板信息、证书机构、平台绑定

import { api } from '../api.js';
import {
  esc, icon, fmtDate, toast, modal, badge, confirmDialog,
} from '../ui.js';

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div id="set-notice"></div>
      <div class="grid grid-2">
        <div class="card">
          <div class="card-head"><div><h3>账号安全</h3></div></div>
          <div class="card-body">
            <form id="pwd-form" class="grid" style="gap:14px">
              <label class="field"><span class="label">当前密码</span>
                <input class="input" type="password" id="pwd-old" autocomplete="current-password" required /></label>
              <label class="field"><span class="label">新密码</span>
                <input class="input" type="password" id="pwd-new" autocomplete="new-password" minlength="8" required /></label>
              <label class="field"><span class="label">确认新密码</span>
                <input class="input" type="password" id="pwd-new2" autocomplete="new-password" required /></label>
              <div><button class="btn btn-primary" type="submit" id="pwd-save">${icon('key', 15)} 修改密码</button></div>
            </form>
          </div>
        </div>

        <div class="card">
          <div class="card-head"><div><h3>面板信息</h3></div></div>
          <div class="card-body"><dl class="kv" id="info-kv"></dl></div>
        </div>
      </div>

      <div class="grid grid-2">
        <div class="card">
          <div class="card-head"><div><h3>两步验证</h3></div><div id="twofa-badge"></div></div>
          <div class="card-body">
            <div id="twofa-desc" class="tiny muted" style="margin-bottom:12px"></div>
            <div class="actions" style="display:flex;gap:8px;flex-wrap:wrap">
              <button class="btn btn-primary" id="twofa-toggle">启用两步验证</button>
              <button class="btn btn-ghost" id="twofa-recovery" hidden>重新生成恢复码</button>
            </div>
            <div id="twofa-recovery-count" class="tiny muted" style="margin-top:10px"></div>
          </div>
        </div>

        <div class="card">
          <div class="card-head"><div><h3>访问控制</h3></div></div>
          <div class="card-body grid" style="gap:12px">
            <label class="field"><span class="label">IP 白名单（每行一个 IP 或 CIDR，留空不限制）</span>
              <textarea class="textarea mono" id="sec-ips" style="min-height:90px" spellcheck="false" placeholder="1.2.3.4&#10;10.0.0.0/8"></textarea></label>
            <label class="field"><span class="label">安全入口路径（留空关闭）</span>
              <input class="input mono" id="sec-path" placeholder="例如 mypanel-7x2k" /></label>
            <div class="tiny muted" id="sec-current"></div>
            <div><button class="btn btn-primary" id="sec-save">${icon('save', 15)} 保存访问控制</button></div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head"><div><h3>登录设备</h3></div><button class="btn btn-ghost btn-sm" id="sessions-refresh">${icon('refresh', 13)} 刷新</button></div>
        <div id="sessions-list"></div>
      </div>

      <div class="card">
        <div class="card-head"><div><h3>基础设置</h3></div></div>
        <div class="card-body">
          <div class="form-grid">
            <label class="field"><span class="label">面板名称</span>
              <input class="input" id="set-name" maxlength="20" placeholder="你好面板" /></label>
            <label class="field"><span class="label">证书联系邮箱</span>
              <input class="input" id="set-email" type="email" placeholder="you@example.com" /></label>
            <label class="field"><span class="label">证书机构</span>
              <select class="select" id="set-ca">
                <option value="letsencrypt">Let's Encrypt</option>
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
        <div class="card-head"><div><h3>AI 助手</h3></div><div id="ai-badge"></div></div>
        <div class="card-body">
          <div class="form-grid">
            <label class="field"><span class="label">接口地址</span>
              <input class="input mono" id="set-ai-base" placeholder="https://api.deepseek.com" /></label>
            <label class="field"><span class="label">模型</span>
              <input class="input mono" id="set-ai-model" placeholder="deepseek-chat" /></label>
            <label class="field"><span class="label">服务器 IP</span>
              <input class="input mono" id="set-ai-ip" /></label>
            <label class="field"><span class="label">登录账号</span>
              <input class="input mono" id="set-ai-user" /></label>
            <label class="field"><span class="label">SSH 端口</span>
              <input class="input mono" id="set-ai-port" type="number" min="1" max="65535" value="22" /></label>
            <label class="field"><span class="label">SSH 密码（仅本地保存）</span>
              <input class="input mono" type="password" id="set-ai-pass" placeholder="留空不修改" autocomplete="new-password" /></label>
            <label class="field span-2"><span class="label">DeepSeek API Key</span>
              <input class="input mono" type="password" id="set-ai-key" placeholder="sk-..." autocomplete="off" /></label>
            <label class="checkbox span-2"><input type="checkbox" id="set-ai-enabled" /> 启用 AI 助手</label>
            <div class="tiny muted span-2">SSH 密码仅保存在面板本地，不会发送给 AI。</div>
            <div class="field span-2" style="display:flex;gap:8px;flex-wrap:wrap">
              <button class="btn btn-primary" id="ai-save">${icon('save', 15)} 保存 AI 设置</button>
              <button class="btn btn-ghost" id="ai-test">测试连接</button>
              <button class="btn btn-ghost" id="ai-clear">清除 Key</button>
            </div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <div><h3>平台绑定（可选）</h3></div>
          <div class="card-actions" id="platform-badge"></div>
        </div>
        <div class="card-body">
          <div class="form-grid">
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

      </div>
    </div>`;

  const data = await api.settings();
  const [me, sec] = await Promise.all([
    api.me().catch(() => null),
    api.security().catch(() => null),
  ]);
  let twofa = !!me?.user?.twofa;
  let recoveryLeft = me?.user?.recovery_left || 0;
  const renderTwoFA = () => {
    document.getElementById('twofa-badge').innerHTML = twofa ? badge('已启用', 'green') : badge('未启用', 'gray');
    document.getElementById('twofa-desc').textContent = twofa
      ? '登录时需要输入验证器中的 6 位验证码或恢复码。'
      : '启用后登录需要输入验证器中的 6 位验证码。';
    document.getElementById('twofa-toggle').textContent = twofa ? '关闭两步验证' : '启用两步验证';
    const recoveryBtn = document.getElementById('twofa-recovery');
    recoveryBtn.hidden = !twofa;
    document.getElementById('twofa-recovery-count').textContent = twofa ? `剩余恢复码：${recoveryLeft} 个` : '';
  };
  const showRecoveryCodes = (codes) => {
    const text = (codes || []).join('\n');
    const cm = modal({
      title: '恢复码',
      body: `<pre class="log-view" style="max-height:260px">${esc(text)}</pre>`,
      footer: [{ label: '我已保存', variant: 'btn-primary' }],
    });
    cm.root.querySelector('.log-view')?.addEventListener('click', () => {
      navigator.clipboard?.writeText(text).then(() => toast('已复制恢复码')).catch(() => {});
    });
  };
  renderTwoFA();
  if (sec) {
    document.getElementById('sec-ips').value = (sec.allowed_ips || []).join('\n');
    document.getElementById('sec-path').value = sec.security_path || '';
    document.getElementById('sec-current').textContent = `当前访问 IP：${sec.current_ip || '—'}`;
  }
  let oldPath = sec?.security_path || '';

  document.getElementById('twofa-toggle').addEventListener('click', async () => {
    if (twofa) {
      const body = document.createElement('div');
      body.innerHTML = `<div class="form-grid">
        <label class="field span-2"><span class="label">登录密码</span><input class="input" type="password" id="tf-pass" /></label>
        <label class="field span-2"><span class="label">验证码或恢复码</span><input class="input mono" id="tf-code" /></label>
      </div>`;
      const m = modal({
        title: '关闭两步验证',
        body,
        footer: [
          { label: '取消', variant: 'btn-ghost' },
          {
            label: '关闭', variant: 'btn-danger',
            onClick: async () => {
              try {
                await api.totpDisable(body.querySelector('#tf-pass').value, body.querySelector('#tf-code').value.trim());
                twofa = false;
                renderTwoFA();
                toast('两步验证已关闭');
                m.close();
              } catch (err) {
                toast(err.message, 'error');
              }
              return false;
            },
          },
        ],
      });
      return;
    }
    let setup;
    try {
      setup = await api.totpSetup();
    } catch (err) {
      toast(err.message, 'error');
      return;
    }
    const body = document.createElement('div');
    body.innerHTML = `<div class="form-grid">
      <label class="field span-2"><span class="label">密钥</span><input class="input mono" value="${esc(setup.secret)}" readonly /></label>
      <label class="field span-2"><span class="label">otpauth URI</span><input class="input mono" value="${esc(setup.uri)}" readonly /></label>
      <label class="field span-2"><span class="label">验证器中的 6 位验证码</span><input class="input mono" id="tf-enable-code" inputmode="numeric" /></label>
    </div>`;
    const m = modal({
      title: '启用两步验证',
      size: 'wide',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '启用', variant: 'btn-primary',
          onClick: async () => {
            try {
              const res = await api.totpEnable(body.querySelector('#tf-enable-code').value.trim());
              twofa = true;
              recoveryLeft = (res.recovery_codes || []).length;
              renderTwoFA();
              m.close();
              showRecoveryCodes(res.recovery_codes || []);
              toast('两步验证已启用');
            } catch (err) {
              toast(err.message, 'error');
            }
            return false;
          },
        },
      ],
    });
  });

  document.getElementById('twofa-recovery').addEventListener('click', () => {
    const body = document.createElement('div');
    body.innerHTML = `<div class="form-grid">
      <label class="field span-2"><span class="label">登录密码</span><input class="input" type="password" id="tr-pass" /></label>
      <label class="field span-2"><span class="label">验证码或恢复码</span><input class="input mono" id="tr-code" /></label>
    </div>`;
    const m = modal({
      title: '重新生成恢复码',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '生成', variant: 'btn-primary',
          onClick: async () => {
            try {
              const res = await api.totpRecovery(body.querySelector('#tr-pass').value, body.querySelector('#tr-code').value.trim());
              recoveryLeft = res.recovery_left || (res.recovery_codes || []).length;
              renderTwoFA();
              m.close();
              showRecoveryCodes(res.recovery_codes || []);
              toast('恢复码已重新生成，旧恢复码全部失效');
            } catch (err) {
              toast(err.message, 'error');
            }
            return false;
          },
        },
      ],
    });
  });

  document.getElementById('sec-save').addEventListener('click', async () => {
    const ips = document.getElementById('sec-ips').value.split(/[\s,，]+/).map((s) => s.trim()).filter(Boolean);
    const path = document.getElementById('sec-path').value.trim();
    try {
      const res = await api.saveSecurity({ allowed_ips: ips, security_path: path });
      toast('访问控制已保存');
      if (res.security_path !== oldPath) {
        oldPath = res.security_path;
        location.href = res.entry_url || '/';
      }
    } catch (err) {
      toast(err.message, 'error');
    }
  });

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

  const aiKey = document.getElementById('set-ai-key');
  document.getElementById('set-ai-base').value = data.ai_base_url || 'https://api.deepseek.com';
  document.getElementById('set-ai-model').value = data.ai_model || 'deepseek-chat';
  document.getElementById('set-ai-ip').value = '';
  document.getElementById('set-ai-user').value = '';
  document.getElementById('set-ai-port').value = data.ai_ssh_port || 22;
  document.getElementById('set-ai-pass').placeholder = data.ai_server_password_set ? '已配置，留空不修改' : '留空不修改';
  document.getElementById('set-ai-enabled').checked = !!data.ai_enabled;
  let aiHasKey = !!data.ai_has_key;
  aiKey.value = aiHasKey ? (data.ai_api_key_masked || '') : '';
  aiKey.placeholder = aiHasKey ? '已配置，留空不修改' : 'sk-...';
  const renderAIBadge = () => {
    const enabled = document.getElementById('set-ai-enabled').checked;
    document.getElementById('ai-badge').innerHTML = aiHasKey
      ? badge(enabled ? '已启用' : '已配置 · 未启用', enabled ? 'green' : 'gray', enabled)
      : badge('未配置', 'gray');
  };
  renderAIBadge();

  const saveAI = async (clear = false) => {
    const payload = {
      ai_enabled: document.getElementById('set-ai-enabled').checked,
      ai_base_url: document.getElementById('set-ai-base').value.trim(),
      ai_model: document.getElementById('set-ai-model').value.trim(),
      ai_server_ip: document.getElementById('set-ai-ip').value.trim(),
      ai_ssh_port: Number(document.getElementById('set-ai-port').value) || 22,
      ai_server_password: document.getElementById('set-ai-pass').value,
    };
    const serverIP = document.getElementById('set-ai-ip').value.trim();
    const serverUser = document.getElementById('set-ai-user').value.trim();
    if (serverIP) payload.ai_server_ip = serverIP;
    if (serverUser) payload.ai_server_user = serverUser;
    if (clear) payload.ai_clear_key = true;
    else payload.ai_api_key = aiKey.value.trim();
    await api.saveSettings(payload);
    if (clear) {
      aiHasKey = false;
      aiKey.value = '';
    } else if (aiKey.value.trim() && !aiKey.value.includes('***')) {
      aiHasKey = true;
    }
    aiKey.placeholder = aiHasKey ? '已配置，留空不修改' : 'sk-...';
    renderAIBadge();
  };
  document.getElementById('ai-save').addEventListener('click', async () => {
    try {
      await saveAI();
      toast('AI 设置已保存');
    } catch (err) {
      toast(err.message, 'error');
    }
  });
  document.getElementById('ai-test').addEventListener('click', async () => {
    try {
      await saveAI();
      const res = await api.testAI();
      toast(`AI 接口连接成功${res.model ? ` · ${res.model}` : ''}`);
    } catch (err) {
      toast(err.message, 'error');
    }
  });
  document.getElementById('ai-clear').addEventListener('click', async () => {
    const ok = await confirmDialog({
      title: '清除 DeepSeek Key',
      message: '清除后 AI 助手将无法调用接口。',
      confirmText: '清除',
    });
    if (!ok) return;
    try {
      await saveAI(true);
      toast('已清除 AI Key');
    } catch (err) {
      toast(err.message, 'error');
    }
  });

  const loadSessions = async () => {
    const box = document.getElementById('sessions-list');
    try {
      const res = await api.sessions();
      const items = res.sessions || [];
      box.innerHTML = `<div class="table-wrap"><table class="table">
        <thead><tr><th>IP</th><th class="hide-sm">浏览器</th><th class="hide-sm">最后活动</th><th></th></tr></thead>
        <tbody>${items.map((s) => `<tr>
          <td class="mono tiny">${esc(s.ip || '—')} ${s.current ? badge('当前', 'blue') : ''}</td>
          <td class="hide-sm tiny muted">${esc((s.ua || '—').slice(0, 60))}</td>
          <td class="hide-sm tiny muted">${s.last_seen ? fmtDate(s.last_seen) : '—'}</td>
          <td><div class="actions"><button class="btn btn-ghost btn-sm" data-session="${esc(s.id)}">${s.current ? '退出当前' : '下线'}</button></div></td>
        </tr>`).join('')}</tbody>
      </table></div>
      <div class="tiny muted" style="padding:10px 14px">空闲 ${res.idle_minutes || 0} 分钟后自动退出</div>`;
      box.querySelectorAll('[data-session]').forEach((b) => {
        b.addEventListener('click', async () => {
          const ok = await confirmDialog({ title: '下线会话', message: '确认让该会话退出登录？', confirmText: '下线' });
          if (!ok) return;
          try {
            const r = await api.revokeSession(b.dataset.session);
            if (r.self) {
              location.reload();
              return;
            }
            toast('会话已下线');
            loadSessions();
          } catch (err) {
            toast(err.message, 'error');
          }
        });
      });
    } catch (err) {
      box.innerHTML = `<div style="padding:16px"><div class="notice danger">${esc(err.message)}</div></div>`;
    }
  };
  document.getElementById('sessions-refresh').addEventListener('click', loadSessions);
  loadSessions();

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

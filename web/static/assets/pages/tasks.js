// 计划任务：可视化编辑 crontab（写入 /etc/cron.d/hello-panel）

import { api } from '../api.js';
import {
  esc, icon, toast, modal, confirmDialog, emptyState, badge,
} from '../ui.js';

let data = null;

const PRESETS = [
  { label: '每 5 分钟执行', cron: '*/5 * * * *' },
  { label: '每小时执行', cron: '0 * * * *' },
  { label: '每天 03:00 执行', cron: '0 3 * * *' },
  { label: '每周一 09:00 执行', cron: '0 9 * * 1' },
  { label: '每月 1 日 04:00 执行', cron: '0 4 1 * *' },
];

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>计划任务</h2>
          <p>让服务器按固定时间自动执行命令，例如备份数据库、清理日志、定时重启服务。</p>
        </div>
        <div class="actions">
          <button class="btn btn-ghost" id="task-refresh">${icon('refresh', 15)} 刷新</button>
          <button class="btn btn-primary" id="task-create">${icon('plus', 15)} 新建任务</button>
        </div>
      </div>
      <div class="notice warn">${icon('alert', 18)}<div>
        计划任务以 <strong>root</strong> 身份执行，命令会直接生效。请只运行你理解并信任的命令，
        不要在命令里写明文密码（会保存在面板数据目录）。
      </div></div>
      <div id="task-notice"></div>
      <div class="card">
        <div class="card-head"><div><h3>任务列表</h3><div class="sub">保存在 /etc/cron.d/hello-panel，由面板统一维护</div></div></div>
        <div id="task-table"><div class="empty"><div class="ico">${icon('clock', 24)}</div><h4>正在读取…</h4></div></div>
      </div>
    </div>`;

  document.getElementById('task-refresh').addEventListener('click', () => load(true));
  document.getElementById('task-create').addEventListener('click', () => openTaskModal(null));

  async function load(notify = false) {
    try {
      data = await api.tasks();
      renderTable();
      if (notify) toast('已刷新');
    } catch (err) {
      document.getElementById('task-table').innerHTML = `<div style="padding:20px">${notice('danger', err.message)}</div>`;
    }
  }

  function renderTable() {
    const box = document.getElementById('task-table');
    if (!data?.supported) {
      box.innerHTML = `<div style="padding:20px">${notice('warn', '计划任务仅支持 Linux 服务器。当前环境：' + esc(navigator.platform || ''))}</div>`;
      document.getElementById('task-create').disabled = true;
      return;
    }
    const items = data.items || [];
    if (!items.length) {
      box.innerHTML = emptyState({
        iconName: 'clock', title: '还没有计划任务',
        desc: '创建一个任务，让服务器每天自动做一件重复的事。',
        action: '<button class="btn btn-primary" id="empty-task-create">创建第一个任务</button>',
      });
      box.querySelector('#empty-task-create')?.addEventListener('click', () => openTaskModal(null));
      return;
    }
    box.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>名称</th><th>执行频率</th><th class="hide-sm">命令</th><th>状态</th><th></th></tr></thead>
      <tbody>${items.map((t) => `<tr>
        <td><strong>${esc(t.name)}</strong><div class="tiny muted mono">${esc(t.id)}</div></td>
        <td><div>${esc(t.describe || t.cron)}</div><div class="tiny muted mono">${esc(t.cron)}</div></td>
        <td class="hide-sm tiny mono" style="max-width:340px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${esc(t.command)}">${esc(t.command)}</td>
        <td>
          <label class="switch" title="${t.enabled ? '点击暂停' : '点击启用'}">
            <input type="checkbox" data-task-toggle="${esc(t.id)}" ${t.enabled ? 'checked' : ''} />
            <span class="track"></span>
          </label>
        </td>
        <td><div class="actions">
          <button class="btn btn-ghost btn-sm" data-task-run="${esc(t.id)}" data-name="${esc(t.name)}">${icon('play', 13)} 运行</button>
          <button class="btn-icon" data-task-edit="${esc(t.id)}" title="编辑">${icon('edit', 15)}</button>
          <button class="btn-icon danger" data-task-del="${esc(t.id)}" data-name="${esc(t.name)}" title="删除">${icon('trash', 15)}</button>
        </div></td>
      </tr>`).join('')}</tbody>
    </table></div>`;

    box.querySelectorAll('[data-task-toggle]').forEach((el) => el.addEventListener('change', () => toggleTask(el)));
    box.querySelectorAll('[data-task-run]').forEach((b) => b.addEventListener('click', () => runTask(b.dataset.taskRun, b.dataset.name)));
    box.querySelectorAll('[data-task-edit]').forEach((b) => b.addEventListener('click', () => {
      const task = items.find((t) => t.id === b.dataset.taskEdit);
      if (task) openTaskModal(task);
    }));
    box.querySelectorAll('[data-task-del]').forEach((b) => b.addEventListener('click', () => deleteTask(b.dataset.taskDel, b.dataset.name)));
  }

  async function toggleTask(el) {
    const id = el.dataset.taskToggle;
    try {
      await api.toggleTask(id, el.checked);
      toast(el.checked ? '任务已启用' : '任务已暂停');
    } catch (err) {
      el.checked = !el.checked;
      toast(err.message, 'error');
    }
  }

  function openTaskModal(task) {
    const isEdit = !!task;
    const body = document.createElement('div');
    body.innerHTML = `
      <div class="form-grid">
        <label class="field span-2"><span class="label">任务名称</span>
          <input class="input" id="t-name" placeholder="例如：每天备份数据库" value="${esc(task?.name || '')}" />
        </label>
        <label class="field"><span class="label">常用频率</span>
          <select class="select" id="t-preset">
            <option value="">自定义</option>
            ${PRESETS.map((p) => `<option value="${esc(p.cron)}">${esc(p.label)}</option>`).join('')}
          </select>
        </label>
        <label class="field"><span class="label">Cron 表达式</span>
          <input class="input mono" id="t-cron" placeholder="0 3 * * *" value="${esc(task?.cron || '0 3 * * *')}" />
          <span class="hint">分 时 日 月 周。例如 <code>0 3 * * *</code> 表示每天 3:00</span>
        </label>
        <label class="field span-2"><span class="label">执行命令</span>
          <textarea class="textarea mono" id="t-command" style="min-height:110px" placeholder="例如：tar -czf /www/backup/site-$(date +%F).tar.gz /www/wwwroot/example.com">${esc(task?.command || '')}</textarea>
          <span class="hint">以 root 执行。命令里可以用 <code>$(date +%F)</code> 这样的 shell 语法。</span>
        </label>
      </div>
      <div class="notice">${icon('info', 18)}<div>保存后可在列表里点「运行」立即测试一次，确认命令输出正常再启用。</div></div>`;

    const cronInput = body.querySelector('#t-cron');
    body.querySelector('#t-preset').addEventListener('change', (e) => {
      if (e.target.value) cronInput.value = e.target.value;
    });

    const m = modal({
      title: isEdit ? '编辑计划任务' : '新建计划任务',
      size: 'wide',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: isEdit ? '保存修改' : '创建任务', variant: 'btn-primary', icon: 'check',
          onClick: async (close) => {
            const payload = {
              id: task?.id,
              name: body.querySelector('#t-name').value.trim() || '未命名任务',
              cron: cronInput.value.trim(),
              command: body.querySelector('#t-command').value.trim(),
              enabled: task ? task.enabled : true,
            };
            if (!payload.command) {
              toast('请填写要执行的命令', 'warn');
              return false;
            }
            if (isEdit) await api.updateTask(payload);
            else await api.createTask(payload);
            toast(isEdit ? '任务已更新' : '任务已创建');
            close();
            load();
            return false;
          },
        },
      ],
    });
    return m;
  }

  async function runTask(id, name) {
    const m = modal({
      title: `运行任务 · ${name}`,
      body: '<p class="muted" style="margin:0">正在执行，最长等待 2 分钟…</p><pre class="log-view" id="run-output" style="max-height:320px">执行中…</pre>',
      footer: [{ label: '关闭', variant: 'btn-ghost' }],
    });
    try {
      const res = await api.runTask(id);
      m.root.querySelector('#run-output').textContent = res.output || '（命令执行成功，没有输出）';
      m.root.querySelector('.muted').textContent = '✅ 执行完成';
    } catch (err) {
      m.root.querySelector('#run-output').textContent = err.data?.output
        ? `${err.data.output}\n\n${err.message}` : err.message;
      m.root.querySelector('.muted').textContent = '❌ 执行失败';
    }
  }

  async function deleteTask(id, name) {
    const ok = await confirmDialog({
      title: '删除计划任务',
      message: `确定删除「${name}」吗？删除后服务器不会再按这个时间执行。`,
      confirmText: '删除',
    });
    if (!ok) return;
    try {
      await api.deleteTask(id);
      toast('任务已删除');
      load();
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  ctx.onCleanup(() => { data = null; });
  await load();
}

function notice(type, html) {
  return `<div class="notice ${type}">${icon(type === 'danger' ? 'alert' : 'info', 18)}<div>${html}</div></div>`;
}

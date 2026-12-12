// 计划任务：可视化编辑 crontab（写入 /etc/cron.d/hello-panel）

import { api } from '../api.js';
import {
  esc, icon, toast, modal, confirmDialog, emptyState, badge,
} from '../ui.js';

let data = null;

const WEEKDAYS = [
  { value: '1', label: '周一' }, { value: '2', label: '周二' }, { value: '3', label: '周三' },
  { value: '4', label: '周四' }, { value: '5', label: '周五' }, { value: '6', label: '周六' },
  { value: '7', label: '周日' },
];

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-actions">
        <button class="btn btn-ghost" id="task-refresh">${icon('refresh', 15)} 刷新</button>
        <button class="btn btn-primary" id="task-create">${icon('plus', 15)} 新建任务</button>
      </div>
      <div id="task-notice"></div>
      <div class="card">
        <div class="card-head"><div><h3>任务列表</h3></div></div>
        <div id="task-table"></div>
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
      const box = document.getElementById('task-table');
      if (box) box.innerHTML = `<div style="padding:20px">${notice('danger', err.message)}</div>`;
    }
  }

  function renderTable() {
    const box = document.getElementById('task-table');
    if (!box) return;
    if (!data?.supported) {
      box.innerHTML = `<div style="padding:20px">${notice('warn', '计划任务仅支持 Linux 服务器。当前环境：' + esc(navigator.platform || ''))}</div>`;
      document.getElementById('task-create').disabled = true;
      return;
    }
    const items = data.items || [];
    if (!items.length) {
      box.innerHTML = emptyState({
        iconName: 'clock', title: '还没有计划任务',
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
        <label class="field"><span class="label">执行频率</span>
          <select class="select" id="t-freq">
            <option value="daily">每天</option>
            <option value="weekly">每周</option>
            <option value="monthly">每月</option>
            <option value="every5">每 5 分钟</option>
            <option value="hourly">每小时</option>
            <option value="custom">自定义</option>
          </select>
        </label>
        <label class="field" id="t-time-field"><span class="label">执行时间</span>
          <input class="input" type="time" id="t-time" value="03:00" />
        </label>
        <label class="field" id="t-week-field" hidden><span class="label">星期</span>
          <select class="select" id="t-week">
            ${WEEKDAYS.map((d) => `<option value="${d.value}">${d.label}</option>`).join('')}
          </select>
        </label>
        <label class="field" id="t-day-field" hidden><span class="label">每月日期</span>
          <select class="select" id="t-day">
            ${Array.from({ length: 28 }, (_, i) => `<option value="${i + 1}">${i + 1} 日</option>`).join('')}
          </select>
        </label>
        <label class="field span-2" id="t-cron-field" hidden><span class="label">自定义 Cron</span>
          <input class="input mono" id="t-cron" placeholder="0 3 * * *" value="${esc(task?.cron || '0 3 * * *')}" />
        </label>
        <label class="field span-2"><span class="label">执行命令</span>
          <textarea class="textarea mono" id="t-command" style="min-height:110px" placeholder="tar -czf /www/backup/site-$(date +%F).tar.gz /www/wwwroot/example.com">${esc(task?.command || '')}</textarea>
        </label>
      </div>`;

    const freqSel = body.querySelector('#t-freq');
    const timeInput = body.querySelector('#t-time');
    const weekSel = body.querySelector('#t-week');
    const daySel = body.querySelector('#t-day');
    const cronInput = body.querySelector('#t-cron');
    const timeField = body.querySelector('#t-time-field');
    const weekField = body.querySelector('#t-week-field');
    const dayField = body.querySelector('#t-day-field');
    const cronField = body.querySelector('#t-cron-field');

    const pad = (n) => String(n).padStart(2, '0');
    const parseCron = (cron) => {
      const p = String(cron || '').trim().split(/\s+/);
      if (p.length !== 5) return { freq: 'custom' };
      if (p[0] === '*/5' && p[1] === '*' && p[2] === '*' && p[3] === '*' && p[4] === '*') return { freq: 'every5' };
      if (p[0] === '0' && p[1] === '*' && p[2] === '*' && p[3] === '*' && p[4] === '*') return { freq: 'hourly' };
      if (/^\d+$/.test(p[0]) && /^\d+$/.test(p[1]) && p[2] === '*' && p[3] === '*' && p[4] === '*') {
        return { freq: 'daily', time: `${pad(p[1])}:${pad(p[0])}` };
      }
      if (/^\d+$/.test(p[0]) && /^\d+$/.test(p[1]) && p[2] === '*' && p[3] === '*' && /^[0-7]$/.test(p[4])) {
        return { freq: 'weekly', time: `${pad(p[1])}:${pad(p[0])}`, week: p[4] === '0' ? '7' : p[4] };
      }
      if (/^\d+$/.test(p[0]) && /^\d+$/.test(p[1]) && /^\d+$/.test(p[2]) && p[3] === '*' && p[4] === '*') {
        const day = Number(p[2]);
        if (day >= 1 && day <= 28) return { freq: 'monthly', time: `${pad(p[1])}:${pad(p[0])}`, day: String(day) };
      }
      return { freq: 'custom' };
    };
    const parsed = parseCron(task?.cron || '0 3 * * *');
    freqSel.value = parsed.freq;
    if (parsed.time) timeInput.value = parsed.time;
    if (parsed.week) weekSel.value = parsed.week;
    if (parsed.day) daySel.value = parsed.day;

    const syncFreq = () => {
      const f = freqSel.value;
      timeField.hidden = !['daily', 'weekly', 'monthly'].includes(f);
      weekField.hidden = f !== 'weekly';
      dayField.hidden = f !== 'monthly';
      cronField.hidden = f !== 'custom';
    };
    const buildCron = () => {
      const f = freqSel.value;
      if (f === 'every5') return '*/5 * * * *';
      if (f === 'hourly') return '0 * * * *';
      if (f === 'custom') return cronInput.value.trim();
      const [h, m] = (timeInput.value || '03:00').split(':').map(Number);
      if (f === 'daily') return `${m} ${h} * * *`;
      if (f === 'weekly') return `${m} ${h} * * ${weekSel.value}`;
      return `${m} ${h} ${daySel.value} * *`;
    };
    freqSel.addEventListener('change', () => {
      if (freqSel.value === 'custom' && !cronInput.value.trim()) cronInput.value = buildCron() || '0 3 * * *';
      syncFreq();
    });
    syncFreq();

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
              cron: buildCron(),
              command: body.querySelector('#t-command').value.trim(),
              enabled: task ? task.enabled : true,
            };
            if (!payload.cron) {
              toast('请填写自定义 Cron 表达式', 'warn');
              return false;
            }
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
      message: `确定删除「${name}」吗？`,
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

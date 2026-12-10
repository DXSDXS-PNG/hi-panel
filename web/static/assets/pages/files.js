// 文件管理：浏览、上传下载、在线编辑、权限、压缩解压

import { api } from '../api.js';
import {
  createTask, updateTask, finishTask, listTasks, subscribeTasks,
} from '../tasks.js';
import {
  esc, icon, fmtBytes, fmtDate, toast, modal, confirmDialog, promptDialog,
  dropdown, emptyState, fileIcon,
} from '../ui.js';

let cwd = '';
let lastPath = '';
let roots = [];
let entries = [];
let parent = '';
let selected = new Set();
let maxUpload = 0;
let busy = false;
let page = 1;
const pageSize = 20;

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>文件管理</h2>
        </div>
        <div class="actions">
          <input type="file" id="file-input" multiple hidden />
          <button class="btn btn-primary" id="btn-upload">${icon('upload', 15)} 上传</button>
          <button class="btn btn-ghost" id="btn-new-dir">${icon('folder-plus', 15)} 新建文件夹</button>
          <button class="btn btn-ghost" id="btn-new-file">${icon('file-plus', 15)} 新建文件</button>
        </div>
      </div>

      <div id="files-alert"></div>

      <div class="card" id="files-card">
        <div class="card-head" style="flex-wrap:wrap;gap:10px">
          <button class="btn-icon" id="btn-up" title="上一级">${icon('back', 17)}</button>
          <button class="btn-icon" id="btn-refresh" title="刷新">${icon('refresh', 17)}</button>
          <div class="crumbs" id="crumbs"></div>
          <div class="card-actions">
            <select class="select" id="root-select" style="width:auto;min-width:150px;height:32px" title="切换根目录"></select>
            <button class="btn btn-ghost btn-sm" id="bulk-compress" disabled>${icon('archive', 14)} 压缩</button>
            <button class="btn btn-ghost btn-sm" id="bulk-extract" disabled>${icon('folder-open', 14)} 解压</button>
            <button class="btn btn-danger btn-sm" id="bulk-delete" disabled>${icon('trash', 14)} 删除</button>
          </div>
        </div>
        <div class="table-wrap" id="files-table"></div>
        <div class="card-foot" id="files-foot">
          <span class="muted tiny" id="files-count">—</span>
          <span class="right mono tiny muted" id="files-path"></span>
        </div>
      </div>
    </div>`;

  const tableBox = document.getElementById('files-table');
  const alertBox = document.getElementById('files-alert');
  const input = document.getElementById('file-input');

  document.getElementById('btn-upload').addEventListener('click', () => input.click());
  document.getElementById('btn-new-dir').addEventListener('click', newDir);
  document.getElementById('btn-new-file').addEventListener('click', newFile);
  document.getElementById('btn-up').addEventListener('click', () => parent && load(parent));
  document.getElementById('btn-refresh').addEventListener('click', () => load(cwd));
  document.getElementById('root-select').addEventListener('change', (e) => load(e.target.value));
  document.getElementById('bulk-delete').addEventListener('click', deleteSelected);
  document.getElementById('bulk-compress').addEventListener('click', compressSelected);
  document.getElementById('bulk-extract').addEventListener('click', extractSelected);
  input.addEventListener('change', () => {
    const files = [...input.files];
    input.value = '';
    confirmUpload(files);
  });

  // 拖拽文件到整个文件区域
  const filesCard = document.getElementById('files-card');
  ['dragenter', 'dragover'].forEach((ev) => filesCard.addEventListener(ev, (e) => {
    e.preventDefault();
  }));
  filesCard.addEventListener('dragleave', (e) => {
    e.preventDefault();
  });
  filesCard.addEventListener('drop', (e) => {
    e.preventDefault();
    confirmUpload([...e.dataTransfer.files]);
  });

  // 表格事件代理
  tableBox.addEventListener('click', async (e) => {
    const nameBtn = e.target.closest('[data-open]');
    if (nameBtn) {
      const entry = entries.find((x) => x.path === nameBtn.dataset.open);
      if (!entry) return;
      if (entry.dir) load(entry.path);
      else openFile(entry);
      return;
    }
    const act = e.target.closest('[data-act]');
    if (!act) return;
    const entry = entries.find((x) => x.path === act.dataset.path);
    if (!entry) return;
    switch (act.dataset.act) {
      case 'download': download(entry); break;
      case 'edit': openFile(entry); break;
      case 'rename': renameEntry(entry); break;
      case 'chmod': chmodEntry(entry); break;
      case 'compress': compressEntries([entry]); break;
      case 'extract': extractEntry(entry); break;
      case 'delete': deleteEntries([entry]); break;
      case 'more': openMore(act, entry); break;
      default: break;
    }
  });

  tableBox.addEventListener('change', (e) => {
    const cb = e.target.closest('input[data-select]');
    if (!cb) return;
    if (cb.dataset.select === 'all') {
      const list = pageEntries();
      if (cb.checked) list.forEach((x) => selected.add(x.path));
      else list.forEach((x) => selected.delete(x.path));
      renderTable();
      return;
    }
    if (cb.checked) selected.add(cb.dataset.select);
    else selected.delete(cb.dataset.select);
    updateSelectionUi();
  });

  function pageEntries() {
    const total = Math.max(1, Math.ceil(entries.length / pageSize));
    if (page > total) page = total;
    const start = (page - 1) * pageSize;
    return entries.slice(start, start + pageSize);
  }

  function updateSelectionUi() {
    const count = selected.size;
    document.getElementById('bulk-delete').disabled = count === 0;
    document.getElementById('bulk-delete').innerHTML = `${icon('trash', 14)} 删除${count ? ` (${count})` : ''}`;
    const compressBtn = document.getElementById('bulk-compress');
    compressBtn.disabled = count === 0;
    compressBtn.innerHTML = `${icon('archive', 14)} 压缩${count ? ` (${count})` : ''}`;
    const extractBtn = document.getElementById('bulk-extract');
    const onlyArchive = count === 1 && [...selected].some((p) => /\.(zip|tar|tar\.gz|tgz)$/i.test(p));
    extractBtn.disabled = !onlyArchive;
    document.getElementById('files-count').textContent =
      `共 ${entries.length} 项${count ? ` · 已选 ${count} 项` : ''}`;
    document.querySelectorAll('input[data-select="all"]').forEach((el) => {
      el.checked = count > 0 && count === entries.length;
      el.indeterminate = count > 0 && count < entries.length;
    });
  }

  function setAlert(html) {
    alertBox.innerHTML = html || '';
  }

  async function load(path) {
    if (busy) return;
    busy = true;
    setAlert('');
    try {
      const data = await api.files(path || '');
      cwd = data.path;
      lastPath = cwd;
      parent = data.parent || '';
      roots = data.roots || [];
      entries = data.entries || [];
      maxUpload = data.max_upload || 0;
      selected = new Set();
      page = 1;
      renderCrumbs();
      renderRoots();
      renderTable();
      updateSelectionUi();
      document.getElementById('files-path').textContent = cwd;
      document.getElementById('btn-up').disabled = !parent;
      lastPath = cwd;
    } catch (err) {
      tableBox.innerHTML = emptyState({
        iconName: 'alert', title: '无法打开这个目录', desc: err.message,
        action: '<button class="btn btn-ghost" data-retry>返回根目录</button>',
      });
      tableBox.querySelector('[data-retry]')?.addEventListener('click', () => load(roots[0] || '/'));
    } finally {
      busy = false;
    }
  }

  function renderRoots() {
    const sel = document.getElementById('root-select');
    if (roots.length <= 1) {
      sel.style.display = 'none';
      return;
    }
    sel.style.display = '';
    sel.innerHTML = roots.map((r) => `<option value="${esc(r)}">${esc(r)}</option>`).join('');
    const currentRoot = roots.find((r) => cwd === r || cwd.startsWith(r.endsWith('/') || r.endsWith('\\') ? r : r + sepOf(r)));
    if (currentRoot) sel.value = currentRoot;
  }

  function renderCrumbs() {
    const box = document.getElementById('crumbs');
    const list = crumbsOf(cwd);
    box.innerHTML = list.map((c, i) => `
      <button data-crumb="${esc(c.path)}" class="${i === list.length - 1 ? 'current' : ''}" title="${esc(c.path)}">${esc(c.name)}</button>
      ${i < list.length - 1 ? '<span class="sep">/</span>' : ''}`).join('');
    box.querySelectorAll('[data-crumb]').forEach((b) => {
      b.addEventListener('click', () => load(b.dataset.crumb));
    });
  }

  function renderTable() {
    if (!entries.length) {
      tableBox.innerHTML = emptyState({
        iconName: 'folder-open', title: '这个目录是空的',
        action: '<button class="btn btn-primary btn-sm" data-empty-upload>上传文件</button>',
      });
      tableBox.querySelector('[data-empty-upload]')?.addEventListener('click', () => input.click());
      return;
    }
    const list = pageEntries();
    const totalPages = Math.max(1, Math.ceil(entries.length / pageSize));
    const allChecked = list.length > 0 && list.every((x) => selected.has(x.path));
    tableBox.innerHTML = `
      <table class="table">
        <thead><tr>
          <th style="width:34px"><input type="checkbox" data-select="all" ${allChecked ? 'checked' : ''} /></th>
          <th>名称</th>
          <th class="num hide-sm">大小</th>
          <th class="hide-sm">权限</th>
          <th class="hide-sm">修改时间</th>
          <th style="width:110px"></th>
        </tr></thead>
        <tbody>
          ${list.map((entry) => rowHtml(entry)).join('')}
        </tbody>
      </table>
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;padding:10px 14px;border-top:1px solid var(--line)">
        <span class="tiny muted">共 ${entries.length} 项，第 ${page} / ${totalPages} 页</span>
        <span style="margin-left:auto;display:flex;gap:6px">
          <button class="btn btn-ghost btn-sm" type="button" data-page="prev" ${page <= 1 ? 'disabled' : ''}>上一页</button>
          <button class="btn btn-ghost btn-sm" type="button" data-page="next" ${page >= totalPages ? 'disabled' : ''}>下一页</button>
        </span>
      </div>`;
    tableBox.querySelectorAll('[data-page]').forEach((b) => {
      b.addEventListener('click', () => {
        page += b.dataset.page === 'next' ? 1 : -1;
        selected.clear();
        renderTable();
        updateSelectionUi();
      });
    });
    updateSelectionUi();
  }

  function rowHtml(entry) {
    const isImage = /\.(png|jpe?g|gif|webp|svg|ico|bmp)$/i.test(entry.name);
    return `<tr>
      <td><input type="checkbox" data-select="${esc(entry.path)}" ${selected.has(entry.path) ? 'checked' : ''} /></td>
      <td>
        <div class="file-name" data-open="${esc(entry.path)}" title="${esc(entry.path)}">
          ${icon(fileIcon(entry.name, entry.dir), 16)}
          <span>${esc(entry.name)}${entry.symlink ? `<span class="tiny muted"> → ${esc(entry.link_to || '')}</span>` : ''}</span>
        </div>
      </td>
      <td class="num hide-sm">${entry.dir ? '—' : fmtBytes(entry.size)}</td>
      <td class="hide-sm mono tiny">${esc(entry.mode_oct || entry.mode || '')}</td>
      <td class="hide-sm tiny muted">${fmtDate(entry.mtime)}</td>
      <td>
        <div class="actions">
          ${entry.dir ? '' : `<button class="btn-icon" data-act="edit" data-path="${esc(entry.path)}" title="${isImage ? '预览图片' : '在线编辑'}">${icon(isImage ? 'image' : 'edit', 15)}</button>`}
          ${entry.dir ? '' : `<button class="btn-icon" data-act="download" data-path="${esc(entry.path)}" title="下载">${icon('download', 15)}</button>`}
          <button class="btn-icon" data-act="more" data-path="${esc(entry.path)}" title="更多">${icon('more', 15)}</button>
        </div>
      </td>
    </tr>`;
  }

  function openMore(anchor, entry) {
    dropdown(anchor, [
      entry.dir
        ? { label: '打开', icon: 'folder-open', onClick: () => load(entry.path) }
        : { label: '下载', icon: 'download', onClick: () => download(entry) },
      { label: '重命名', icon: 'edit', onClick: () => renameEntry(entry) },
      { label: '修改权限', icon: 'lock', onClick: () => chmodEntry(entry) },
      { sep: true },
      { label: '压缩', icon: 'archive', onClick: () => compressEntries([entry]) },
      ...(isArchive(entry.name) ? [{ label: '解压到当前目录', icon: 'folder-open', onClick: () => extractEntry(entry) }] : []),
      { sep: true },
      { label: '删除', icon: 'trash', danger: true, onClick: () => deleteEntries([entry]) },
    ]);
  }

  async function openFile(entry) {
    const isImage = /\.(png|jpe?g|gif|webp|svg|ico|bmp)$/i.test(entry.name);
    if (isImage) {
      modal({
        title: entry.name,
        size: 'wide',
        body: `<div style="text-align:center;background:var(--surface-2);border-radius:10px;padding:12px">
          <img src="${api.downloadUrl(entry.path)}" alt="${esc(entry.name)}" style="max-height:62vh;border-radius:6px" />
        </div><p class="tiny muted" style="margin:0">${esc(entry.path)} · ${fmtBytes(entry.size)}</p>`,
        footer: [{ label: '关闭', variant: 'btn-ghost' }],
      });
      return;
    }
    let data;
    try {
      data = await api.fileRead(entry.path);
    } catch (err) {
      toast(err.message, 'error');
      return;
    }
    const m = modal({
      title: `编辑 ${entry.name}`,
      subtitle: `${data.path} · ${fmtBytes(data.size)}${data.truncated ? ' · 文件较大，仅显示前 2MB' : ''}`,
      size: 'xwide',
      body: `<textarea class="textarea file-editor" id="file-content" spellcheck="false"></textarea>`,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: '保存文件', variant: 'btn-primary', icon: 'save',
          onClick: async (close) => {
            const content = m.root.querySelector('#file-content').value;
            await api.fileWrite(entry.path, content);
            toast('文件已保存');
            close();
            load(cwd);
          },
        },
      ],
    });
    const ta = m.root.querySelector('#file-content');
    ta.value = data.content;
  }

  async function newDir() {
    const name = await promptDialog({ title: '新建文件夹', label: '文件夹名称', placeholder: '例如 uploads' });
    if (!name) return;
    try {
      await api.mkdir(join(cwd, name));
      toast('文件夹已创建');
      load(cwd);
    } catch (err) {
      setAlert(`<div class="notice danger">${icon('alert', 18)}<div>${esc(err.message)}</div></div>`);
    }
  }

  async function newFile() {
    const name = await promptDialog({ title: '新建文件', label: '文件名', placeholder: '例如 index.html' });
    if (!name) return;
    try {
      await api.fileWrite(join(cwd, name), '');
      toast('文件已创建');
      load(cwd);
    } catch (err) {
      setAlert(`<div class="notice danger">${icon('alert', 18)}<div>${esc(err.message)}</div></div>`);
    }
  }

  async function renameEntry(entry) {
    const name = await promptDialog({ title: '重命名', label: '新名称', value: entry.name });
    if (!name || name === entry.name) return;
    try {
      await api.rename(entry.path, join(cwd, name));
      toast('已重命名');
      load(cwd);
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function chmodEntry(entry) {
    const mode = await promptDialog({
      title: '修改权限',
      label: '权限（八进制）',
      value: entry.mode_oct || '644',
    });
    if (!mode) return;
    try {
      await api.chmod(entry.path, mode);
      toast('权限已修改');
      load(cwd);
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  async function deleteEntries(list) {
    if (!list.length) return;
    const ok = await confirmDialog({
      title: '删除文件',
      message: list.length === 1 ? `确定删除「${list[0].name}」吗？` : `确定删除选中的 ${list.length} 项吗？`,
      detail: '删除后无法恢复。目录会连同内部所有文件一起删除。',
      confirmText: '删除',
      requireText: '删除',
    });
    if (!ok) return;
    try {
      const res = await api.remove(list.map((x) => x.path));
      toast(res?.deleted ? `已删除 ${res.deleted} 项` : '已删除');
      if (res?.failures?.length) {
        setAlert(`<div class="notice warn">${icon('alert', 18)}<div>${
          res.failures.map((f) => `${esc(f.path)}：${esc(f.msg)}`).join('<br>')
        }</div></div>`);
      }
      load(cwd);
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function deleteSelected() {
    deleteEntries(entries.filter((e) => selected.has(e.path)));
  }

  function compressSelected() {
    compressEntries(entries.filter((e) => selected.has(e.path)));
  }

  async function compressEntries(list) {
    if (!list.length) return;
    const ts = new Date().toISOString().slice(0, 10).replace(/-/g, '');
    const dest = await promptDialog({
      title: '压缩文件',
      label: '压缩包路径（.zip / .tar.gz）',
      value: join(cwd, `archive-${ts}.zip`),
    });
    if (!dest) return;
    try {
      const res = await api.compress(list.map((x) => x.path), dest);
      toast(`压缩完成，大小 ${fmtBytes(res.size)}`);
      load(cwd);
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function extractSelected() {
    const list = entries.filter((e) => selected.has(e.path));
    if (list.length === 1) extractEntry(list[0]);
  }

  async function extractEntry(entry) {
    const dest = await promptDialog({
      title: '解压文件',
      label: '解压到目录',
      value: cwd,
    });
    if (!dest) return;
    try {
      const res = await api.extract(entry.path, dest);
      toast(`解压完成，共 ${res.count} 个文件`);
      load(cwd);
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function download(entry) {
    const a = document.createElement('a');
    a.href = api.downloadUrl(entry.path);
    a.download = entry.name;
    document.body.appendChild(a);
    a.click();
    a.remove();
  }

  function confirmUpload(files) {
    if (!files.length) return;
    const tooBig = files.find((f) => maxUpload && f.size > maxUpload);
    if (tooBig) {
      toast(`「${tooBig.name}」超过单文件上限 ${fmtBytes(maxUpload)}`, 'error');
      return;
    }
    const body = document.createElement('div');
    body.innerHTML = `<div class="table-wrap"><table class="table">
      <thead><tr><th>文件</th><th class="num">大小</th></tr></thead>
      <tbody>${files.map((f) => `<tr><td class="mono">${esc(f.name)}</td><td class="num">${fmtBytes(f.size)}</td></tr>`).join('')}</tbody>
    </table></div>`;
    const m = modal({
      title: '上传文件',
      body,
      footer: [
        { label: '取消', variant: 'btn-ghost' },
        {
          label: `上传 ${files.length} 个文件`, variant: 'btn-primary', icon: 'upload',
          onClick: () => {
            m.close();
            startUpload(files);
          },
        },
      ],
    });
  }

  function startUpload(files) {
    if (!files.length) return;
    const taskId = createTask({
      title: `上传到 ${cwd || '/'}`,
      detail: `${files.length} 个文件`,
    });
    const body = document.createElement('div');
    body.innerHTML = `
      <div class="tiny muted" id="upload-meta">准备上传 ${files.length} 个文件</div>
      <div class="meter" style="margin:10px 0"><span id="upload-bar" style="width:0%"></span></div>
      <pre class="log-view" id="upload-log" style="max-height:220px;margin:0"></pre>`;
    let unsub = null;
    const m = modal({
      title: '上传文件',
      body,
      footer: [{ label: '关闭', variant: 'btn-ghost' }],
      onClose: () => { if (unsub) unsub(); },
    });
    const meta = body.querySelector('#upload-meta');
    const bar = body.querySelector('#upload-bar');
    const log = body.querySelector('#upload-log');
    const sync = () => {
      const t = listTasks().find((x) => x.id === taskId);
      if (!t) return;
      bar.style.width = `${Math.max(0, Math.min(100, t.progress || 0))}%`;
      meta.textContent = t.status === 'success' ? '上传完成' : t.status === 'failed' ? '上传失败' : `${t.progress || 0}%`;
      log.textContent = t.log || '';
      log.scrollTop = log.scrollHeight;
    };
    unsub = subscribeTasks(sync);
    sync();
    uploadFiles(files, taskId);
  }

  async function uploadFiles(files, taskId) {
    if (!files.length) return;
    const tooBig = files.find((f) => maxUpload && f.size > maxUpload);
    if (tooBig) {
      finishTask(taskId, 'failed', `「${tooBig.name}」超过单文件上限 ${fmtBytes(maxUpload)}`);
      toast(`「${tooBig.name}」超过单文件上限 ${fmtBytes(maxUpload)}`, 'error');
      return;
    }
    try {
      for (let i = 0; i < files.length; i++) {
        const file = files[i];
        updateTask(taskId, {
          progress: Math.round((i / files.length) * 100),
          log: `正在上传 ${i + 1}/${files.length}：${file.name}`,
        });
        await api.upload(cwd, file, (p) => {
          updateTask(taskId, {
            progress: Math.round(((i + p) / files.length) * 100),
            log: `正在上传 ${i + 1}/${files.length}：${file.name} ${Math.round(p * 100)}%`,
          });
        });
      }
      finishTask(taskId, 'success', `已上传 ${files.length} 个文件`);
      toast(`已上传 ${files.length} 个文件`);
      load(cwd);
    } catch (err) {
      finishTask(taskId, 'failed', err.message);
      toast(err.message, 'error');
      load(cwd);
    }
  }

  root.addEventListener('keydown', (e) => {
    if (e.key === 'Delete' && selected.size && !document.querySelector('.modal-backdrop')) {
      deleteSelected();
    }
  });

  await load(lastPath || '');
}

// ---------- 工具 ----------

function sepOf(p) {
  return p.includes('\\') && !p.startsWith('/') ? '\\' : '/';
}

function join(dir, name) {
  const sep = sepOf(dir);
  if (!dir || dir === '/') return `${dir}${name}`.replace(/^([^/])/, '/$1');
  if (dir === '\\') return '\\' + name;
  return /[/\\]$/.test(dir) ? dir + name : dir + sep + name;
}

function crumbsOf(p) {
  if (!p) return [{ name: '/', path: '/' }];
  const isWin = /^[a-zA-Z]:/.test(p);
  const parts = p.split(/[/\\]/).filter(Boolean);
  const out = [];
  if (isWin) {
    const drive = parts.shift() || 'C:';
    let acc = drive + '\\';
    out.push({ name: drive + '\\', path: acc });
    for (const part of parts) {
      acc = acc.endsWith('\\') ? acc + part : acc + '\\' + part;
      out.push({ name: part, path: acc });
    }
  } else {
    out.push({ name: '/', path: '/' });
    let acc = '';
    for (const part of parts) {
      acc += '/' + part;
      out.push({ name: part, path: acc });
    }
  }
  return out;
}

function isArchive(name) {
  return /\.(zip|tar|tar\.gz|tgz)$/i.test(name);
}

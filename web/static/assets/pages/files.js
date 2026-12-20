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
  const hashQuery = new URLSearchParams((location.hash.split('?')[1] || ''));
  const requestedPath = hashQuery.get('path') || '';
  root.innerHTML = `
    <div class="page">
      <div class="page-actions">
        <input type="file" id="file-input" multiple hidden />
        <button class="btn btn-primary" id="btn-upload">${icon('upload', 15)} 上传</button>
        <button class="btn btn-ghost" id="btn-new-dir">${icon('folder-plus', 15)} 新建文件夹</button>
        <button class="btn btn-ghost" id="btn-new-file">${icon('file-plus', 15)} 新建文件</button>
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
    const currentPage = pageEntries();
    const allPageSelected = currentPage.length > 0 && currentPage.every((x) => selected.has(x.path));
    document.querySelectorAll('input[data-select="all"]').forEach((el) => {
      el.checked = allPageSelected;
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
      if (location.hash.startsWith('#/files')) {
        history.replaceState(null, '', `#/files?path=${encodeURIComponent(cwd)}`);
      }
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
      document.getElementById('btn-up').disabled = !parent;
      lastPath = cwd;
    } catch (err) {
      const missing = /no such file or directory/i.test(err.message);
      const createPath = path || cwd;
      tableBox.innerHTML = emptyState({
        iconName: 'alert', title: '无法打开这个目录', desc: err.message,
        action: `<button class="btn btn-ghost" data-retry>返回根目录</button>${missing && createPath ? `<button class="btn btn-primary" data-create-dir>创建目录</button>` : ''}`,
      });
      tableBox.querySelector('[data-retry]')?.addEventListener('click', () => load(roots[0] || '/'));
      tableBox.querySelector('[data-create-dir]')?.addEventListener('click', async () => {
        try {
          await api.mkdir(createPath);
          toast('目录已创建', 'ok');
          load(createPath);
        } catch (createErr) {
          toast(createErr.message, 'error');
        }
      });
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
    await openCodeEditor(entry, cwd, data);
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
      confirmText: '删除',
      requireText: '删除',
    });
    if (!ok) return;
    try {
      const res = await api.remove(list.map((x) => x.path));
      toast(res?.deleted ? `已移入回收站 ${res.deleted} 项` : '已移入回收站');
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

  await load(requestedPath || lastPath || '');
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

/* ---------- 在线代码编辑器 ---------- */

let cmPromise = null;
const CM_ROOT = '/assets/vendor/codemirror';

function addEditorCss(href) {
  if ([...document.querySelectorAll('link[rel="stylesheet"]')].some((el) => el.getAttribute('href') === href)) return;
  const link = document.createElement('link');
  link.rel = 'stylesheet';
  link.href = href;
  document.head.appendChild(link);
}

function addEditorScript(src) {
  const abs = new URL(src, location.href).href;
  if ([...document.scripts].some((el) => el.src === abs && el.dataset.cmLoaded === '1')) return Promise.resolve();
  return new Promise((resolve, reject) => {
    const script = document.createElement('script');
    script.src = src;
    script.onload = () => {
      script.dataset.cmLoaded = '1';
      resolve();
    };
    script.onerror = () => reject(new Error(`加载编辑器组件失败：${src}`));
    document.head.appendChild(script);
  });
}

function codeMirrorReady() {
  const cm = window.CodeMirror;
  return !!(cm && cm.commands && cm.commands.find && cm.commands.replace && cm.commands.jumpToLine);
}

async function ensureCodeMirror() {
  if (codeMirrorReady()) return;
  if (!cmPromise) {
    cmPromise = (async () => {
      [
        'lib/codemirror.css',
        'addon/dialog/dialog.css',
        'theme/material-darker.css',
        'theme/base16-dark.css',
        '/assets/editor.css',
      ].forEach((href) => addEditorCss(href.startsWith('/') ? href : `${CM_ROOT}/${href}`));
      await addEditorScript(`${CM_ROOT}/lib/codemirror.js`);
      const scripts = [
        'mode/xml/xml.js',
        'mode/javascript/javascript.js',
        'mode/css/css.js',
        'mode/clike/clike.js',
        'mode/htmlmixed/htmlmixed.js',
        'mode/php/php.js',
        'mode/python/python.js',
        'mode/go/go.js',
        'mode/shell/shell.js',
        'mode/sql/sql.js',
        'mode/yaml/yaml.js',
        'mode/markdown/markdown.js',
        'addon/edit/matchbrackets.js',
        'addon/edit/closebrackets.js',
        'addon/selection/active-line.js',
        'addon/comment/comment.js',
        'addon/search/searchcursor.js',
        'addon/dialog/dialog.js',
        'addon/search/search.js',
        'addon/search/jump-to-line.js',
      ];
      for (const script of scripts) await addEditorScript(`${CM_ROOT}/${script}`);
    })().catch((err) => {
      cmPromise = null;
      throw err;
    });
  }
  await cmPromise;
}

function editorMode(name) {
  const ext = (name.split('.').pop() || '').toLowerCase();
  switch (ext) {
    case 'html': case 'htm': case 'vue': case 'svelte': return 'htmlmixed';
    case 'xml': case 'svg': case 'xhtml': return 'xml';
    case 'js': case 'mjs': case 'cjs': case 'ts': case 'tsx': case 'jsx': return 'javascript';
    case 'json': return { name: 'javascript', json: true };
    case 'css': case 'scss': case 'less': return 'css';
    case 'php': case 'phtml': return 'php';
    case 'py': return 'python';
    case 'sh': case 'bash': case 'zsh': return 'shell';
    case 'sql': return 'sql';
    case 'yml': case 'yaml': return 'yaml';
    case 'md': case 'markdown': return 'markdown';
    case 'go': return 'go';
    case 'java': case 'c': case 'h': case 'cpp': case 'cc': case 'cs': return 'clike';
    default: return null;
  }
}

function editorLanguage(name) {
  const mode = editorMode(name);
  if (mode === 'htmlmixed') return 'HTML';
  if (mode === 'xml') return 'XML';
  if (mode === 'css') return 'CSS';
  if (mode === 'php') return 'PHP';
  if (mode === 'python') return 'Python';
  if (mode === 'shell') return 'Shell';
  if (mode === 'sql') return 'SQL';
  if (mode === 'yaml') return 'YAML';
  if (mode === 'markdown') return 'Markdown';
  if (mode === 'go') return 'Go';
  if (mode === 'clike') return 'C/C++';
  if (typeof mode === 'object' && mode?.json) return 'JSON';
  if (mode === 'javascript') return 'JavaScript';
  return '纯文本';
}

async function openCodeEditor(entry, cwd, initialData = null) {
  try {
    await ensureCodeMirror();
  } catch (err) {
    toast(err.message, 'error');
    return;
  }
  if (document.querySelector('.ce-overlay')) return;

  const overlay = document.createElement('div');
  overlay.className = 'ce-overlay';
  overlay.innerHTML = `<div class="ce-window">
    <div class="ce-titlebar"><strong>在线文本编辑器</strong><button class="ce-close" type="button" data-ce="close" title="关闭">×</button></div>
    <div class="ce-toolbar">
      <button class="ce-btn primary" type="button" data-ce="save">${icon('save', 14)} 保存</button>
      <button class="ce-btn" type="button" data-ce="save-all">${icon('save', 14)} 全部保存</button>
      <button class="ce-btn" type="button" data-ce="refresh">${icon('refresh', 14)} 刷新</button>
      <button class="ce-btn" type="button" data-ce="find">${icon('search', 14)} 搜索</button>
      <button class="ce-btn" type="button" data-ce="replace">替换</button>
      <button class="ce-btn" type="button" data-ce="goto">跳转行</button>
      <button class="ce-btn" type="button" data-ce="font-down">A-</button>
      <button class="ce-btn" type="button" data-ce="font-up">A+</button>
      <button class="ce-btn" type="button" data-ce="theme">主题</button>
    </div>
    <div class="ce-main">
      <aside class="ce-side">
        <div class="ce-side-head"><span>目录</span><span>${esc(cwd || '/')}</span></div>
        <div class="ce-file-list" id="ce-tree"></div>
      </aside>
      <section class="ce-work">
        <div class="ce-tabs" id="ce-tabs"></div>
        <div class="ce-editors" id="ce-editors"></div>
      </section>
    </div>
    <div class="ce-status"><span class="ce-path" id="ce-status-path"></span><span class="ce-meta" id="ce-status-meta"></span></div>
  </div>`;
  document.body.appendChild(overlay);

  const $ce = (sel) => overlay.querySelector(sel);
  const tabsEl = $ce('#ce-tabs');
  const editorsEl = $ce('#ce-editors');
  const treeEl = $ce('#ce-tree');
  const statusPath = $ce('#ce-status-path');
  const statusMeta = $ce('#ce-status-meta');
  const files = new Map();
  const state = {
    active: null,
    theme: 'material-darker',
    fontSize: 13.5,
  };

  function activeFile() {
    return state.active ? files.get(state.active) : null;
  }

  function updateStatus() {
    const file = activeFile();
    if (!file) {
      statusPath.textContent = '';
      statusMeta.textContent = '';
      return;
    }
    const pos = file.cm.getCursor();
    const dirty = file.dirty ? ' · 未保存' : '';
    const trunc = file.truncated ? ' · 仅显示前 2MB' : '';
    statusPath.textContent = file.path;
    statusMeta.textContent = `行 ${pos.line + 1}, 列 ${pos.ch + 1} · ${file.cm.lineCount()} 行 · ${editorLanguage(file.name)} · UTF-8 · ${state.fontSize}px · ${state.theme === 'material-darker' ? 'Material Darker' : 'Base16 Dark'}${trunc}${dirty}`;
  }

  function renderTabs() {
    tabsEl.innerHTML = [...files.values()].map((file) => `<div class="ce-tab ${file.dirty ? 'dirty' : ''} ${state.active === file.path ? 'active' : ''}" data-tab="${esc(file.path)}">
      <span class="ce-tab-dirty"></span><span class="ce-tab-name">${esc(file.name)}</span>
      <button class="ce-tab-close" type="button" data-close-tab="${esc(file.path)}" title="关闭">×</button>
    </div>`).join('');
    tabsEl.querySelectorAll('.ce-tab').forEach((tab) => {
      tab.addEventListener('click', (e) => {
        if (e.target.closest('[data-close-tab]')) return;
        activate(tab.dataset.tab);
      });
    });
    tabsEl.querySelectorAll('[data-close-tab]').forEach((btn) => {
      btn.addEventListener('click', async (e) => {
        e.stopPropagation();
        await closeTab(btn.dataset.closeTab);
      });
    });
  }

  function activate(path) {
    const file = files.get(path);
    if (!file) return;
    state.active = path;
    editorsEl.querySelectorAll('.ce-host').forEach((host) => {
      host.classList.toggle('active', host === file.host);
    });
    renderTabs();
    requestAnimationFrame(() => {
      file.cm.refresh();
      file.cm.focus();
      updateStatus();
    });
  }

  async function openTab(path, name, data = null) {
    if (files.has(path)) {
      activate(path);
      return;
    }
    if (!data) {
      try {
        data = await api.fileRead(path);
      } catch (err) {
        toast(err.message, 'error');
        return;
      }
    }
    const host = document.createElement('div');
    host.className = 'ce-host';
    editorsEl.appendChild(host);
    const cm = window.CodeMirror(host, {
      value: data.content,
      mode: editorMode(name),
      theme: state.theme,
      lineNumbers: true,
      lineWrapping: false,
      indentUnit: 4,
      tabSize: 4,
      indentWithTabs: false,
      matchBrackets: true,
      autoCloseBrackets: true,
      styleActiveLine: true,
      autofocus: false,
      extraKeys: {},
    });
    const file = {
      path, name, host, cm, dirty: false,
      truncated: !!data.truncated, size: data.size || 0,
    };
    cm.on('change', () => {
      if (!file.dirty) {
        file.dirty = true;
        renderTabs();
      }
      updateStatus();
    });
    cm.on('cursorActivity', () => {
      if (state.active === path) updateStatus();
    });
    if (!cm.options.search) cm.setOption('search', { bottom: false });
    cm.setOption('extraKeys', {
      'Ctrl-S': () => saveFile(file),
      'Cmd-S': () => saveFile(file),
      'Ctrl-F': () => cm.execCommand('find'),
      'Cmd-F': () => cm.execCommand('find'),
    });
    files.set(path, file);
    renderTabs();
    activate(path);
  }

  async function saveFile(file) {
    if (!file) return false;
    try {
      await api.fileWrite(file.path, file.cm.getValue());
      file.dirty = false;
      renderTabs();
      updateStatus();
      toast(`已保存 ${file.name}`, 'ok');
      return true;
    } catch (err) {
      toast(err.message, 'error');
      return false;
    }
  }

  async function closeTab(path) {
    const file = files.get(path);
    if (!file) return;
    if (file.dirty) {
      const ok = await confirmDialog({
        title: '关闭文件', message: `${file.name} 有未保存的修改，关闭会丢失修改。`, confirmText: '关闭', danger: true,
      });
      if (!ok) return;
    }
    file.host.remove();
    files.delete(path);
    if (state.active === path) {
      const rest = [...files.keys()];
      state.active = rest.length ? rest[rest.length - 1] : null;
      if (state.active) activate(state.active);
    }
    renderTabs();
    if (!files.size) {
      statusPath.textContent = '';
      statusMeta.textContent = '';
    } else {
      updateStatus();
    }
  }

  async function closeEditor() {
    const dirty = [...files.values()].filter((f) => f.dirty);
    if (dirty.length) {
      const ok = await confirmDialog({
        title: '关闭编辑器', message: `${dirty.length} 个文件有未保存修改，确定关闭吗？`, confirmText: '关闭', danger: true,
      });
      if (!ok) return;
    }
    overlay.remove();
  }

  async function refreshCurrent() {
    const file = activeFile();
    if (!file) return;
    if (file.dirty) {
      const ok = await confirmDialog({
        title: '刷新文件', message: `${file.name} 有未保存修改，刷新会丢失修改。`, confirmText: '刷新', danger: true,
      });
      if (!ok) return;
    }
    try {
      const data = await api.fileRead(file.path);
      file.cm.setValue(data.content);
      file.cm.clearHistory();
      file.dirty = false;
      file.truncated = !!data.truncated;
      file.size = data.size || 0;
      renderTabs();
      updateStatus();
      toast('已从服务器刷新', 'ok');
    } catch (err) {
      toast(err.message, 'error');
    }
  }

  function runEditorCommand(command) {
    const file = activeFile();
    if (!file) {
      toast('请先打开一个文件', 'warn');
      return;
    }
    file.cm.focus();
    try {
      file.cm.execCommand(command);
    } catch (err) {
      toast(`编辑器命令不可用：${err.message}`, 'error');
    }
  }

  function changeFont(delta) {
    state.fontSize = Math.max(11, Math.min(22, state.fontSize + delta));
    files.forEach((file) => {
      file.cm.getWrapperElement().style.fontSize = `${state.fontSize}px`;
      file.cm.refresh();
    });
    updateStatus();
  }

  function toggleTheme() {
    state.theme = state.theme === 'material-darker' ? 'base16-dark' : 'material-darker';
    files.forEach((file) => file.cm.setOption('theme', state.theme));
    updateStatus();
  }

  async function loadTree(dir, container) {
    let data;
    try {
      data = await api.files(dir);
    } catch (err) {
      const errEl = document.createElement('div');
      errEl.className = 'ce-tree-empty';
      errEl.textContent = err.message;
      container.appendChild(errEl);
      return false;
    }
    const items = (data.entries || []).slice().sort((a, b) => {
      if (a.dir !== b.dir) return a.dir ? -1 : 1;
      return a.name.localeCompare(b.name);
    });
    if (!items.length) {
      const empty = document.createElement('div');
      empty.className = 'ce-tree-empty';
      empty.textContent = '目录为空';
      container.appendChild(empty);
      return true;
    }
    for (const item of items) {
      if (item.dir) {
        const wrap = document.createElement('div');
        const row = document.createElement('div');
        row.className = 'ce-tree-row';
        row.innerHTML = `<span class="ce-arrow">▸</span><span class="ce-ficon">▸</span><span class="ce-fname">${esc(item.name)}</span>`;
        const children = document.createElement('div');
        children.className = 'ce-tree-children';
        children.hidden = true;
        row.addEventListener('click', async () => {
          if (children.hidden) {
            if (!children.dataset.loaded) {
              const ok = await loadTree(item.path, children);
              if (!ok) return;
              children.dataset.loaded = '1';
            }
            children.hidden = false;
            row.querySelector('.ce-arrow').textContent = '▾';
          } else {
            children.hidden = true;
            row.querySelector('.ce-arrow').textContent = '▸';
          }
        });
        wrap.append(row, children);
        container.appendChild(wrap);
      } else {
        const row = document.createElement('div');
        row.className = 'ce-tree-row file';
        row.innerHTML = `<span class="ce-ficon">·</span><span class="ce-fname">${esc(item.name)}</span>`;
        row.title = item.path;
        row.addEventListener('click', () => openTab(item.path, item.name));
        container.appendChild(row);
      }
    }
    return true;
  }

  overlay.querySelectorAll('[data-ce]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const action = btn.dataset.ce;
      if (action === 'save') await saveFile(activeFile());
      else if (action === 'save-all') {
        let ok = 0;
        for (const file of [...files.values()]) {
          if (file.dirty && await saveFile(file)) ok++;
        }
        if (ok) toast(`已保存 ${ok} 个文件`, 'ok');
      } else if (action === 'refresh') await refreshCurrent();
      else if (action === 'find') runEditorCommand('find');
      else if (action === 'replace') runEditorCommand('replace');
      else if (action === 'goto') runEditorCommand('jumpToLine');
      else if (action === 'font-down') changeFont(-1);
      else if (action === 'font-up') changeFont(1);
      else if (action === 'theme') toggleTheme();
      else if (action === 'close') await closeEditor();
    });
  });

  await loadTree(cwd || '/', treeEl);
  await openTab(entry.path, entry.name, initialData);
}

// Hi Panel · API 客户端
// 所有请求同源；写请求自动带上 X-CSRF-Token（CSRF Cookie 由服务端下发）。

export class ApiError extends Error {
  constructor(message, code = 0, status = 0, data = null) {
    super(message);
    this.name = 'ApiError';
    this.code = code;
    this.status = status;
    this.data = data;
  }
}

export function readCookie(name) {
  const prefix = name + '=';
  for (const part of document.cookie.split(';')) {
    const s = part.trim();
    if (s.startsWith(prefix)) return decodeURIComponent(s.slice(prefix.length));
  }
  return '';
}

async function request(path, options = {}) {
  const { method = 'GET', body, formData, headers = {}, raw = false } = options;
  const init = { method, credentials: 'same-origin', headers: { Accept: 'application/json', ...headers } };
  if (body !== undefined) {
    init.headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(body);
  } else if (formData !== undefined) {
    init.body = formData; // Content-Type 交给浏览器设置（含 boundary）
  }
  if (method !== 'GET' && method !== 'HEAD') {
    const csrf = readCookie('hp_csrf');
    if (csrf) init.headers['X-CSRF-Token'] = csrf;
  }
  let res;
  try {
    res = await fetch(path, init);
  } catch (err) {
    throw new ApiError('无法连接面板服务，请检查网络或服务是否在运行', 0, 0);
  }
  if (raw) {
    if (!res.ok) throw new ApiError(`下载失败（HTTP ${res.status}）`, 0, res.status);
    return res;
  }
  let payload = null;
  const text = await res.text();
  if (text) {
    try { payload = JSON.parse(text); } catch { payload = null; }
  }
  if (!res.ok || (payload && payload.code !== 0)) {
    const msg = (payload && payload.msg) || `请求失败（HTTP ${res.status}）`;
    const err = new ApiError(msg, payload?.code ?? 0, res.status, payload?.data ?? null);
    if (res.status === 401 && !path.startsWith('/api/auth/')) {
      window.dispatchEvent(new CustomEvent('hp:auth-expired'));
    }
    throw err;
  }
  return payload?.data;
}

export const api = {
  meta: () => request('/api/meta'),
  health: () => request('/api/health'),

  setup: (username, password, panelName) =>
    request('/api/auth/setup', { method: 'POST', body: { username, password, panel_name: panelName } }),
  login: (username, password, code = '') =>
    request('/api/auth/login', { method: 'POST', body: { username, password, code } }),
  logout: () => request('/api/auth/logout', { method: 'POST', body: {} }),
  me: () => request('/api/auth/me'),
  totpSetup: () => request('/api/auth/2fa/setup', { method: 'POST', body: {} }),
  totpEnable: (code) => request('/api/auth/2fa/enable', { method: 'POST', body: { code } }),
  totpDisable: (password, code) => request('/api/auth/2fa/disable', { method: 'POST', body: { password, code } }),
  totpRecovery: (password, code) => request('/api/auth/2fa/recovery', { method: 'POST', body: { password, code } }),
  sessions: () => request('/api/auth/sessions'),
  revokeSession: (id) => request('/api/auth/sessions/revoke', { method: 'POST', body: { id } }),
  me: () => request('/api/auth/me'),
  changePassword: (oldPassword, newPassword) =>
    request('/api/auth/change-password', { method: 'POST', body: { old_password: oldPassword, new_password: newPassword } }),

  overview: () => request('/api/system/overview'),
  processes: (limit = 100) => request(`/api/system/processes?limit=${limit}`),
  killProcess: (pid, signal = 'TERM') =>
    request('/api/system/processes/kill', { method: 'POST', body: { pid, signal, confirm: true } }),
  ports: () => request('/api/system/ports'),
  services: (q = '') => request(`/api/system/services?q=${encodeURIComponent(q)}`),
  serviceAction: (name, action) =>
    request('/api/system/services/action', { method: 'POST', body: { name, action, confirm: true } }),
  docker: () => request('/api/system/docker'),
  dockerAction: (id, action) => request('/api/system/docker/action', { method: 'POST', body: { id, action, confirm: true } }),
  dockerLogs: (id) => request(`/api/system/docker/logs?id=${encodeURIComponent(id)}`),
  systemInfo: () => request('/api/system/info'),
  checkUpdate: () => request('/api/system/update/check'),
  applyUpdate: () => request('/api/system/update/apply', { method: 'POST', body: { confirm: true } }),
  updateStatus: () => request('/api/system/update/status'),

  files: (path) => request(`/api/files?path=${encodeURIComponent(path)}`),
  fileStat: (path) => request(`/api/files/stat?path=${encodeURIComponent(path)}`),
  fileRead: (path) => request(`/api/files/read?path=${encodeURIComponent(path)}`),
  fileWrite: (path, content) => request('/api/files/write', { method: 'POST', body: { path, content } }),
  mkdir: (path) => request('/api/files/mkdir', { method: 'POST', body: { path } }),
  rename: (src, dst, overwrite = false) =>
    request('/api/files/rename', { method: 'POST', body: { src, dst, overwrite } }),
  chmod: (path, mode) => request('/api/files/chmod', { method: 'POST', body: { path, mode } }),
  remove: (paths) => request('/api/files/delete', { method: 'POST', body: { paths, confirm: true } }),
  upload: (path, file, onProgress) =>
    uploadFile(path, file, onProgress),
  compress: (paths, dest) => request('/api/files/compress', { method: 'POST', body: { paths, dest } }),
  extract: (path, dest) => request('/api/files/extract', { method: 'POST', body: { path, dest } }),
  downloadUrl: (path) => `/api/files/download?path=${encodeURIComponent(path)}`,

  sites: () => request('/api/sites'),
  createSite: (data) => request('/api/sites', { method: 'POST', body: data }),
  updateSite: (data) => request('/api/sites/update', { method: 'POST', body: data }),
  deleteSite: (domain, removeRoot) =>
    request('/api/sites/delete', { method: 'POST', body: { domain, remove_root: removeRoot, confirm: true } }),
  toggleSite: (domain, enabled) => request('/api/sites/toggle', { method: 'POST', body: { domain, enabled } }),
  siteConfig: (domain) => request(`/api/sites/config?domain=${encodeURIComponent(domain)}`),
  saveSiteConfig: (domain, content) => request('/api/sites/config', { method: 'POST', body: { domain, content } }),
  scanSites: () => request('/api/sites/scan'),
  importSite: (domain, root) => request('/api/sites/import', { method: 'POST', body: { domain, root } }),
  reloadNginx: () => request('/api/sites/reload', { method: 'POST', body: {} }),

  ssl: () => request('/api/ssl'),
  issueSSL: (domain, method, ca, webroot, domains = []) =>
    request('/api/ssl/issue', { method: 'POST', body: { domain, domains, method, ca, webroot } }),
  renewSSL: (domain, force = false) => request('/api/ssl/renew', { method: 'POST', body: { domain, force } }),
  autoRenewSSL: (domain, enabled) => request('/api/ssl/auto-renew', { method: 'POST', body: { domain, enabled } }),
  deleteSSL: (domain) => request('/api/ssl/delete', { method: 'POST', body: { domain } }),
  sslLiveLog: () => request('/api/ssl/live-log'),
  importSSL: (domain, domains, cert, key) => request('/api/ssl/import', { method: 'POST', body: { domain, domains, cert, key } }),
  installAcme: (email) => request('/api/ssl/install-acme', { method: 'POST', body: { email } }),
  checkDomain: (domain) => request(`/api/ssl/check-domain?domain=${encodeURIComponent(domain)}`),

  trash: () => request('/api/trash'),
  restoreTrash: (id) => request('/api/trash/restore', { method: 'POST', body: { id } }),
  purgeTrash: (id) => request('/api/trash/purge', { method: 'POST', body: { id } }),
  emptyTrash: () => request('/api/trash/empty', { method: 'POST' }),
  tasks: () => request('/api/tasks'),
  createTask: (data) => request('/api/tasks', { method: 'POST', body: data }),
  updateTask: (data) => request('/api/tasks/update', { method: 'POST', body: data }),
  toggleTask: (id, enabled) => request('/api/tasks/toggle', { method: 'POST', body: { id, enabled } }),
  deleteTask: (id) => request('/api/tasks/delete', { method: 'POST', body: { id, confirm: true } }),
  runTask: (id) => request('/api/tasks/run', { method: 'POST', body: { id } }),

  logSources: () => request('/api/logs/sources'),
  logs: (source, lines, q) =>
    request(`/api/logs?source=${encodeURIComponent(source)}&lines=${lines}&q=${encodeURIComponent(q || '')}`),
  audit: (limit = 80) => request(`/api/audit?limit=${limit}`),

  settings: () => request('/api/settings'),
  saveSettings: (data) => request('/api/settings', { method: 'POST', body: data }),
  security: () => request('/api/security'),
  saveSecurity: (data) => request('/api/security', { method: 'POST', body: data }),
  testAI: () => request('/api/ai/test', { method: 'POST', body: {} }),
  securityEvents: (limit = 100) => request(`/api/security/events?limit=${limit}`),
  analyzeSecurityEvent: (id) => request('/api/security/events/analyze', { method: 'POST', body: { id } }),
  handleSecurityEvent: (id, repair) => request('/api/security/events/handle', { method: 'POST', body: { id, repair } }),
  securityRescan: () => request('/api/security/fim/rescan', { method: 'POST', body: {} }),
  securityWhitelist: (path) => request('/api/security/fim/whitelist', { method: 'POST', body: { path } }),
  securityQuarantine: (path) => request('/api/security/fim/quarantine', { method: 'POST', body: { path } }),
  securityPause: (data) => request('/api/security/fim/pause', { method: 'POST', body: data }),
  backups: () => request('/api/backups'),
  createBackup: (data) => request('/api/backups/create', { method: 'POST', body: data }),
  deleteBackup: (id) => request('/api/backups/delete', { method: 'POST', body: { id } }),
  restoreBackup: (id, confirm) => request('/api/backups/restore', { method: 'POST', body: { id, confirm } }),
  saveBackupTime: (time, enabled) => request('/api/backups/settings', { method: 'POST', body: { time, enabled } }),

  apps: () => request('/api/apps'),
  activeTasks: () => request('/api/apps/active'),
  dbApps: () => request('/api/apps/db'),
  dbPort: (port) => request(`/api/apps/db/port?port=${encodeURIComponent(port)}`),
  installDB: (options) => request('/api/apps/db/install', { method: 'POST', body: options }),
  controlDB: (container, action) => request('/api/apps/db/control', { method: 'POST', body: { container, action } }),
  databases: () => request('/api/databases'),
  databaseList: (container) => request(`/api/databases/list?container=${encodeURIComponent(container)}`),
  createDatabase: (options) => request('/api/databases/create', { method: 'POST', body: options }),
  dropDatabase: (container, name) => request('/api/databases/drop', { method: 'POST', body: { container, name } }),
  backupDatabase: (container, name) => request('/api/databases/backup', { method: 'POST', body: { container, name } }),
  installApp: (id) => request('/api/apps/install', { method: 'POST', body: { id } }),
  installDocker: () => request('/api/apps/docker/install', { method: 'POST', body: {} }),
  appJob: (id) => request(`/api/apps/job?id=${encodeURIComponent(id)}`),
  appHistory: () => request('/api/apps/history'),
  controlApp: (id, action) => request('/api/apps/control', { method: 'POST', body: { id, action } }),
  phpApps: () => request('/api/apps/php'),
  phpPort: (port) => request(`/api/apps/php/port?port=${encodeURIComponent(port)}`),
  installPHP: (options) => request('/api/apps/php/install', { method: 'POST', body: options }),
  controlPHP: (container, action) => request('/api/apps/php/control', { method: 'POST', body: { container, action } }),
  appsCatalog: (refresh = false) => request(`/api/apps/catalog${refresh ? '?refresh=1' : ''}`),
  installRemoteApp: (options) => request('/api/apps/remote/install', { method: 'POST', body: options }),
  controlRemoteApp: (id, action) => request('/api/apps/remote/control', { method: 'POST', body: { id, action } }),
  removeRemoteApp: (id, deleteData = false) => request('/api/apps/remote/remove', { method: 'POST', body: { id, delete_data: deleteData, confirm: true } }),

  terminalInfo: () => request('/api/terminal/info'),
};

// 上传用 XHR 以获得进度条
function uploadFile(dir, file, onProgress) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('POST', '/api/files/upload');
    xhr.setRequestHeader('Accept', 'application/json');
    const csrf = readCookie('hp_csrf');
    if (csrf) xhr.setRequestHeader('X-CSRF-Token', csrf);
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && onProgress) onProgress(e.loaded / e.total);
    };
    xhr.onload = () => {
      let data = null;
      try { data = JSON.parse(xhr.responseText); } catch {}
      if (xhr.status >= 200 && xhr.status < 300 && data && data.code === 0) {
        resolve(data.data);
      } else {
        reject(new ApiError(data?.msg || `上传失败（HTTP ${xhr.status}）`, data?.code ?? 0, xhr.status));
      }
    };
    xhr.onerror = () => reject(new ApiError('上传失败：网络中断', 0, 0));
    const fd = new FormData();
    fd.append('path', dir);
    fd.append('file', file, file.name);
    xhr.send(fd);
  });
}

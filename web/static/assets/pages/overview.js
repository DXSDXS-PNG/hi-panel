// 概览页：CPU / 内存 / 磁盘 / 网络 / 负载 + 性能趋势图

import { api } from '../api.js';
import {
  esc, icon, fmtBytes, fmtRate, fmtNum, fmtDuration, clampPct, levelClass,
  sparkline, lineChart, toast, modal,
} from '../ui.js';

let timer = 0;
let chartCanvas = null;
let history = [];

export async function render(root, ctx) {
  root.innerHTML = `
    <div class="page">
      <div class="page-head">
        <div>
          <h2>概览</h2>
        </div>
        <div class="actions">
          <span class="badge badge-green"><i></i>运行正常</span>
          <button class="btn btn-ghost btn-sm" id="ov-refresh">${icon('refresh', 14)} 刷新</button>
        </div>
      </div>

      <div id="ov-notices"></div>

      <div class="grid grid-4">
        <div class="card stat">
          <div class="stat-top"><div class="stat-icon">${icon('cpu', 18)}</div><div class="stat-label">CPU 使用率</div></div>
          <div class="stat-value" id="ov-cpu">—<small>%</small></div>
          <div class="meter" id="ov-cpu-meter"><span style="width:0"></span></div>
          <div class="stat-sub" id="ov-cpu-sub"></div>
          <canvas class="spark-mini" id="ov-cpu-spark"></canvas>
          <div class="stat-pop">
            <div class="stat-pop-title">CPU</div>
            <div class="stat-pop-row"><span>型号</span><b id="ov-cpu-model">—</b></div>
            <div class="stat-pop-row"><span>核心</span><b id="ov-cpu-cores">—</b></div>
            <div class="stat-pop-row"><span>当前使用率</span><b id="ov-cpu-pct">—</b></div>
            <div class="stat-pop-row"><span>系统负载</span><b id="ov-cpu-load">—</b></div>
          </div>
        </div>
        <div class="card stat">
          <div class="stat-top"><div class="stat-icon">${icon('memory', 18)}</div><div class="stat-label">内存使用</div></div>
          <div class="stat-value" id="ov-mem">—<small>%</small></div>
          <div class="meter" id="ov-mem-meter"><span style="width:0"></span></div>
          <div class="stat-sub" id="ov-mem-sub"></div>
          <canvas class="spark-mini" id="ov-mem-spark"></canvas>
          <div class="stat-pop">
            <div class="stat-pop-title">内存</div>
            <div class="stat-pop-row"><span>总量</span><b id="ov-mem-total">—</b></div>
            <div class="stat-pop-row"><span>已用</span><b id="ov-mem-used">—</b></div>
            <div class="stat-pop-row"><span>空闲</span><b id="ov-mem-free">—</b></div>
            <div class="stat-pop-row"><span>可用</span><b id="ov-mem-avail">—</b></div>
            <div class="stat-pop-row"><span>交换分区</span><b id="ov-mem-swap">—</b></div>
          </div>
        </div>
        <div class="card stat">
          <div class="stat-top"><div class="stat-icon">${icon('disk', 18)}</div><div class="stat-label">磁盘占用</div></div>
          <div class="stat-value" id="ov-disk">—<small>%</small></div>
          <div class="meter" id="ov-disk-meter"><span style="width:0"></span></div>
          <div class="stat-sub" id="ov-disk-sub"></div>
          <div class="stat-pop">
            <div class="stat-pop-title">磁盘</div>
            <div class="stat-pop-row"><span>挂载点</span><b id="ov-disk-mount">—</b></div>
            <div class="stat-pop-row"><span>文件系统</span><b id="ov-disk-fs">—</b></div>
            <div class="stat-pop-row"><span>总量</span><b id="ov-disk-total">—</b></div>
            <div class="stat-pop-row"><span>已用</span><b id="ov-disk-used">—</b></div>
            <div class="stat-pop-row"><span>空闲</span><b id="ov-disk-free">—</b></div>
          </div>
        </div>
        <div class="card stat">
          <div class="stat-top"><div class="stat-icon">${icon('activity', 18)}</div><div class="stat-label">系统负载</div></div>
          <div class="stat-value" id="ov-load">—</div>
          <div class="stat-sub" id="ov-load-sub">1 / 5 / 15 分钟均值</div>
          <div class="stat-pop">
            <div class="stat-pop-title">系统负载</div>
            <div class="stat-pop-row"><span>1 分钟</span><b id="ov-load-1">—</b></div>
            <div class="stat-pop-row"><span>5 分钟</span><b id="ov-load-5">—</b></div>
            <div class="stat-pop-row"><span>15 分钟</span><b id="ov-load-15">—</b></div>
            <div class="stat-pop-row"><span>进程数</span><b id="ov-load-procs">—</b></div>
          </div>
        </div>
      </div>

      <div class="grid grid-2-1">
        <div class="card">
          <div class="card-head">
            <div><h3>性能趋势</h3></div>
            <div class="card-actions chart-legend">
              <span><i style="background:#2563eb"></i>CPU</span>
              <span><i style="background:#0ea5e9"></i>内存</span>
            </div>
          </div>
          <div class="card-body">
            <div class="chart-wrap"><canvas id="ov-chart"></canvas></div>
          </div>
        </div>
        <div class="card">
          <div class="card-head"><div><h3>服务器信息</h3></div></div>
          <div class="card-body">
            <dl class="kv" id="ov-info"></dl>
          </div>
        </div>
      </div>

      <div class="grid grid-3">
        <div class="card">
          <div class="card-head"><div><h3>网络流量</h3></div><span class="badge badge-blue">${icon('wifi', 12)}</span></div>
          <div class="card-body">
            <div class="grid grid-2">
              <div class="mini"><span class="k">下行速度</span><span class="v" id="ov-rx-rate">—</span></div>
              <div class="mini"><span class="k">上行速度</span><span class="v" id="ov-tx-rate">—</span></div>
              <div class="mini"><span class="k">累计下行</span><span class="v" id="ov-rx-total">—</span></div>
              <div class="mini"><span class="k">累计上行</span><span class="v" id="ov-tx-total">—</span></div>
            </div>
          </div>
        </div>

        <div class="card">
          <div class="card-head"><div><h3>磁盘空间</h3></div></div>
          <div class="card-body tight"><div id="ov-disks" class="empty" style="padding:30px"></div></div>
        </div>

        <div class="card">
          <div class="card-head"><div><h3>快捷操作</h3></div></div>
          <div class="card-body">
            <div class="list">
              <button class="list-row" data-go="files" style="border:none;background:none;text-align:left;cursor:pointer;width:100%">
                <span class="icon">${icon('folder', 15)}</span>
                <span class="meta"><strong>管理文件</strong><span>上传网站程序、在线编辑配置</span></span>
                <span class="tail">${icon('chevron-right', 15)}</span>
              </button>
              <button class="list-row" data-go="sites" style="border:none;background:none;text-align:left;cursor:pointer;width:100%">
                <span class="icon">${icon('globe', 15)}</span>
                <span class="meta"><strong>创建网站</strong><span>绑定域名，自动生成 Nginx 配置</span></span>
                <span class="tail">${icon('chevron-right', 15)}</span>
              </button>
              <button class="list-row" data-go="ssl" style="border:none;background:none;text-align:left;cursor:pointer;width:100%">
                <span class="icon">${icon('shield', 15)}</span>
                <span class="meta"><strong>申请免费证书</strong><span>自动 HTTPS，到期前自动续签</span></span>
                <span class="tail">${icon('chevron-right', 15)}</span>
              </button>
              <button class="list-row" data-go="terminal" style="border:none;background:none;text-align:left;cursor:pointer;width:100%">
                <span class="icon">${icon('terminal', 15)}</span>
                <span class="meta"><strong>打开终端</strong><span>需要时再回到命令行</span></span>
                <span class="tail">${icon('chevron-right', 15)}</span>
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>`;

  chartCanvas = document.getElementById('ov-chart');
  document.getElementById('ov-refresh').addEventListener('click', () => load(true));
  root.querySelectorAll('[data-go]').forEach((b) => {
    b.addEventListener('click', () => ctx.navigate(b.dataset.go));
  });

  async function load(manual = false) {
    try {
      const data = await api.overview();
      apply(data.snapshot, data.history || []);
      if (manual) toast('已刷新');
    } catch (err) {
      if (manual) toast(err.message, 'error');
    }
  }

  function apply(snap, hist) {
    if (!snap) return;
    history = hist;
    const cpu = clampPct(snap.cpu?.percent);
    setStat('ov-cpu', 'ov-cpu-meter', cpu);
    document.getElementById('ov-cpu-sub').textContent =
      `${snap.cpu?.cores || '?'} 核 · ${truncate(snap.cpu?.model || 'CPU', 26)}`;
    document.getElementById('ov-cpu-model').textContent = snap.cpu?.model || '—';
    document.getElementById('ov-cpu-cores').textContent = snap.cpu?.cores ? `${snap.cpu.cores} 核` : '—';
    document.getElementById('ov-cpu-pct').textContent = `${cpu.toFixed(1)}%`;
    document.getElementById('ov-cpu-load').textContent =
      (snap.load || [0, 0, 0]).map((v) => Number(v).toFixed(2)).join(' / ');

    const mem = clampPct(snap.mem?.percent);
    setStat('ov-mem', 'ov-mem-meter', mem);
    document.getElementById('ov-mem-sub').textContent =
      `${fmtBytes(snap.mem?.used)} / ${fmtBytes(snap.mem?.total)}`;
    document.getElementById('ov-mem-total').textContent = fmtBytes(snap.mem?.total);
    document.getElementById('ov-mem-used').textContent = fmtBytes(snap.mem?.used);
    document.getElementById('ov-mem-free').textContent = fmtBytes(snap.mem?.free);
    document.getElementById('ov-mem-avail').textContent = fmtBytes(snap.mem?.available);
    document.getElementById('ov-mem-swap').textContent = snap.swap?.total
      ? `${fmtBytes(snap.swap.used)} / ${fmtBytes(snap.swap.total)}`
      : '未启用';

    const disks = snap.disks || [];
    const primary = disks[0];
    const diskPct = clampPct(primary?.percent);
    setStat('ov-disk', 'ov-disk-meter', diskPct);
    document.getElementById('ov-disk-sub').textContent = primary
      ? `${primary.mount} · 剩余 ${fmtBytes(primary.free)}`
      : '未检测到磁盘';
    document.getElementById('ov-disk-mount').textContent = primary?.mount || '—';
    document.getElementById('ov-disk-fs').textContent = primary?.fs || '—';
    document.getElementById('ov-disk-total').textContent = primary ? fmtBytes(primary.total) : '—';
    document.getElementById('ov-disk-used').textContent = primary ? fmtBytes(primary.used) : '—';
    document.getElementById('ov-disk-free').textContent = primary ? fmtBytes(primary.free) : '—';

    const load = snap.load || [0, 0, 0];
    document.getElementById('ov-load').textContent = Number(load[0]).toFixed(2);
    document.getElementById('ov-load-sub').textContent =
      `${Number(load[0]).toFixed(2)} / ${Number(load[1]).toFixed(2)} / ${Number(load[2]).toFixed(2)}`;
    document.getElementById('ov-load-1').textContent = Number(load[0]).toFixed(2);
    document.getElementById('ov-load-5').textContent = Number(load[1]).toFixed(2);
    document.getElementById('ov-load-15').textContent = Number(load[2]).toFixed(2);
    document.getElementById('ov-load-procs').textContent = snap.processes ?? '—';

    document.getElementById('ov-rx-rate').textContent = fmtRate(snap.net?.rx_rate || 0);
    document.getElementById('ov-tx-rate').textContent = fmtRate(snap.net?.tx_rate || 0);
    document.getElementById('ov-rx-total').textContent = fmtBytes(snap.net?.rx_bytes || 0);
    document.getElementById('ov-tx-total').textContent = fmtBytes(snap.net?.tx_bytes || 0);

    document.getElementById('ov-info').innerHTML = [
      ['主机名', snap.hostname],
      ['系统', snap.os],
      ['内核', snap.kernel || '—'],
      ['架构', snap.arch],
      ['运行时长', fmtDuration(snap.uptime_sec)],
      ['进程数', fmtNum(snap.processes)],
      ['内存总量', fmtBytes(snap.mem?.total)],
      ['交换分区', snap.swap?.total ? `${fmtBytes(snap.swap.used)} / ${fmtBytes(snap.swap.total)}` : '未启用'],
    ].map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v ?? '—')}</dd>`).join('');

    renderDisks(disks);

    if (chartCanvas) {
      lineChart(chartCanvas, [
        { values: hist.map((p) => p.cpu), color: '#2563eb', fill: true },
        { values: hist.map((p) => p.mem), color: '#0ea5e9' },
      ], { max: 100, points: hist });
      sparkline(document.getElementById('ov-cpu-spark'), hist.map((p) => p.cpu), '#3b82f6');
      sparkline(document.getElementById('ov-mem-spark'), hist.map((p) => p.mem), '#0ea5e9');
    }
  }

  function setStat(valueId, meterId, pct) {
    document.getElementById(valueId).innerHTML = `${pct.toFixed(1)}<small>%</small>`;
    const meter = document.getElementById(meterId);
    meter.className = `meter ${levelClass(pct)}`;
    meter.querySelector('span').style.width = `${pct}%`;
  }

  function renderDisks(disks) {
    const box = document.getElementById('ov-disks');
    if (!box) return;
    if (!disks.length) {
      box.className = 'empty';
      box.innerHTML = `<div class="ico">${icon('disk', 22)}</div><h4>没有检测到磁盘</h4>`;
      return;
    }
    box.className = '';
    box.style.padding = '8px 16px 14px';
    box.innerHTML = disks.map((d) => `
      <div style="padding:10px 0;border-bottom:1px solid #eef2f8">
        <div style="display:flex;align-items:center;gap:8px;font-size:12.5px">
          <strong class="mono" style="font-weight:600">${esc(d.mount)}</strong>
          <span class="muted tiny">${esc(d.fs)}</span>
          <span class="right muted tiny">${fmtBytes(d.used)} / ${fmtBytes(d.total)}</span>
        </div>
        <div class="progress ${d.percent >= 90 ? 'red' : d.percent >= 75 ? 'amber' : 'green'}" style="margin-top:7px">
          <span style="width:${clampPct(d.percent)}%"></span>
        </div>
      </div>`).join('');
  }

  await load();
  timer = setInterval(() => load(false), 5000);
  ctx.onCleanup(() => clearInterval(timer));

  // 证书预警（异步，不阻塞首屏）
  api.ssl().then((data) => {
    const box = document.getElementById('ov-notices');
    if (!box) return;
    const bad = (data.certs || []).filter((c) => c.fail_count >= 3 || (c.days_left >= 0 && c.days_left < 7));
    if (!bad.length) return;
    box.innerHTML = `<div class="notice danger">${icon('alert', 18)}<div>
      <strong>证书需要关注：</strong>${bad.map((c) => `${esc(c.domain)}（${c.days_left} 天）`).join('、')}
      ${bad.some((c) => c.fail_count >= 3) ? '，自动续签连续失败，请到「SSL 证书」页面查看原因。' : '，请尽快续签。'}
    </div></div>`;
  }).catch(() => {});

  // 首次使用引导
  try {
    await api.sites();
  } catch { /* 忽略 */ }
}

function truncate(s, n) {
  const str = String(s || '');
  return str.length > n ? str.slice(0, n) + '…' : str;
}

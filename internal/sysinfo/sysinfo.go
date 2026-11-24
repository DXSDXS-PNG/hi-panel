// Package sysinfo 采集服务器基础指标（CPU / 内存 / 磁盘 / 网络 / 负载）。
//
// 采集只读 /proc 与系统调用，不执行任何外部命令，1 核 1G 机器上开销可以忽略。
package sysinfo

import (
	"runtime"
	"sync"
	"time"
)

// Usage 描述内存 / 交换分区使用情况。
type Usage struct {
	Total     uint64  `json:"total"`
	Used      uint64  `json:"used"`
	Free      uint64  `json:"free"`
	Available uint64  `json:"available"`
	Percent   float64 `json:"percent"`
}

// Disk 描述一个挂载点。
type Disk struct {
	Mount   string  `json:"mount"`
	FS      string  `json:"fs"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Free    uint64  `json:"free"`
	Percent float64 `json:"percent"`
}

// Net 描述累计流量与实时速率（字节 / 秒）。
type Net struct {
	RxBytes uint64  `json:"rx_bytes"`
	TxBytes uint64  `json:"tx_bytes"`
	RxRate  float64 `json:"rx_rate"`
	TxRate  float64 `json:"tx_rate"`
}

// CPU 描述处理器。
type CPU struct {
	Model   string  `json:"model"`
	Cores   int     `json:"cores"`
	Percent float64 `json:"percent"`
}

// Snapshot 是一次完整采样。
type Snapshot struct {
	Hostname  string     `json:"hostname"`
	OS        string     `json:"os"`
	Kernel    string     `json:"kernel"`
	Arch      string     `json:"arch"`
	UptimeSec int64      `json:"uptime_sec"`
	CPU       CPU        `json:"cpu"`
	Mem       Usage      `json:"mem"`
	Swap      Usage      `json:"swap"`
	Load      [3]float64 `json:"load"`
	Disks     []Disk     `json:"disks"`
	Net       Net        `json:"net"`
	Processes int        `json:"processes"`
	Time      time.Time  `json:"time"`
}

// Point 是用于折线图的历史采样点（轻量，只保留画图需要的字段）。
type Point struct {
	Time   int64   `json:"t"`
	CPU    float64 `json:"cpu"`
	Mem    float64 `json:"mem"`
	RxRate float64 `json:"rx"`
	TxRate float64 `json:"tx"`
	Load1  float64 `json:"load"`
}

// Collector 周期性采样并在内存里保留最近一段历史。
type Collector struct {
	interval time.Duration
	max      int

	mu      sync.RWMutex
	latest  Snapshot
	history []Point
	started bool

	// 平台采样需要的上一次累计值（各 OS 文件自行使用）。
	prevCPUTotal uint64
	prevCPUIdle  uint64
	prevRx       uint64
	prevTx       uint64
	prevAt       time.Time
	netReady     bool

	stop chan struct{}
	done chan struct{}
}

// New 创建采集器；interval 建议 2 秒。
func New(interval time.Duration, historyLen int) *Collector {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if historyLen <= 1 {
		historyLen = 150
	}
	c := &Collector{
		interval: interval,
		max:      historyLen,
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	// 先采样一次，保证首屏立即有数据。
	c.sampleOnce()
	return c
}

// Start 启动后台采样。
func (c *Collector) Start() {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return
	}
	c.started = true
	c.mu.Unlock()
	go c.loop()
}

// Close 停止采样。
func (c *Collector) Close() {
	select {
	case <-c.stop:
		return
	default:
		close(c.stop)
	}
	c.mu.RLock()
	started := c.started
	c.mu.RUnlock()
	if started {
		<-c.done
	}
}

// Latest 返回最近一次采样。
func (c *Collector) Latest() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.latest
}

// History 返回历史采样（时间正序）。
func (c *Collector) History() []Point {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]Point, len(c.history))
	copy(out, c.history)
	return out
}

func (c *Collector) loop() {
	defer close(c.done)
	t := time.NewTicker(c.interval)
	defer t.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-t.C:
			c.sampleOnce()
		}
	}
}

func (c *Collector) sampleOnce() {
	snap, err := c.sample()
	if err != nil {
		return
	}
	snap.Arch = runtime.GOARCH
	snap.Time = time.Now()
	c.mu.Lock()
	c.latest = snap
	c.history = append(c.history, Point{
		Time:   snap.Time.Unix(),
		CPU:    round1(snap.CPU.Percent),
		Mem:    round1(snap.Mem.Percent),
		RxRate: round1(snap.Net.RxRate),
		TxRate: round1(snap.Net.TxRate),
		Load1:  round1(snap.Load[0]),
	})
	if len(c.history) > c.max {
		c.history = append([]Point(nil), c.history[len(c.history)-c.max:]...)
	}
	c.mu.Unlock()
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}

// cpuPercent 由两次累计 tick 计算 CPU 使用率。
func (c *Collector) cpuPercent(total, idle uint64) float64 {
	prevTotal, prevIdle := c.prevCPUTotal, c.prevCPUIdle
	c.prevCPUTotal, c.prevCPUIdle = total, idle
	if prevTotal == 0 || total <= prevTotal {
		return 0
	}
	dt := total - prevTotal
	di := idle - prevIdle
	if di >= dt {
		return 0
	}
	return float64(dt-di) / float64(dt) * 100
}

// netRates 由两次累计流量计算速率。
func (c *Collector) netRates(rx, tx uint64, now time.Time) (rxRate, txRate float64) {
	if !c.netReady || c.prevAt.IsZero() {
		c.netReady = true
		c.prevRx, c.prevTx = rx, tx
		c.prevAt = now
		return 0, 0
	}
	secs := now.Sub(c.prevAt).Seconds()
	if secs <= 0.5 {
		secs = 1
	}
	if rx >= c.prevRx {
		rxRate = float64(rx-c.prevRx) / secs
	}
	if tx >= c.prevTx {
		txRate = float64(tx-c.prevTx) / secs
	}
	c.prevRx, c.prevTx, c.prevAt = rx, tx, now
	return rxRate, txRate
}

func pct(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used) / float64(total) * 100
}

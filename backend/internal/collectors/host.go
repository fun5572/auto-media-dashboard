package collectors

import (
	"bufio"
	"context"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"auto-media-dashboard/internal/state"
)

type HostCollector struct {
	mu          sync.Mutex
	prevTotal   uint64
	prevIdle    uint64
	hasPrevCPU  bool
	gdrivePath  string
}

func NewHostCollector(gdrivePath string) *HostCollector {
	return &HostCollector{gdrivePath: gdrivePath}
}

func (h *HostCollector) Collect(configuredIP string) state.HostInfo {
	hostname, _ := os.Hostname()
	cpuPct := h.readCPUPercent()
	memTotal, memUsed, memPct := readMemory()
	load1 := readLoad1()
	uptime := readUptime()
	diskRoot := readStatfs("/")
	gdrive := probeGDrive(h.gdrivePath)

	return state.HostInfo{
		ConfiguredIP:  configuredIP,
		Hostname:      hostname,
		UptimeSec:     uptime,
		CpuPercent:    cpuPct,
		MemUsedBytes:  memUsed,
		MemTotalBytes: memTotal,
		MemPercent:    memPct,
		Load1:         load1,
		DiskRoot:      diskRoot,
		GDrive:        gdrive,
		Traffic:       readTraffic("/traffic/traffic.json", time.Now().UTC()),
	}
}

func (h *HostCollector) readCPUPercent() float64 {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	if !scanner.Scan() {
		return 0
	}
	fields := strings.Fields(scanner.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0
	}

	var total, idle uint64
	for i := 1; i < len(fields); i++ {
		val, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			continue
		}
		total += val
		if i == 4 || i == 5 { // idle + iowait
			idle += val
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.hasPrevCPU {
		h.prevTotal = total
		h.prevIdle = idle
		h.hasPrevCPU = true
		return 0
	}
	dt := total - h.prevTotal
	di := idle - h.prevIdle
	h.prevTotal = total
	h.prevIdle = idle
	if dt == 0 {
		return 0
	}
	pct := float64(dt-di) / float64(dt) * 100.0
	if pct < 0 {
		return 0
	}
	return float64(int(pct*10)) / 10
}

func readMemory() (total, used uint64, pct float64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, 0
	}
	defer f.Close()

	var memTotal, memAvail uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "MemTotal:") {
			memTotal = parseMemLine(line)
		} else if strings.HasPrefix(line, "MemAvailable:") {
			memAvail = parseMemLine(line)
		}
		if memTotal > 0 && memAvail > 0 {
			break
		}
	}
	if memTotal == 0 {
		return 0, 0, 0
	}
	if memAvail > memTotal {
		memAvail = memTotal
	}
	used = memTotal - memAvail
	pct = float64(int(float64(used)/float64(memTotal)*1000)) / 10
	return memTotal, used, pct
}

func parseMemLine(line string) uint64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	kb, _ := strconv.ParseUint(fields[1], 10, 64)
	return kb * 1024
}

func readLoad1() float64 {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

func readUptime() uint64 {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	if v < 0 {
		return 0
	}
	return uint64(v)
}

func readStatfs(path string) state.DiskInfo {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return state.DiskInfo{Path: path}
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bavail * bsize
	var used uint64
	// Reserved blocks are free, but unavailable to the dashboard user.
	if st.Blocks > st.Bfree {
		used = (st.Blocks - st.Bfree) * bsize
	}
	var pct float64
	if total > 0 {
		pct = float64(int(float64(used)/float64(total)*1000)) / 10
	}
	return state.DiskInfo{
		Path:       path,
		UsedBytes:  used,
		TotalBytes: total,
		FreeBytes:  free,
		Percent:    pct,
	}
}

// probeGDrive runs directory & statfs checks inside a strict 1.2s timeout goroutine
// so a stalled Rclone FUSE mount can never block the dashboard server.
func probeGDrive(path string) state.GDriveStatus {
	res := state.GDriveStatus{
		Path:    path,
		Status:  "offline",
		TopDirs: []string{},
	}
	if path == "" {
		res.Error = "未配置挂载路径"
		return res
	}

	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()

	ch := make(chan state.GDriveStatus, 1)
	start := time.Now()
	go func() {
		out := state.GDriveStatus{
			Path:    path,
			Status:  "offline",
			TopDirs: []string{},
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			if err != nil {
				out.Error = err.Error()
			} else {
				out.Error = "挂载路径不是目录"
			}
			out.LatencyMs = float64(time.Since(start).Microseconds()) / 1000.0
			ch <- out
			return
		}

		f, err := os.Open(path)
		if err != nil {
			out.Error = err.Error()
			out.LatencyMs = float64(time.Since(start).Microseconds()) / 1000.0
			ch <- out
			return
		}
		names, err := f.Readdirnames(16)
		_ = f.Close()
		out.LatencyMs = float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0

		if err != nil && len(names) == 0 {
			out.Error = err.Error()
			ch <- out
			return
		}

		var dirs []string
		for _, n := range names {
			if !strings.HasPrefix(n, ".") {
				dirs = append(dirs, n)
			}
		}
		sort.Strings(dirs)
		if len(dirs) > 8 {
			dirs = dirs[:8]
		}
		out.TopDirs = dirs
		out.HasEntries = len(names) > 0
		if out.HasEntries {
			out.Status = "online"
		} else {
			out.Status = "offline"
			out.Error = "挂载目录为空"
		}

		disk := readStatfs(path)
		out.UsedBytes = disk.UsedBytes
		out.TotalBytes = disk.TotalBytes
		out.FreeBytes = disk.FreeBytes
		out.Percent = disk.Percent
		ch <- out
	}()

	select {
	case out := <-ch:
		return out
	case <-ctx.Done():
		res.Status = "timeout"
		res.LatencyMs = 1200
		res.Error = "FUSE 挂载响应超时 (>1.2s)"
		return res
	}
}

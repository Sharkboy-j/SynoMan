package main

import (
	"math"
	"sync"
	"time"
)

const (
	minIntervalMS     = 250
	defaultIntervalMS = 1000
	maxIntervalMS     = 5000
	capacity          = int(time.Hour/(minIntervalMS*time.Millisecond)) + 1
)

type SystemStats struct {
	ProcessUDP                                   bool
	Host, Model, Processor                       string
	CPU                                          float64
	Cores                                        []float64
	MemoryUsed, MemoryTotal, SwapUsed, SwapTotal uint64
	MemoryOccupied, MemoryCached                 uint64
	Disks, Volumes                               []StorageStats
	Network                                      []NetworkStats
	CPUTime                                      uint64 `json:"-"`
}

type StorageStats struct {
	HDD                     bool
	Name, Device, Model     string
	Busy, Read, Write, IOPS float64
	Used, Total             uint64
}

type NetworkStats struct {
	Physical bool
	Name     string
	Rx, Tx   float64
	Speed    int
	Up       bool
}

type ProcessStats struct {
	Rx, Tx            float64
	PID               int
	Start             uint64
	Name, User, State string
	CPU               float64
	Memory            uint64
	Read, Write       float64
	Threads           int
	IOAvailable       bool
}

type processKey struct {
	PID   int
	Start uint64
}

type request struct {
	SetIntervalMS int
	After         int64
	Seconds       int
	Selected      processKey
	Archive       bool
}

type point struct {
	IntervalMS                   int
	Rx, Tx                       uint64
	T                            int64
	CPU                          float32
	Cores                        []float32
	Memory, Swap                 uint64
	MemoryOccupied, MemoryCached uint64
	Storage                      map[string][4]float32
	Net                          map[string][2]float32
	Process                      *processMetrics `json:",omitempty"`
}

type closedProcess struct {
	ProcessStats
	Last int64
}

type response struct {
	IntervalMS int
	System     SystemStats
	Processes  []ProcessStats
	Closed     []closedProcess `json:",omitempty"`
	Points     []point
	Oldest     int64
	Reset      bool
}

type processMetrics [6]float32

type change struct {
	at      int64
	metrics processMetrics
}

type timeline struct {
	last    ProcessStats
	seen    int64
	changes []change
}

type history struct {
	mu          sync.Mutex
	settingsMu  sync.Mutex
	intervalMS  int
	reschedule  chan struct{}
	ready       chan struct{}
	ring        [capacity]point
	count, next int
	system      SystemStats
	processes   []ProcessStats
	lines       map[processKey]*timeline
}

func percent(n float64) float32 {
	return float32(math.Round(n*100) / 100)
}

func systemPoint(at int64, sys SystemStats) point {
	p := point{T: at, CPU: percent(sys.CPU), Memory: sys.MemoryUsed, Swap: sys.SwapUsed,
		MemoryOccupied: sys.MemoryOccupied, MemoryCached: sys.MemoryCached,
		Storage: make(map[string][4]float32), Net: make(map[string][2]float32)}
	for _, core := range sys.Cores {
		p.Cores = append(p.Cores, percent(core))
	}
	for _, group := range [][]StorageStats{sys.Disks, sys.Volumes} {
		for _, d := range group {
			p.Storage[d.Name] = [4]float32{percent(d.Busy), float32(math.Round(d.Read)), float32(math.Round(d.Write)), float32(math.Round(d.IOPS))}
		}
	}
	// На обзор попадают только физические HDD. Том содержит тот же ввод-вывод.
	var summed [4]float32
	var drives int
	for _, disk := range sys.Disks {
		if disk.HDD {
			drives++
			for i, measured := range p.Storage[disk.Name] {
				summed[i] += measured
			}
		}
	}
	if drives > 0 {
		summed[0] /= float32(drives)
		p.Storage["hdd"] = summed
	}
	for _, port := range sys.Network {
		if port.Physical {
			p.Rx += uint64(math.Round(port.Rx))
			p.Tx += uint64(math.Round(port.Tx))
		}
		p.Net[port.Name] = [2]float32{float32(math.Round(port.Rx)), float32(math.Round(port.Tx))}
	}
	return p
}

func (h *history) back(index int) point {
	return h.ring[(h.next+capacity-1-index)%capacity]
}

func (h *history) add(now time.Time, sys SystemStats, processes []ProcessStats, intervalMS int) {
	at := now.UnixMilli()
	frame := systemPoint(at, sys)
	frame.IntervalMS = intervalMS
	h.mu.Lock()
	defer h.mu.Unlock()
	previous := h.back(0).T
	if previous >= at {
		h.count = 0
		clear(h.ring[:])
		clear(h.lines)
	}
	// После смены частоты один час может содержать срезы с несколькими разными шагами.
	cutoff := at - time.Hour.Milliseconds()
	expired := false
	for h.count > 0 && (h.count == capacity || h.back(h.count-1).T < cutoff) {
		h.ring[(h.next+capacity-h.count)%capacity] = point{}
		h.count--
		expired = true
	}
	h.ring[h.next] = frame
	h.next = (h.next + 1) % capacity
	h.count++
	h.system, h.processes = sys, processes
	for _, p := range processes {
		key := processKey{p.PID, p.Start}
		line := h.lines[key]
		if line == nil {
			line = &timeline{}
			h.lines[key] = line
		}
		metrics := processMetrics{
			percent(p.CPU), float32(p.Memory),
			float32(math.Round(p.Read)), float32(math.Round(p.Write)),
			float32(math.Round(p.Rx)), float32(math.Round(p.Tx)),
		}
		if p.IOAvailable == false {
			metrics[2], metrics[3] = -1, -1
		}
		// У спящих процессов тысячи одинаковых отсчётов. Сохраняем изменения и границы пропусков.
		n := len(line.changes)
		if n > 0 && line.seen != previous {
			line.changes = append(line.changes, change{line.seen + 1, processMetrics{-1}})
		}
		if n == 0 || line.seen != previous || line.changes[n-1].metrics != metrics {
			line.changes = append(line.changes, change{at, metrics})
		}
		line.last, line.seen = p, at
	}
	if expired {
		oldest := h.back(h.count - 1).T
		for key, line := range h.lines {
			if line.seen < oldest {
				delete(h.lines, key)
				continue
			}
			// Оставляем последнее значение перед левой границей окна.
			for len(line.changes) > 1 && line.changes[1].at <= oldest {
				line.changes = line.changes[1:]
			}
		}
	}
	close(h.ready)
	h.ready = make(chan struct{})
}

func (h *history) snapshot(q request) response {
	h.mu.Lock()
	if h.count == 0 || q.After == h.back(0).T {
		ready := h.ready
		h.mu.Unlock()
		select {
		case <-ready:
		case <-time.After(maxIntervalMS*time.Millisecond + 2*time.Second):
		}
		h.mu.Lock()
	}
	defer h.mu.Unlock()
	if h.count == 0 {
		return response{IntervalMS: h.intervalMS}
	}
	last := h.back(0).T
	s := response{IntervalMS: h.intervalMS, System: h.system, Processes: h.processes, Oldest: h.back(h.count - 1).T}
	cutoff := max(s.Oldest, last-int64(q.Seconds)*1000)
	if q.After < s.Oldest || q.After > last {
		s.Reset = true
		q.After = 0
	}
	if q.Archive {
		for _, line := range h.lines {
			if line.seen >= cutoff && line.seen < last && line.seen >= q.After {
				s.Closed = append(s.Closed, closedProcess{line.last, line.seen})
			}
		}
	}
	count := 0
	for count < h.count && h.back(count).T >= cutoff && h.back(count).T > q.After {
		count++
	}
	// Левая опора графика нужна и при небольшом дрожании таймера на шаге длиной в окно.
	if q.After == 0 && count > 0 && count < h.count && h.back(count-1).T > cutoff {
		count++
	}
	s.Points = make([]point, count)
	line := h.lines[q.Selected]
	pos := -1
	if line != nil && count > 0 {
		// Поиск с конца для обычного запроса следующего отсчёта.
		pos = len(line.changes) - 1
		for pos >= 0 && line.changes[pos].at > h.back(count-1).T {
			pos--
		}
	}
	for i := range s.Points {
		p := h.back(count - i - 1)
		if line != nil && p.T <= line.seen {
			for pos+1 < len(line.changes) && line.changes[pos+1].at <= p.T {
				pos++
			}
			if pos >= 0 && line.changes[pos].metrics[0] >= 0 {
				metrics := line.changes[pos].metrics
				p.Process = &metrics
			}
		}
		s.Points[i] = p
	}
	return s
}

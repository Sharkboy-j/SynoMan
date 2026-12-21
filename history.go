package main

import (
	"math"
	"sync"
	"time"
	"unique"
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
	CPU, IOWait                                  float64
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

type groupMemory struct {
	Name         string
	Container    string `json:",omitempty"`
	Cache, Total uint64
}

type ProcessStats struct {
	Rx, Tx            float64
	PID               int
	Start             uint64
	Name, User, State string
	CPU               float64
	Memory            uint64
	Group             *groupMemory `json:",omitempty"`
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
	CPU, IOWait                  float32
	Cores                        []float32
	Memory, Swap                 uint64
	MemoryOccupied, MemoryCached uint64
	Storage                      map[string][4]float32
	Net                          map[string][2]float32
	Process                      *[8]float32 `json:",omitempty"`
	groups                       map[unique.Handle[string]][2]float32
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
	group   unique.Handle[string]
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
	p := point{T: at, CPU: percent(sys.CPU), IOWait: percent(sys.IOWait),
		Memory: sys.MemoryUsed, Swap: sys.SwapUsed,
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
	stored := &h.ring[h.next]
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
		// Кэш меняется сразу у всей группы. Храним пару счётчиков один раз за срез,
		// а в истории каждого PID отмечаем только смену группы.
		var group unique.Handle[string]
		if p.Group != nil {
			group = unique.Make(p.Group.Name)
			if stored.groups == nil {
				stored.groups = make(map[unique.Handle[string]][2]float32)
			}
			stored.groups[group] = [2]float32{float32(p.Group.Cache), float32(p.Group.Total)}
		}
		// У спящих процессов тысячи одинаковых отсчётов. Сохраняем изменения и границы пропусков.
		n := len(line.changes)
		if n > 0 && line.seen != previous {
			line.changes = append(line.changes, change{at: line.seen + 1, metrics: processMetrics{-1}})
		}
		if n == 0 || line.seen != previous || line.changes[n-1].metrics != metrics || line.changes[n-1].group != group {
			line.changes = append(line.changes, change{at: at, metrics: metrics, group: group})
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
				sample := line.changes[pos]
				metrics := [8]float32{6: -1, 7: -1}
				copy(metrics[:], sample.metrics[:])
				if memory, ok := p.groups[sample.group]; ok {
					metrics[6], metrics[7] = memory[0], memory[1]
				}
				p.Process = &metrics
			}
		}
		p.groups = nil
		s.Points[i] = p
	}
	return s
}

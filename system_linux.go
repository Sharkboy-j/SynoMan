package main

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type cpuTicks struct {
	busy, idle, ioWait uint64
}

type diskCounters struct {
	readSectors, writeSectors, operations, busyMillis uint64
}

type portCounters struct {
	name     string
	physical bool
	speed    int
	rx, tx   uint64
}

type systemCollector struct {
	previous, nextScan time.Time
	cpus               map[string]cpuTicks
	disks, volumes     []StorageStats
	diskIO             map[string]diskCounters
	traffic            map[string]portCounters
}

func systemText(path string) string {
	raw, _ := os.ReadFile(path)
	return strings.TrimSpace(string(raw))
}

func systemCounter(decimal string) uint64 {
	count, _ := strconv.ParseUint(decimal, 10, 64)
	return count
}

func systemDelta(current, previous uint64) uint64 {
	if current < previous {
		return 0
	}
	return current - previous
}

func (c *systemCollector) readCPU(stats *SystemStats) {
	current := make(map[string]cpuTicks)
	for _, line := range strings.Split(systemText("/proc/stat"), "\n") {
		if strings.HasPrefix(line, "cpu") == false {
			break
		}
		parts := strings.Fields(line)
		if len(parts) < 9 {
			continue
		}
		// Время guest уже входит в user и nice. Ожидание ввода-вывода не занимает процессор.
		var ticks cpuTicks
		for i, counter := range parts[1:9] {
			count := systemCounter(counter)
			switch i {
			case 3:
				ticks.idle = count
			case 4:
				ticks.ioWait = count
			default:
				ticks.busy += count
			}
		}
		name := parts[0]
		current[name] = ticks
		usage, ioWait := 0.0, 0.0
		if prev, ok := c.cpus[name]; ok {
			// В Linux счётчик iowait может уменьшаться. Суммируем только неотрицательные приращения.
			busy := systemDelta(ticks.busy, prev.busy)
			wait := systemDelta(ticks.ioWait, prev.ioWait)
			total := busy + wait + systemDelta(ticks.idle, prev.idle)
			if total > 0 {
				usage = 100 * float64(busy) / float64(total)
				ioWait = 100 * float64(wait) / float64(total)
			}
		}
		if name == "cpu" {
			stats.CPU, stats.IOWait = usage, ioWait
			stats.CPUTime = ticks.busy + ticks.idle + ticks.ioWait
		} else {
			stats.Cores = append(stats.Cores, usage)
		}
	}
	c.cpus = current
}

func readMemory(stats *SystemStats) {
	var available, free, buffers, cached, swapFree uint64
	var hasAvailable, hasFree bool
	for _, line := range strings.Split(systemText("/proc/meminfo"), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		switch parts[0] {
		case "MemTotal:":
			stats.MemoryTotal = systemCounter(parts[1]) * 1024
		case "MemAvailable:":
			available = systemCounter(parts[1]) * 1024
			hasAvailable = true
		case "MemFree:":
			free = systemCounter(parts[1]) * 1024
			hasFree = true
		case "Buffers:":
			buffers = systemCounter(parts[1]) * 1024
		case "Cached:":
			cached = systemCounter(parts[1]) * 1024
		case "SwapTotal:":
			stats.SwapTotal = systemCounter(parts[1]) * 1024
		case "SwapFree:":
			swapFree = systemCounter(parts[1]) * 1024
		}
	}
	// На старых ядрах без MemAvailable оцениваем доступную память по свободной памяти и кешу.
	if hasAvailable == false {
		available = free + buffers + cached
	}
	stats.MemoryUsed = systemDelta(stats.MemoryTotal, available)
	// Кэш уже входит в занятую физическую память, но частично доступен приложениям.
	stats.MemoryOccupied = stats.MemoryUsed
	if hasFree {
		stats.MemoryOccupied = systemDelta(stats.MemoryTotal, free)
	}
	stats.MemoryCached = min(cached, stats.MemoryOccupied)
	stats.SwapUsed = systemDelta(stats.SwapTotal, swapFree)
}

var volumePath = regexp.MustCompile(`^/volume[0-9]+$`)

func (c *systemCollector) scanStorage() {
	c.disks, c.volumes = nil, nil
	mapper := make(map[string]string)
	blocks, _ := os.ReadDir("/sys/block")
	for _, block := range blocks {
		name := block.Name()
		base := "/sys/block/" + name + "/"
		if strings.HasPrefix(name, "dm-") {
			mapper["/dev/mapper/"+systemText(base+"dm/name")] = name
			continue
		}
		if _, err := os.Stat(base + "device"); err != nil || name == "synoboot" {
			continue
		}
		size := systemCounter(systemText(base+"size")) * 512
		if size > 0 {
			c.disks = append(c.disks, StorageStats{Name: name, Device: name, HDD: systemText(base+"queue/rotational") == "1", Model: systemText(base + "device/model"), Total: size})
		}
	}
	for _, line := range strings.Split(systemText("/proc/self/mounts"), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 3 || volumePath.MatchString(parts[1]) == false {
			continue
		}
		// В Btrfs номер устройства из mountinfo виртуальный. Для счётчиков нужен dm-N самого тома.
		device := mapper[parts[0]]
		if device == "" {
			device = filepath.Base(parts[0])
		}
		c.volumes = append(c.volumes, StorageStats{Name: parts[1], Device: device, Model: parts[2]})
	}
}

func (c *systemCollector) readStorage(stats *SystemStats, seconds float64) {
	current := make(map[string]diskCounters)
	for _, line := range strings.Split(systemText("/proc/diskstats"), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 14 {
			continue
		}
		current[parts[2]] = diskCounters{
			readSectors:  systemCounter(parts[5]),
			writeSectors: systemCounter(parts[9]),
			operations:   systemCounter(parts[3]) + systemCounter(parts[7]),
			busyMillis:   systemCounter(parts[12]),
		}
	}
	update := func(storage StorageStats) StorageStats {
		prev, hadSample := c.diskIO[storage.Device]
		next, present := current[storage.Device]
		if present && hadSample && seconds > 0 {
			storage.Busy = math.Min(100, float64(systemDelta(next.busyMillis, prev.busyMillis))/(seconds*10))
			storage.Read = float64(systemDelta(next.readSectors, prev.readSectors)) * 512 / seconds
			storage.Write = float64(systemDelta(next.writeSectors, prev.writeSectors)) * 512 / seconds
			storage.IOPS = float64(systemDelta(next.operations, prev.operations)) / seconds
		}
		return storage
	}
	for _, disk := range c.disks {
		stats.Disks = append(stats.Disks, update(disk))
	}
	for _, volume := range c.volumes {
		var fs syscall.Statfs_t
		if syscall.Statfs(volume.Name, &fs) == nil {
			volume.Total = fs.Blocks * uint64(fs.Bsize)
			volume.Used = systemDelta(fs.Blocks, fs.Bfree) * uint64(fs.Bsize)
		}
		stats.Volumes = append(stats.Volumes, update(volume))
	}
	c.diskIO = current
}

func (c *systemCollector) readNetwork(stats *SystemStats, seconds float64, refresh bool) {
	current := make(map[string]portCounters, len(c.traffic))
	stats.Network = make([]NetworkStats, 0, len(c.traffic))
	for _, line := range strings.Split(systemText("/proc/net/dev"), "\n") {
		name, counters, ok := strings.Cut(line, ":")
		if ok == false {
			continue
		}
		parts := strings.Fields(counters)
		if len(parts) < 9 {
			continue
		}
		name = strings.TrimSpace(name)
		base := "/sys/class/net/" + name + "/"
		prev, hadSample := c.traffic[name]
		next := prev
		if hadSample == false {
			// В истории оставляем имя без всего буфера /proc/net/dev.
			next.name = strings.Clone(name)
		}
		if hadSample == false || refresh {
			_, err := os.Stat(base + "device")
			next.physical = err == nil
			next.speed = 0
		}
		port := NetworkStats{Name: next.name, Physical: next.physical}
		if port.Physical {
			port.Up = systemText(base+"carrier") == "1"
			if port.Up == false {
				next.speed = 0
			} else if next.speed == 0 {
				next.speed, _ = strconv.Atoi(systemText(base + "speed"))
				if next.speed < 0 || next.speed == 65535 {
					next.speed = 0
				}
			}
			port.Speed = next.speed
		} else {
			// Для lo и туннелей operstate может быть unknown при включённом интерфейсе.
			flags, _ := strconv.ParseUint(systemText(base+"flags"), 0, 32)
			port.Up = flags&syscall.IFF_UP != 0
		}
		next.rx, next.tx = systemCounter(parts[0]), systemCounter(parts[8])
		if hadSample && seconds > 0 {
			port.Rx = float64(systemDelta(next.rx, prev.rx)) / seconds
			port.Tx = float64(systemDelta(next.tx, prev.tx)) / seconds
		}
		current[next.name] = next
		stats.Network = append(stats.Network, port)
	}
	sort.Slice(stats.Network, func(i, j int) bool {
		a, b := stats.Network[i], stats.Network[j]
		if a.Physical != b.Physical {
			return a.Physical
		}
		return a.Name < b.Name
	})
	c.traffic = current
}

func (c *systemCollector) sample(now time.Time) SystemStats {
	refresh := now.Before(c.nextScan) == false
	if refresh {
		c.scanStorage()
		c.nextScan = now.Add(10 * time.Second)
	}
	var stats SystemStats
	seconds := now.Sub(c.previous).Seconds()
	c.previous = now
	c.readCPU(&stats)
	readMemory(&stats)
	c.readStorage(&stats, seconds)
	c.readNetwork(&stats, seconds, refresh)
	return stats
}

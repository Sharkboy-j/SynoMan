package main

import (
	"bytes"
	"math"
	"os"
	"os/user"
	"strconv"
	"syscall"
	"time"
)

type processCounters struct {
	start, ticks, read, write uint64
	name                      string
	ioAvailable               bool
}

type processCollector struct {
	network           processNetwork
	groups            map[string]*groupMemory
	containers        map[string]containerName
	previous, current map[int]processCounters
	lastSample        time.Time
	lastCPUTime       uint64
	users             map[uint32]string
	refreshUsers      time.Time
	buffer            [4096]byte
}

func (c *processCollector) username(dir int) string {
	var info syscall.Stat_t
	if syscall.Fstat(dir, &info) != nil {
		return "?"
	}
	if name, ok := c.users[info.Uid]; ok {
		return name
	}
	name := strconv.FormatUint(uint64(info.Uid), 10)
	if account, err := user.LookupId(name); err == nil {
		name = account.Username
	}
	c.users[info.Uid] = name
	return name
}

func (c *processCollector) readFile(dir int, name string) []byte {
	fd, err := syscall.Openat(dir, name, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = syscall.Close(fd) }()
	n, err := syscall.Read(fd, c.buffer[:])
	if err != nil || n == len(c.buffer) {
		return nil
	}
	return c.buffer[:n]
}

func parseProcessStat(raw []byte, p *ProcessStats, counters *processCounters) bool {
	// Имя в скобках может содержать пробелы и закрывающие скобки.
	left, right := bytes.IndexByte(raw, '('), bytes.LastIndexByte(raw, ')')
	if left < 0 || right <= left || right+2 >= len(raw) {
		return false
	}
	comm := raw[left+1 : right]
	if string(comm) != counters.name {
		counters.name = string(comm)
	}
	p.Name = counters.name

	// Индексы совпадают с номерами полей /proc/PID/stat, начиная с состояния.
	var fields [25][]byte
	rest := raw[right+2:]
	for i := 3; i < len(fields); i++ {
		var ok bool
		fields[i], rest, ok = bytes.Cut(rest, []byte(" "))
		if ok == false {
			return false
		}
	}
	userTicks, userErr := strconv.ParseUint(string(fields[14]), 10, 64)
	systemTicks, systemErr := strconv.ParseUint(string(fields[15]), 10, 64)
	threads, threadsErr := strconv.Atoi(string(fields[20]))
	start, startErr := strconv.ParseUint(string(fields[22]), 10, 64)
	pages, rssErr := strconv.ParseUint(string(fields[24]), 10, 64)
	if userErr != nil || systemErr != nil || threadsErr != nil || startErr != nil || rssErr != nil {
		return false
	}
	p.State = string(fields[3])
	p.Threads, p.Start, p.Memory = threads, start, pages*uint64(os.Getpagesize())
	counters.start, counters.ticks = start, userTicks+systemTicks
	return true
}

func processIOBytes(raw []byte, label string) (uint64, bool) {
	_, tail, found := bytes.Cut(raw, []byte(label))
	if found == false {
		return 0, false
	}
	line, _, _ := bytes.Cut(tail, []byte("\n"))
	count, err := strconv.ParseUint(string(bytes.TrimSpace(line)), 10, 64)
	return count, err == nil
}

func (c *processCollector) readProcess(proc int, entry string, p *ProcessStats, current *processCounters) bool {
	// Общий дескриптор не даст прочитать io уже другого процесса при повторном использовании PID.
	dir, err := syscall.Openat(proc, entry, syscall.O_DIRECTORY|syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer func() { _ = syscall.Close(dir) }()
	if parseProcessStat(c.readFile(dir, "stat"), p, current) == false {
		return false
	}
	p.User = c.username(dir)
	p.Group = c.processGroup(dir)
	if c.network.index(dir, p.PID) == false {
		p.Rx, p.Tx = -1, -1
	}
	rawIO := c.readFile(dir, "io")
	var readOK, writeOK bool
	current.read, readOK = processIOBytes(rawIO, "\nread_bytes:")
	current.write, writeOK = processIOBytes(rawIO, "\nwrite_bytes:")
	current.ioAvailable = readOK && writeOK
	p.IOAvailable = current.ioAvailable
	return true
}

func (c *processCollector) sample(now time.Time, cpuTime uint64) []ProcessStats {
	proc, err := os.Open("/proc")
	if err != nil {
		return nil
	}
	defer func() { _ = proc.Close() }()
	entries, err := proc.Readdirnames(-1)
	if err != nil {
		return nil
	}

	if c.previous == nil {
		c.groups = make(map[string]*groupMemory)
		c.previous = make(map[int]processCounters, len(entries))
		c.current = make(map[int]processCounters, len(entries))
	}
	if c.users == nil || now.Before(c.refreshUsers) == false {
		c.users = make(map[uint32]string)
		c.refreshUsers = now.Add(5 * time.Minute)
	}
	clear(c.current)
	clear(c.groups)
	c.network.begin()
	elapsed := now.Sub(c.lastSample).Seconds()
	procFD := int(proc.Fd())
	processes := make([]ProcessStats, 0, len(entries))
	for _, entry := range entries {
		if entry == "" || entry[0] < '0' || entry[0] > '9' {
			continue
		}
		pid, err := strconv.Atoi(entry)
		if err != nil {
			continue
		}
		old, known := c.previous[pid]
		current := processCounters{name: old.name}
		p := ProcessStats{PID: pid}
		if c.readProcess(procFD, entry, &p, &current) == false {
			continue
		}
		if known && old.start == current.start {
			if c.lastCPUTime > 0 && cpuTime > c.lastCPUTime {
				p.CPU = math.Min(100, 100*float64(systemDelta(current.ticks, old.ticks))/float64(cpuTime-c.lastCPUTime))
			}
			if elapsed > 0 && old.ioAvailable && p.IOAvailable {
				p.Read = float64(systemDelta(current.read, old.read)) / elapsed
				p.Write = float64(systemDelta(current.write, old.write)) / elapsed
			}
		}
		c.current[pid] = current
		processes = append(processes, p)
	}
	c.resolveContainers(now)
	c.network.apply(processes, elapsed)
	c.lastSample, c.lastCPUTime = now, cpuTime
	c.previous, c.current = c.current, c.previous
	return processes
}

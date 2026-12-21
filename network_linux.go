package main

import (
	"bytes"
	"log"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

type socketTotals struct{ rx, tx uint64 }

type processNetwork struct {
	namespace uint64
	owners    map[uint64]int
	tcp       map[uint64]socketTotals
	udp       *udpMeter
	tcpFailed bool
	entries   [8192]byte
	links     []string
}

func (n *processNetwork) begin() {
	if n.owners == nil {
		n.owners = make(map[uint64]int)
		var ns unix.Stat_t
		if unix.Stat("/proc/self/ns/net", &ns) == nil {
			n.namespace = ns.Ino
		}
	}
	clear(n.owners)
}

// Сокеты относятся к дескрипторам процесса, а не к его каталогу net, общему для всего сетевого пространства.
func (n *processNetwork) index(dir, pid int) bool {
	var ns unix.Stat_t
	if unix.Fstatat(dir, "ns/net", &ns, 0) != nil || ns.Ino != n.namespace {
		return false
	}
	fd, err := unix.Openat(dir, "fd", unix.O_DIRECTORY|unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer func() { _ = unix.Close(fd) }()
	var target [48]byte
	for {
		count, err := unix.ReadDirent(fd, n.entries[:])
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return false
		}
		if count == 0 {
			return true
		}
		_, _, n.links = syscall.ParseDirent(n.entries[:count], -1, n.links[:0])
		for _, name := range n.links {
			size, err := unix.Readlinkat(fd, name, target[:])
			if err == unix.ENOENT {
				continue
			}
			if err != nil {
				return false
			}
			if size < 10 || bytes.HasPrefix(target[:size], []byte("socket:[")) == false || target[size-1] != ']' {
				continue
			}
			inode, err := strconv.ParseUint(string(target[8:size-1]), 10, 64)
			if err != nil || inode == 0 {
				continue
			}
			if owner := n.owners[inode]; owner != 0 && owner != pid {
				// Унаследованный сокет с несколькими владельцами нельзя целиком приписать каждому из них.
				n.owners[inode] = -1
			} else {
				n.owners[inode] = pid
			}
		}
	}
}

func (n *processNetwork) apply(tasks []ProcessStats, seconds float64) {
	counters, err := tcpCounters()
	if err != nil && n.tcpFailed == false {
		log.Print("Счётчики TCP недоступны: ", err)
	}
	n.tcpFailed = err != nil
	previous := n.tcp
	n.tcp = counters
	totals := make(map[int]socketTotals)
	for inode, current := range counters {
		owner := n.owners[inode]
		if owner <= 0 {
			continue
		}
		old := previous[inode]
		sum := totals[owner]
		sum.rx += systemDelta(current.rx, old.rx)
		sum.tx += systemDelta(current.tx, old.tx)
		totals[owner] = sum
	}
	if n.udp != nil {
		for inode, traffic := range n.udp.take() {
			if owner := n.owners[inode]; owner > 0 {
				sum := totals[owner]
				sum.rx += traffic.rx
				sum.tx += traffic.tx
				totals[owner] = sum
			}
		}
	}
	for i := range tasks {
		p := &tasks[i]
		if p.Rx < 0 || err != nil || previous == nil || seconds <= 0 {
			p.Rx, p.Tx = -1, -1
			continue
		}
		total := totals[p.PID]
		p.Rx = float64(total.rx) / seconds
		p.Tx = float64(total.tx) / seconds
	}
}

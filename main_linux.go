package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	stateDir     = "/var/packages/TaskManager/var"
	socketPath   = stateDir + "/monitor.sock"
	intervalPath = stateDir + "/interval-ms"
)

type intervalReply struct {
	IntervalMS int
	Error      string `json:",omitempty"`
}

func validInterval(ms int) bool {
	switch ms {
	case minIntervalMS, 500, 1000, 2000, maxIntervalMS:
		return true
	}
	return false
}

func loadInterval() int {
	file, err := os.OpenFile(intervalPath, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return defaultIntervalMS
	}
	defer func() { _ = file.Close() }()
	raw, err := io.ReadAll(io.LimitReader(file, 6))
	if err != nil || len(raw) > 5 {
		return defaultIntervalMS
	}
	ms, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || validInterval(ms) == false {
		return defaultIntervalMS
	}
	return ms
}

func saveInterval(ms int) error {
	file, err := os.CreateTemp(stateDir, ".interval-ms-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if _, err = file.WriteString(strconv.Itoa(ms) + "\n"); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), intervalPath)
}

func (h *history) currentInterval() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.intervalMS
}

func (h *history) setInterval(ms int) intervalReply {
	// Сериализуем команды из разных окон без блокировки сбора на время записи.
	h.settingsMu.Lock()
	defer h.settingsMu.Unlock()
	if validInterval(ms) == false || saveInterval(ms) != nil {
		return intervalReply{IntervalMS: h.currentInterval(), Error: "interval"}
	}
	h.mu.Lock()
	h.intervalMS = ms
	h.mu.Unlock()
	select {
	case h.reschedule <- struct{}{}:
	default:
	}
	return intervalReply{IntervalMS: ms}
}

func (h *history) collect(udp *udpMeter) {
	var system systemCollector
	var tasks processCollector
	tasks.network.udp = udp
	host, _ := os.Hostname()
	model := systemText("/proc/sys/kernel/syno_hw_version")
	// На ARM64 в /proc/cpuinfo может отсутствовать название модели.
	processor := strings.ToUpper(runtime.GOARCH)
	for _, line := range strings.Split(systemText("/proc/cpuinfo"), "\n") {
		if strings.HasPrefix(line, "model name") {
			_, name, _ := strings.Cut(line, ":")
			processor = strings.TrimSpace(name)
			break
		}
	}
	stepMS := h.currentInterval()
	last := time.Now()
	next := last.Add(time.Duration(stepMS) * time.Millisecond)
	timer := time.NewTimer(time.Until(next))
	defer timer.Stop()
	initial := system.sample(last)
	tasks.sample(last, initial.CPUTime)
	for {
		select {
		case <-h.reschedule:
			// Не откладываем уже запланированный срез. При ускорении учитываем время от предыдущего.
			requested := h.currentInterval()
			earlier := last.Add(time.Duration(requested) * time.Millisecond)
			if earlier.Before(next) {
				if now := time.Now(); earlier.After(now) {
					next, stepMS = earlier, requested
				} else {
					next = now
				}
				timer.Reset(time.Until(next))
			}
			continue
		case <-timer.C:
		}
		last = time.Now()
		sys := system.sample(last)
		sys.Host, sys.Model, sys.Processor = host, model, processor
		processes := tasks.sample(last, sys.CPUTime)
		sys.ProcessUDP = udp != nil && udp.available.Load()
		h.add(last, sys, processes, stepMS)
		stepMS = h.currentInterval()
		step := time.Duration(stepMS) * time.Millisecond
		next = next.Add(step)
		if next.After(last) == false {
			next = last.Add(step)
		}
		timer.Reset(time.Until(next))
	}
}

func (h *history) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	var q request
	if json.NewDecoder(io.LimitReader(conn, 1024)).Decode(&q) != nil {
		return
	}
	if q.SetIntervalMS != 0 {
		_ = json.NewEncoder(conn).Encode(h.setInterval(q.SetIntervalMS))
		return
	}
	q.Seconds = min(max(q.Seconds, 5), 3600)
	_ = json.NewEncoder(conn).Encode(h.snapshot(q))
}

func run() error {
	if _, err := os.Stat(socketPath); err == nil {
		probe, err := net.DialTimeout("unix", socketPath, time.Second)
		if err == nil {
			_ = probe.Close()
			return errors.New("сборщик уже запущен")
		}
		if errors.Is(err, syscall.ECONNREFUSED) == false {
			return err
		}
		if err = os.Remove(socketPath); err != nil {
			return err
		}
	}
	udp, err := startUDP()
	if err != nil {
		log.Print("Учёт UDP недоступен: ", err)
	}
	if err = dropRawCapability(); err != nil {
		return err
	}
	syscall.Umask(0077)
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return err
	}
	defer func() { _ = listener.Close() }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	go func() { <-stop; _ = listener.Close() }()
	h := &history{
		lines: make(map[processKey]*timeline), ready: make(chan struct{}),
		intervalMS: loadInterval(), reschedule: make(chan struct{}, 1),
	}
	go h.collect(udp)
	slots := make(chan struct{}, 8)
	for {
		conn, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); h.serve(conn) }()
		default:
			_ = conn.Close()
		}
	}
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

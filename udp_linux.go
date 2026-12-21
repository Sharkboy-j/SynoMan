package main

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

type udpMeter struct {
	mu        sync.Mutex
	available atomic.Bool
	failed    bool
	bindings  map[netip.AddrPort]uint64
	excluded  map[int]bool
	bytes     map[uint64]socketTotals
}

// В tcp_info нет данных о UDP. Фильтр отдаёт только обычные заголовки IP и UDP.
// Сокет открывается без протокола и начинает получать заголовки лишь после блокировки фильтра.
func bindUDPHeaders(fd int) error {
	const (
		protocolOffset = 0xfffff000 // SKF_AD_OFF + SKF_AD_PROTOCOL
		loadByte       = unix.BPF_LD | unix.BPF_B | unix.BPF_ABS
		equal          = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
		limit          = unix.BPF_RET | unix.BPF_K
	)
	filters := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: protocolOffset},
		{Code: equal, K: unix.ETH_P_IP, Jf: 7},
		{Code: loadByte, K: 0},
		{Code: equal, K: 69, Jf: 9}, // IPv4 без опций
		{Code: loadByte, K: 9},
		{Code: equal, K: unix.IPPROTO_UDP, Jf: 7},
		{Code: unix.BPF_LD | unix.BPF_H | unix.BPF_ABS, K: 6},
		{Code: unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K, K: 8191, Jt: 5},
		{Code: limit, K: 28},
		{Code: equal, K: unix.ETH_P_IPV6, Jf: 3},
		{Code: loadByte, K: 6},
		{Code: equal, K: unix.IPPROTO_UDP, Jf: 1},
		{Code: limit, K: 48},
		{Code: limit, K: 0},
	}
	program := unix.SockFprog{Len: uint16(len(filters)), Filter: &filters[0]}
	if err := unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &program); err != nil {
		return err
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_LOCK_FILTER, 1); err != nil {
		return err
	}
	return unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: unix.ETH_P_ALL << 8})
}

// После открытия сокета сбрасываем CAP_NET_RAW во всех потоках до запуска сервера.
func dropRawCapability() error {
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var caps [2]unix.CapUserData
	if err := unix.Capget(&header, &caps[0]); err != nil {
		return err
	}
	const raw = 1 << unix.CAP_NET_RAW
	if caps[0].Permitted&raw == 0 {
		return nil
	}
	caps[0].Effective &^= raw
	caps[0].Permitted &^= raw
	caps[0].Inheritable &^= raw
	_, _, errno := syscall.AllThreadsSyscall(unix.SYS_CAPSET, uintptr(unsafe.Pointer(&header)), uintptr(unsafe.Pointer(&caps)), 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func startUDP() (*udpMeter, error) {
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err = bindUDPHeaders(fd); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	m := &udpMeter{}
	m.take()
	go m.receive(fd)
	return m, nil
}

func udpEndpoint(token string) (netip.AddrPort, bool) {
	address, portText, ok := strings.Cut(token, ":")
	if ok == false || (len(address) != 8 && len(address) != 32) {
		return netip.AddrPort{}, false
	}
	port, err := strconv.ParseUint(portText, 16, 16)
	if err != nil || port == 0 {
		return netip.AddrPort{}, false
	}
	var raw [16]byte
	length, err := hex.Decode(raw[:], []byte(address))
	if err != nil {
		return netip.AddrPort{}, false
	}
	// /proc/net/udp6 печатает каждый 32-битный блок в порядке байтов машины.
	for i := 0; i < length; i += 4 {
		binary.NativeEndian.PutUint32(raw[i:], binary.BigEndian.Uint32(raw[i:]))
	}
	addr, ok := netip.AddrFromSlice(raw[:length])
	return netip.AddrPortFrom(addr.Unmap(), uint16(port)), ok
}

func udpBindings() (map[netip.AddrPort]uint64, error) {
	sockets := make(map[netip.AddrPort]uint64)
	for _, path := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 10 {
				continue
			}
			endpoint, ok := udpEndpoint(fields[1])
			inode, err := strconv.ParseUint(fields[9], 10, 64)
			if ok == false || err != nil || inode == 0 {
				continue
			}
			if old, found := sockets[endpoint]; found && old != inode {
				sockets[endpoint] = 0
			} else {
				sockets[endpoint] = inode
			}
		}
	}
	return sockets, nil
}

func (m *udpMeter) take() map[uint64]socketTotals {
	bindings, err := udpBindings()
	devices, deviceErr := net.Interfaces()
	excluded := make(map[int]bool)
	// На DSM один и тот же пакет виден на ethN и на порту ovs_ethN.
	for _, port := range devices {
		if strings.HasPrefix(port.Name, "ovs_") {
			for _, lower := range devices {
				if "ovs_"+lower.Name == port.Name {
					excluded[lower.Index] = true
				}
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.available.Store(err == nil && deviceErr == nil && m.failed == false)
	m.bindings, m.excluded = bindings, excluded
	previous := m.bytes
	m.bytes = make(map[uint64]socketTotals)
	return previous
}

func (m *udpMeter) receive(fd int) {
	defer func() { _ = unix.Close(fd) }()
	var header [48]byte
	for {
		size, addr, err := unix.Recvfrom(fd, header[:], 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			log.Print("Получение статистики UDP прервано: ", err)
			m.mu.Lock()
			m.failed = true
			m.available.Store(false)
			m.mu.Unlock()
			return
		}
		device, ok := addr.(*unix.SockaddrLinklayer)
		if ok == false || (size != 28 && size != 48) || device.Pkttype == unix.PACKET_OTHERHOST {
			continue
		}
		udp := header[size-8 : size]
		length := binary.BigEndian.Uint16(udp[4:])
		if length <= 8 {
			continue
		}
		outgoing := device.Pkttype == unix.PACKET_OUTGOING
		addrSize := 4
		if size == 48 {
			addrSize = 16
		}
		offset := size - 8 - addrSize
		port := binary.BigEndian.Uint16(udp[2:])
		if outgoing {
			offset -= addrSize
			port = binary.BigEndian.Uint16(udp[:])
		}
		local, _ := netip.AddrFromSlice(header[offset : offset+addrSize])
		m.add(device.Ifindex, netip.AddrPortFrom(local.Unmap(), port), outgoing, uint64(length-8))
	}
}

func (m *udpMeter) add(index int, endpoint netip.AddrPort, outgoing bool, size uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.excluded[index] {
		return
	}
	inode, found := m.bindings[endpoint]
	if found == false {
		unspecified := netip.IPv6Unspecified()
		if endpoint.Addr().Is4() {
			unspecified = netip.IPv4Unspecified()
		}
		inode = m.bindings[netip.AddrPortFrom(unspecified, endpoint.Port())]
	}
	if inode == 0 {
		return
	}
	total := m.bytes[inode]
	if outgoing {
		total.tx += size
	} else {
		total.rx += size
	}
	m.bytes[inode] = total
}

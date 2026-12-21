package main

import (
	"encoding/binary"
	"syscall"
	"time"
)

// Linux UAPI 4.4, inet_diag.h и tcp.h. В syscall.TCPInfo нет расширенных счётчиков.
const (
	sockDiagByFamily       = 20
	inetDiagInfo           = 2
	inetDiagRequestSize    = 56
	inetDiagMessageSize    = 72
	tcpTimeWait            = 6
	tcpListen              = 10
	tcpBytesAckedOffset    = 120
	tcpBytesReceivedOffset = 128
	netlinkDumpInterrupted = 16
)

func parseTCPSocket(raw []byte, family byte, totals map[uint64]socketTotals) error {
	if len(raw) < inetDiagMessageSize || raw[0] != family {
		return syscall.EPROTO
	}
	order := binary.NativeEndian
	inode := uint64(order.Uint32(raw[68:72]))
	if inode == 0 || raw[1] == tcpTimeWait || raw[1] == tcpListen {
		return nil
	}
	attrs := raw[inetDiagMessageSize:]
	for len(attrs) >= syscall.NLA_HDRLEN {
		size := int(order.Uint16(attrs))
		aligned := (size + syscall.NLA_ALIGNTO - 1) &^ (syscall.NLA_ALIGNTO - 1)
		if size < syscall.NLA_HDRLEN || aligned > len(attrs) {
			return syscall.EPROTO
		}
		kind := order.Uint16(attrs[2:]) &^ (syscall.NLA_F_NESTED | syscall.NLA_F_NET_BYTEORDER)
		if kind == inetDiagInfo {
			info := attrs[syscall.NLA_HDRLEN:size]
			if len(info) < tcpBytesReceivedOffset+8 {
				return syscall.EOPNOTSUPP
			}
			totals[inode] = socketTotals{
				rx: order.Uint64(info[tcpBytesReceivedOffset:]),
				tx: order.Uint64(info[tcpBytesAckedOffset:]),
			}
			return nil
		}
		attrs = attrs[aligned:]
	}
	return syscall.EPROTO
}

func readTCPFamily(fd int, family byte, buf []byte, deadline time.Time, totals map[uint64]socketTotals) error {
	order := binary.NativeEndian
	var request [syscall.NLMSG_HDRLEN + inetDiagRequestSize]byte
	order.PutUint32(request[:], uint32(len(request)))
	order.PutUint16(request[4:], sockDiagByFamily)
	order.PutUint16(request[6:], syscall.NLM_F_REQUEST|syscall.NLM_F_DUMP)
	order.PutUint32(request[8:], uint32(family))
	diag := request[syscall.NLMSG_HDRLEN:]
	diag[0], diag[1], diag[2] = family, syscall.IPPROTO_TCP, 1<<(inetDiagInfo-1)
	order.PutUint32(diag[4:], ^uint32(1<<tcpTimeWait|1<<tcpListen))
	kernel := &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}
	if err := syscall.Sendto(fd, request[:], syscall.MSG_DONTWAIT, kernel); err != nil {
		return err
	}

	for time.Now().Before(deadline) {
		n, _, flags, from, err := syscall.Recvmsg(fd, buf, nil, 0)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		sender, ok := from.(*syscall.SockaddrNetlink)
		if ok == false || sender.Pid != 0 || n < syscall.NLMSG_HDRLEN || flags&syscall.MSG_TRUNC != 0 {
			return syscall.EPROTO
		}
		messages, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return err
		}
		for _, msg := range messages {
			if msg.Header.Seq != uint32(family) || msg.Header.Flags&netlinkDumpInterrupted != 0 {
				return syscall.EPROTO
			}
			switch msg.Header.Type {
			case sockDiagByFamily:
				if err := parseTCPSocket(msg.Data, family, totals); err != nil {
					return err
				}
			case syscall.NLMSG_DONE, syscall.NLMSG_ERROR:
				// Даже NLMSG_DONE содержит результат обхода таблицы сокетов.
				if len(msg.Data) < 4 {
					return syscall.EPROTO
				}
				if status := int32(order.Uint32(msg.Data)); status < 0 {
					return syscall.Errno(-status)
				} else if status > 0 {
					return syscall.EPROTO
				}
				if msg.Header.Type == syscall.NLMSG_DONE {
					return nil
				}
			case syscall.NLMSG_NOOP:
				continue
			case syscall.NLMSG_OVERRUN:
				return syscall.ENOBUFS
			default:
				return syscall.EPROTO
			}
		}
	}
	return syscall.ETIMEDOUT
}

func tcpCounters() (map[uint64]socketTotals, error) {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_INET_DIAG)
	if err != nil {
		return nil, err
	}
	defer func() { _ = syscall.Close(fd) }()
	timeout := syscall.NsecToTimeval(int64(50 * time.Millisecond))
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &timeout); err != nil {
		return nil, err
	}
	totals := make(map[uint64]socketTotals)
	buf := make([]byte, 32768)
	deadline := time.Now().Add(150 * time.Millisecond)
	for _, family := range []byte{syscall.AF_INET, syscall.AF_INET6} {
		if err := readTCPFamily(fd, family, buf, deadline, totals); err != nil {
			return nil, err
		}
	}
	return totals, nil
}

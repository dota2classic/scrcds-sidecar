//go:build linux

package netprobe

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func Echo(targets []netip.Addr, timeout time.Duration) (map[netip.Addr]time.Duration, error) {
	conn, err := listen()
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	r := newRound(targets, timeout)
	for seq, target := range targets {
		if !target.Is4() {
			continue
		}
		at := time.Now()
		if _, err := conn.WriteToUDPAddrPort(echoRequest(seq), netip.AddrPortFrom(target, 0)); err == nil {
			r.markSent(seq, at)
		}
	}
	packet := make([]byte, 1500)
	oob := make([]byte, unix.CmsgSpace(binary.Size(unix.Timespec{})))
	for r.pending > 0 {
		n, oobn, _, from, err := conn.ReadMsgUDPAddrPort(packet, oob)
		if err != nil {
			break
		}
		r.receive(packet[:n], from.Addr(), receivedAt(oob[:oobn]))
	}
	return r.rtts, nil
}

func listen() (*net.UDPConn, error) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.IPPROTO_ICMP)
	if err != nil {
		return nil, fmt.Errorf("unprivileged ICMP socket (net.ipv4.ping_group_range): %w", err)
	}
	file := os.NewFile(uintptr(fd), "icmp-echo")
	defer file.Close()
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_TIMESTAMPNS, 1); err != nil {
		return nil, err
	}
	pc, err := net.FilePacketConn(file)
	if err != nil {
		return nil, err
	}
	conn, ok := pc.(*net.UDPConn)
	if !ok {
		pc.Close()
		return nil, fmt.Errorf("unexpected ICMP socket type %T", pc)
	}
	return conn, nil
}

func receivedAt(oob []byte) time.Time {
	messages, err := unix.ParseSocketControlMessage(oob)
	if err == nil {
		for _, m := range messages {
			var ts unix.Timespec
			if m.Header.Level == unix.SOL_SOCKET && m.Header.Type == unix.SCM_TIMESTAMPNS &&
				binary.Read(bytes.NewReader(m.Data), binary.NativeEndian, &ts) == nil {
				return time.Unix(ts.Unix())
			}
		}
	}
	return time.Now()
}

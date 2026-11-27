//go:build linux

package netprobe

import (
	"errors"
	"net/netip"
	"syscall"
	"testing"
	"time"
)

func TestEchoMeasuresLoopbackThroughUnprivilegedSocket(t *testing.T) {
	loopback := netip.MustParseAddr("127.0.0.1")
	rtts, err := Echo([]netip.Addr{loopback}, 300*time.Millisecond)
	if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
		t.Skipf("unprivileged ICMP disabled on this host: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if rtt, ok := rtts[loopback]; !ok || rtt <= 0 || rtt > 300*time.Millisecond {
		t.Fatalf("loopback rtt missing or out of range: %v", rtts)
	}
}

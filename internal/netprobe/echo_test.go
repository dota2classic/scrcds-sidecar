package netprobe

import (
	"net/netip"
	"testing"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

func TestRoundKeepsOnlyMatchingRepliesAndOmitsSilentTargets(t *testing.T) {
	answering, silent := netip.MustParseAddr("203.0.113.1"), netip.MustParseAddr("203.0.113.2")
	r := newRound([]netip.Addr{answering, silent}, time.Second)
	start := time.Now()
	r.markSent(0, start)
	r.markSent(1, start)
	reply := func(seq int) []byte {
		b, _ := (&icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.Echo{Seq: seq}}).Marshal(nil)
		return b
	}
	r.receive(reply(1), answering, start.Add(5*time.Millisecond))
	r.receive(reply(0), answering, start.Add(40*time.Millisecond))
	r.receive(reply(0), answering, start.Add(90*time.Millisecond))
	if len(r.rtts) != 1 || r.rtts[answering] != 40*time.Millisecond || r.pending != 1 {
		t.Fatalf("unexpected round result: %v pending=%d", r.rtts, r.pending)
	}
}

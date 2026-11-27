package netprobe

import (
	"net/netip"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

const icmpv4Protocol = 1

type round struct {
	targets []netip.Addr
	sent    []time.Time
	pending int
	rtts    map[netip.Addr]time.Duration
	timeout time.Duration
}

func newRound(targets []netip.Addr, timeout time.Duration) *round {
	return &round{targets: targets, sent: make([]time.Time, len(targets)), rtts: make(map[netip.Addr]time.Duration, len(targets)), timeout: timeout}
}

func echoRequest(seq int) []byte {
	msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{Seq: seq, Data: []byte("d2c-rtt")}}
	b, _ := msg.Marshal(nil)
	return b
}

func (r *round) markSent(seq int, at time.Time) {
	r.sent[seq] = at
	r.pending++
}

func (r *round) receive(packet []byte, from netip.Addr, at time.Time) {
	msg, err := icmp.ParseMessage(icmpv4Protocol, packet)
	if err != nil || msg.Type != ipv4.ICMPTypeEchoReply {
		return
	}
	echo, ok := msg.Body.(*icmp.Echo)
	if !ok || echo.Seq < 0 || echo.Seq >= len(r.targets) || r.sent[echo.Seq].IsZero() {
		return
	}
	if r.targets[echo.Seq] != from.Unmap() {
		return
	}
	rtt := at.Sub(r.sent[echo.Seq])
	r.sent[echo.Seq] = time.Time{}
	r.pending--
	if rtt > 0 && rtt <= r.timeout {
		r.rtts[r.targets[echo.Seq]] = rtt
	}
}

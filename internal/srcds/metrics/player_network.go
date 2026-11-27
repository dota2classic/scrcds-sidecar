package metrics

import (
	"cmp"
	"log"
	"net/netip"
	"os"
	"sidecar/internal/netinfo"
	"sidecar/internal/netprobe"
	"sync/atomic"
	"time"
)

const rttTimeout = time.Second

var (
	networkDB        atomic.Pointer[netinfo.DB]
	networkInfoCache = map[netip.Addr]netinfo.Info{}

	rttProber = &prober{requests: make(chan []netip.Addr, 1)}
)

func loadNetworkDB() {
	db, err := netinfo.Load(cmp.Or(os.Getenv("IPDB_DIR"), "/ipdb"))
	if err != nil {
		log.Printf("Player network attribution degraded: %v", err)
	}
	networkDB.Store(db)
}

func networkInfo(addr netip.Addr) netinfo.Info {
	if info, ok := networkInfoCache[addr]; ok {
		return info
	}
	db := networkDB.Load()
	if db == nil || !addr.IsValid() {
		return netinfo.Info{}
	}
	info := db.Lookup(addr)
	networkInfoCache[addr] = info
	return info
}

type prober struct {
	requests chan []netip.Addr
	rtts     atomic.Pointer[map[netip.Addr]float64]
}

func (p *prober) request(targets []netip.Addr) {
	select {
	case p.requests <- targets:
	default:
	}
}

func (p *prober) latest() map[netip.Addr]float64 {
	if rtts := p.rtts.Load(); rtts != nil {
		return *rtts
	}
	return nil
}

func (p *prober) run() {
	failing := false
	for targets := range p.requests {
		rtts := map[netip.Addr]float64{}
		if len(targets) > 0 {
			measured, err := netprobe.Echo(targets, rttTimeout)
			if err != nil && !failing {
				log.Printf("Player RTT probe unavailable: %v", err)
			}
			failing = err != nil
			for addr, rtt := range measured {
				rtts[addr] = float64(rtt) / float64(time.Millisecond)
			}
		}
		p.rtts.Store(&rtts)
	}
}

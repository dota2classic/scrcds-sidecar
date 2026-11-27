//go:build !linux

package netprobe

import (
	"errors"
	"net/netip"
	"time"
)

func Echo(targets []netip.Addr, timeout time.Duration) (map[netip.Addr]time.Duration, error) {
	return nil, errors.ErrUnsupported
}

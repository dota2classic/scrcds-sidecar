package netinfo

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	ASNFile        = "ip2asn-v4.tsv.gz"
	DatacenterFile = "datacenter-ipv4.txt"
	VPNFile        = "vpn-ipv4.txt"
	HostingASNFile = "hosting-asn.txt"

	Residential = "residential"
	Hosting     = "hosting"
	VPN         = "vpn"
)

type Info struct {
	ASN         string
	Country     string
	NetworkType string
}

type asnRange struct {
	first, last, asn uint32
	country          [2]byte
}

type span struct{ first, last uint32 }

type DB struct {
	asns        []asnRange
	datacenters []span
	vpns        []span
	hostingASNs map[uint32]struct{}
	classified  bool
}

func Load(dir string) (*DB, error) {
	db := &DB{}
	if dir == "" {
		return db, errors.New("no IP database directory configured")
	}
	var errs []error
	collect := func(err error) bool {
		if err != nil {
			errs = append(errs, err)
		}
		return err == nil
	}
	collect(readFile(filepath.Join(dir, ASNFile), true, func(r io.Reader) (err error) { db.asns, err = parseASNTable(r); return }))
	for name, dst := range map[string]*[]span{DatacenterFile: &db.datacenters, VPNFile: &db.vpns} {
		if collect(readFile(filepath.Join(dir, name), false, func(r io.Reader) (err error) { *dst, err = parseCIDRList(r); return })) {
			db.classified = true
		}
	}
	if collect(readFile(filepath.Join(dir, HostingASNFile), false, func(r io.Reader) (err error) { db.hostingASNs, err = parseASNList(r); return })) {
		db.classified = true
	}
	return db, errors.Join(errs...)
}

func (db *DB) Lookup(addr netip.Addr) Info {
	addr = addr.Unmap()
	if !addr.Is4() {
		return Info{}
	}
	ip := toUint32(addr)
	var info Info
	var asn uint32
	if i, found := slices.BinarySearchFunc(db.asns, ip, func(r asnRange, ip uint32) int { return cmpRange(r.first, r.last, ip) }); found {
		asn = db.asns[i].asn
		info.ASN = strconv.FormatUint(uint64(asn), 10)
		if c := db.asns[i].country; c[0] != 0 {
			info.Country = string(c[:])
		}
	}
	if !db.classified {
		return info
	}
	_, hostingASN := db.hostingASNs[asn]
	switch {
	case contains(db.vpns, ip):
		info.NetworkType = VPN
	case contains(db.datacenters, ip) || (asn != 0 && hostingASN):
		info.NetworkType = Hosting
	default:
		info.NetworkType = Residential
	}
	return info
}

func readFile(path string, gzipped bool, parse func(io.Reader) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	if gzipped {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		defer gz.Close()
		r = gz
	}
	if err := parse(bufio.NewReaderSize(r, 1<<16)); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func parseASNTable(r io.Reader) ([]asnRange, error) {
	var out []asnRange
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		cols := strings.SplitN(scanner.Text(), "\t", 5)
		if len(cols) < 4 {
			continue
		}
		first, err1 := netip.ParseAddr(cols[0])
		last, err2 := netip.ParseAddr(cols[1])
		asn, err3 := strconv.ParseUint(cols[2], 10, 32)
		if err1 != nil || err2 != nil || err3 != nil || asn == 0 || !first.Is4() || !last.Is4() {
			continue
		}
		r := asnRange{first: toUint32(first), last: toUint32(last), asn: uint32(asn)}
		if c := cols[3]; len(c) == 2 && 'A' <= c[0] && c[0] <= 'Z' && 'A' <= c[1] && c[1] <= 'Z' {
			r.country = [2]byte{cols[3][0], cols[3][1]}
		}
		out = append(out, r)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b asnRange) int { return cmp.Compare(a.first, b.first) })
	return out, nil
}

func parseCIDRList(r io.Reader) ([]span, error) {
	var spans []span
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(scanner.Text()))
		if err != nil || !prefix.Addr().Is4() {
			continue
		}
		first := toUint32(prefix.Masked().Addr())
		spans = append(spans, span{first, first | ^uint32(0)>>prefix.Bits()})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.first, b.first) })
	merged := spans[:0]
	for _, s := range spans {
		if n := len(merged); n > 0 && uint64(s.first) <= uint64(merged[n-1].last)+1 {
			merged[n-1].last = max(merged[n-1].last, s.last)
			continue
		}
		merged = append(merged, s)
	}
	return merged, nil
}

func parseASNList(r io.Reader) (map[uint32]struct{}, error) {
	out := map[uint32]struct{}{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		field, _, _ := strings.Cut(scanner.Text(), "#")
		field = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(field)), "AS")
		if asn, err := strconv.ParseUint(field, 10, 32); err == nil && asn != 0 {
			out[uint32(asn)] = struct{}{}
		}
	}
	return out, scanner.Err()
}

func contains(spans []span, ip uint32) bool {
	_, found := slices.BinarySearchFunc(spans, ip, func(s span, ip uint32) int { return cmpRange(s.first, s.last, ip) })
	return found
}

func cmpRange(first, last, ip uint32) int {
	switch {
	case last < ip:
		return -1
	case first > ip:
		return 1
	}
	return 0
}

func toUint32(addr netip.Addr) uint32 {
	b := addr.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

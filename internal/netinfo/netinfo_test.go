package netinfo

import (
	"compress/gzip"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestLookupAttributesAndClassifies(t *testing.T) {
	dir := t.TempDir()
	writeGzip(t, filepath.Join(dir, ASNFile), "5.0.0.0\t5.0.0.255\t12389\tRU\tROSTELECOM-AS\n"+
		"6.0.0.0\t6.0.255.255\t210644\tRU\tAEZA-AS\n"+
		"7.0.0.0\t7.0.0.255\t9009\tRO\tM247\n"+
		"8.0.0.0\t8.0.0.255\t0\tNone\tNot routed\n")
	writeFile(t, filepath.Join(dir, DatacenterFile), "7.0.0.0/24\n")
	writeFile(t, filepath.Join(dir, VPNFile), "7.0.0.128/25\n")
	writeFile(t, filepath.Join(dir, HostingASNFile), "AS210644 # AEZA\n")
	db, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]Info{
		"5.0.0.10":  {"12389", "RU", Residential},
		"6.0.10.1":  {"210644", "RU", Hosting},
		"7.0.0.1":   {"9009", "RO", Hosting},
		"7.0.0.200": {"9009", "RO", VPN},
		"8.0.0.1":   {"", "", Residential},
	}
	for ip, want := range cases {
		if got := db.Lookup(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: got %+v want %+v", ip, got, want)
		}
	}
}

func TestMissingFilesDegradeToEmptyLabels(t *testing.T) {
	db, err := Load(t.TempDir())
	if err == nil {
		t.Fatal("missing files must be reported")
	}
	if got := db.Lookup(netip.MustParseAddr("5.0.0.10")); got != (Info{}) {
		t.Fatalf("expected empty labels, got %+v", got)
	}
}

func writeFile(t *testing.T, path, content string) {
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeGzip(t *testing.T, path, content string) {
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	if _, err := gz.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
}

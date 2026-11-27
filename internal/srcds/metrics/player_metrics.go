package metrics

import (
	"fmt"
	"log"
	"maps"
	"net/netip"
	"regexp"
	rcon "sidecar/internal/srcds/rcon"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"
)

// PlayerMetric represents a player entry from `status` command output.
type PlayerMetric struct {
	UserID    int
	Name      string
	SteamID   string
	Connected string
	Ping      int
	Loss      int
	State     string
	Rate      int
	Adr       string
}

var (
	pingDesc = prometheus.NewDesc("srcds_metrics_ping", "Ping per player", playerLabelNames, nil)
	lossDesc = prometheus.NewDesc("srcds_metrics_loss", "Packet loss per player", playerLabelNames, nil)
	rttDesc  = prometheus.NewDesc("srcds_metrics_icmp_rtt_milliseconds", "ICMP echo round-trip time from the game server pod to the player address, in the unit of srcds_metrics_ping", playerLabelNames, nil)

	players = register(&playerCollector{})

	statusFields = regexp.MustCompile(`(?:[^\s"]+|"[^"]*")+`)
)

type playerSample struct {
	labels     []string
	addr       netip.Addr
	ping, loss float64
}

type playerCollector struct {
	samples atomic.Pointer[[]playerSample]
}

func (c *playerCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- pingDesc
	ch <- lossDesc
	ch <- rttDesc
}

func (c *playerCollector) Collect(ch chan<- prometheus.Metric) {
	samples := c.samples.Load()
	if samples == nil {
		return
	}
	rtts := rttProber.latest()
	for _, s := range *samples {
		emitGauge(ch, pingDesc, s.ping, s.labels)
		emitGauge(ch, lossDesc, s.loss, s.labels)
		if rtt, ok := rtts[s.addr]; ok {
			emitGauge(ch, rttDesc, rtt, s.labels)
		}
	}
}

func emitGauge(ch chan<- prometheus.Metric, desc *prometheus.Desc, value float64, labels []string) {
	if m, err := prometheus.NewConstMetric(desc, prometheus.GaugeValue, value, labels...); err == nil {
		ch <- m
	}
}

func collectPlayerMetrics() {
	status, err := rcon.RunRconCommand("status")
	if err != nil {
		log.Printf("Failed to execute RCON command: %v", err)
		return
	}
	parseAndRecordPlayerMetrics(status)
}

func parseAndRecordPlayerMetrics(statusRaw string) {
	stats, err := parseRawRconStatusResponse(statusRaw)
	if err != nil {
		log.Println("Error parsing status: ", err)
		return
	}
	bySteamID := make(map[string]playerSample, len(stats))
	for _, stat := range stats {
		addr := playerAddr(stat.Adr)
		bySteamID[stat.SteamID] = playerSample{
			labels: playerLabelValues(stat.SteamID, networkInfo(addr)),
			addr:   addr,
			ping:   float64(stat.Ping),
			loss:   float64(stat.Loss),
		}
	}
	samples := slices.Collect(maps.Values(bySteamID))
	players.samples.Store(&samples)
	rttProber.request(probeTargets(samples))
}

func playerAddr(adr string) netip.Addr {
	addrPort, err := netip.ParseAddrPort(adr)
	if err != nil {
		return netip.Addr{}
	}
	return addrPort.Addr().Unmap()
}

func probeTargets(samples []playerSample) []netip.Addr {
	targets := make([]netip.Addr, 0, len(samples))
	for _, s := range samples {
		if s.addr.Is4() && !slices.Contains(targets, s.addr) {
			targets = append(targets, s.addr)
		}
	}
	return targets
}

// parseStatusRow parses a single row of the `status` output.
// Returns nil if it's not a valid player row (e.g. a bot).
func parseStatusRow(row string) *PlayerMetric {
	spaced := statusFields.FindAllString(row, -1)
	if len(spaced) < 7 {
		// likely a bot or malformed row
		return nil
	}

	// userid is the 3rd column (index 2)
	userID, err := strconv.Atoi(spaced[2])
	if err != nil {
		return nil
	}

	usernameStart := strings.Index(row, `"`)
	usernameEnd := strings.LastIndex(row, `"`)
	if usernameStart == -1 || usernameEnd == -1 || usernameEnd <= usernameStart {
		return nil
	}

	username := strings.TrimSpace(row[usernameStart+1 : usernameEnd])
	afterUsername := row[usernameEnd:]
	spaced = statusFields.FindAllString(afterUsername, -1)

	if len(spaced) < 7 {
		return nil
	}

	ping, _ := strconv.Atoi(spaced[2])
	loss, _ := strconv.Atoi(spaced[3])
	rate, _ := strconv.Atoi(spaced[5])

	return &PlayerMetric{
		UserID:    userID,
		Name:      username,
		SteamID:   strings.TrimSuffix(strings.TrimPrefix(spaced[0], "[U:1:"), `]`),
		Connected: spaced[1],
		Ping:      ping,
		Loss:      loss,
		State:     spaced[4],
		Rate:      rate,
		Adr:       spaced[6],
	}
}

// parseRawRconStatusResponse parses the full `status` command output.
func parseRawRconStatusResponse(raw string) ([]PlayerMetric, error) {
	lines := strings.Split(raw, "\n")
	startIdx := -1

	for i, line := range lines {
		if strings.TrimSpace(line) == "# userid name uniqueid connected ping loss state rate adr" {
			startIdx = i + 1
			break
		}
	}
	if startIdx == -1 {
		return nil, fmt.Errorf("invalid stats format")
	}

	var results []PlayerMetric
	for _, line := range lines[startIdx:] {
		if strings.TrimSpace(line) == "#end" {
			break
		}
		if metric := parseStatusRow(line); metric != nil {
			results = append(results, *metric)
		}
	}
	return results, nil
}

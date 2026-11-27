package metrics

import (
	"log"
	"os"
	"sidecar/internal/netinfo"
	"sidecar/internal/state"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/push"
)

var (
	registry    = prometheus.NewRegistry()
	pushgateway = os.Getenv("PUSHGATEWAY_URL")
	jobName     = "gameserver_sidecar"

	matchLabelNames  = []string{"server_url", "lobby_type"}
	playerLabelNames = append(append([]string{}, matchLabelNames...), "steam_id", "asn", "country", "network_type")
)

func register[C prometheus.Collector](c C) C {
	registry.MustRegister(c)
	return c
}

func newMatchGauge(name, help string) *prometheus.GaugeVec {
	return register(prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: name, Help: help}, matchLabelNames))
}

func matchLabelValues() []string {
	return []string{
		state.GlobalMatchInfo.ServerAddress,
		strconv.Itoa(int(state.GlobalMatchInfo.LobbyType)),
	}
}

func playerLabelValues(steamID string, network netinfo.Info) []string {
	return append(matchLabelValues(), steamID, network.ASN, network.Country, network.NetworkType)
}

func Start() {
	go loadNetworkDB()
	go rttProber.run()
}

func CollectMetrics() error {
	if err := collectServerMetrics(); err != nil {
		return err
	}
	collectPlayerMetrics()
	if os.Getenv("FRAME_METRICS_ENABLED") == "true" {
		collectFrameMetrics()
	}
	pushMetrics()
	return nil
}

func Delete() {
	if err := newPusher().Delete(); err != nil {
		log.Printf("Failed to delete metrics: %v", err)
	}
}

func pushMetrics() {
	if err := newPusher().Gatherer(registry).Push(); err != nil {
		log.Printf("Failed to push metrics: %v", err)
	}
}

func newPusher() *push.Pusher {
	pusher := push.New(pushgateway, jobName)
	for k, v := range groupLabels() {
		pusher = pusher.Grouping(k, v)
	}
	return pusher
}

func groupLabels() map[string]string {
	return map[string]string{
		"jobName":  "srcds-sidecar",
		"host":     state.GlobalMatchInfo.Host,
		"match_id": strconv.FormatInt(state.GlobalMatchInfo.MatchID, 10),
		"pod_name": os.Getenv("POD_NAME"),
	}
}

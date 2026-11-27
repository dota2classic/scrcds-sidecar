package metrics

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"sidecar/internal/state"
	"strings"
	"testing"
)

const statusWithPlayer = "# userid name uniqueid connected ping loss state rate adr\n" +
	"# 11 10 \"p\" [U:1:1037635443] 32:53 71 0 active 80000 123.31.25.81:12345\n#end\n"

func TestConcurrentMatchPushAndDeleteAreIsolated(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.Path+" "+string(body))
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	oldGateway, oldState := pushgateway, state.GlobalMatchInfo
	defer func() { pushgateway, state.GlobalMatchInfo = oldGateway, oldState }()
	pushgateway = server.URL
	for _, match := range []struct {
		pod string
		id  int64
	}{{"game-a", 101}, {"game-b", 102}} {
		t.Setenv("POD_NAME", match.pod)
		state.GlobalMatchInfo = &state.MatchInfo{Host: "same-host", MatchID: match.id, ServerAddress: "same-host:1"}
		parseAndRecordSrcdsMetrics("CPU In Out Uptime Users FPS Players\n31.01 2.00 4.00 3 0 59.94 9\nfooter\n")
		parseAndRecordPlayerMetrics(statusWithPlayer)
		pushMetrics()
	}
	Delete()
	if len(requests) != 3 {
		t.Fatalf("pushes with per-player samples must reach the gateway: %v", requests)
	}
	group := func(i int) map[string]string {
		segments := strings.Split(strings.TrimPrefix(strings.SplitN(requests[i], " ", 3)[1], "/metrics/"), "/")
		key := map[string]string{}
		for j := 0; j+1 < len(segments); j += 2 {
			key[segments[j]] = segments[j+1]
		}
		return key
	}
	first, second, deleted := group(0), group(1), group(2)
	if first["match_id"] != "101" || first["pod_name"] != "game-a" || second["match_id"] != "102" || second["pod_name"] != "game-b" {
		t.Fatalf("pushes not grouped by their match: %v %v", first, second)
	}
	if !strings.HasPrefix(requests[2], "DELETE ") || !maps.Equal(deleted, second) {
		t.Fatalf("delete must target exactly the current match group: %v vs %v", deleted, second)
	}
	if !strings.Contains(requests[1], "srcds_metrics_ping") || !strings.Contains(requests[1], "1037635443") {
		t.Fatalf("per-player sample missing from push body")
	}
}

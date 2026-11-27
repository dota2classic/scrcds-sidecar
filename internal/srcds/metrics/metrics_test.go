package metrics

import (
	"net/http"
	"net/http/httptest"
	"sidecar/internal/state"
	"sync/atomic"
	"testing"
	"time"
)

func TestPushIsBoundedAndStopsAfterDelete(t *testing.T) {
	release := make(chan struct{})
	var pushes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		pushes.Add(1)
		<-release
	}))
	defer server.Close()
	defer close(release)
	oldGateway, oldState, oldTimeout := pushgateway, state.GlobalMatchInfo, pushClient.Timeout
	defer func() {
		pushgateway, state.GlobalMatchInfo, pushClient.Timeout, deleted = oldGateway, oldState, oldTimeout, false
	}()
	pushgateway, pushClient.Timeout, deleted = server.URL, 50*time.Millisecond, false
	state.GlobalMatchInfo = &state.MatchInfo{Host: "host", MatchID: 1, ServerAddress: "host:1"}

	started := time.Now()
	pushMetrics()
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("a hung pushgateway must not block the push: took %s", elapsed)
	}
	Delete()
	pushMetrics()
	if n := pushes.Load(); n != 1 {
		t.Fatalf("no push may reach the gateway after Delete: %d pushes", n)
	}
}

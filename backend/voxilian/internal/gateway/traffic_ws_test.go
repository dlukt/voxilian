package gateway

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/observe"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/world"
)

func TestWorldTrafficMetricsWS(t *testing.T) {
	diagnostics := observe.New(observe.NewReadiness())
	g := newStreamJourney(t, world.Info{Mode: world.ModeProcedural, Version: 1, Seed: 125}, "metrics-test", ServerDeps{
		Traffic: diagnostics.RuntimeMetrics(), OutboundObserver: diagnostics.OutboundMetrics(),
	})
	g.gate.fired.Store(true)
	sid, c, rec := g.connect(t, g.account, "metrics-test")
	g.drain(t, rec, func() bool { return rec.count(proto.OpcodeStatGroup) >= 2 })
	invalid, err := proto.EncodeFrame(proto.Header{Opcode: 65534, MsgVersion: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wsSendFrame(t, c, invalid)
	eventually(t, "protocol error", func() bool { return rec.count(proto.OpcodeError) == 1 })
	scrape := func() string {
		w := httptest.NewRecorder()
		diagnostics.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
		return w.Body.String()
	}
	// The network reader can see the reply just before the writer has
	// published its observation outside the physical writer slot.
	eventually(t, "observed error", func() bool { return strings.Contains(scrape(), `voxilian_ws_errors_total{code="2"} 1`) })
	body := scrape()
	cells := rec.of(proto.OpcodeCellSnapshot)
	total := 0
	for _, fr := range cells {
		total += len(fr.raw)
	}
	if len(cells) == 0 || total == 0 {
		t.Fatal("missing cells")
	}
	for _, want := range []string{
		"voxilian_ws_sessions 1",
		fmt.Sprintf(`voxilian_ws_frame_bytes_total{direction="out",opcode="203"} %d`, total),
		fmt.Sprintf(`voxilian_ws_frames_total{direction="out",opcode="203"} %d`, len(cells)),
		`voxilian_ws_frames_total{direction="in",opcode="124"} 1`,
		`voxilian_ws_frames_total{direction="in",opcode="unknown"} 1`,
		`voxilian_ws_errors_total{code="2"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, `opcode="65534"`) || strings.Contains(body, "metrics-test") {
		t.Fatal("unbounded label")
	}
	_ = c.CloseNow()
	g.checkRetired(t, sid)
	eventually(t, "closed socket", func() bool { return strings.Contains(scrape(), "voxilian_ws_sessions 0\n") })
}

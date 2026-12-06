package dbopen

import (
	"context"
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/config"
)

func TestProbeNodesAsksTheRegisteredProbe(t *testing.T) {
	if got := ProbeNodes(context.Background(), config.DB{}); got != nil {
		t.Fatalf("without a probe: %+v", got)
	}
	var seen config.DB
	RegisterProbe(func(_ context.Context, cfg config.DB) []NodeState {
		seen = cfg
		return []NodeState{{Node: cfg.Nodes[0], Up: true, Size: 3}}
	})
	t.Cleanup(func() { RegisterProbe(nil) })
	cfg := config.DB{Driver: config.DriverMariaDB, Nodes: []string{"db-1.cd.test:3306"}}
	got := ProbeNodes(context.Background(), cfg)
	if len(got) != 1 || got[0] != (NodeState{Node: "db-1.cd.test:3306", Up: true, Size: 3}) || seen.Nodes[0] != cfg.Nodes[0] {
		t.Fatalf("got %+v, cfg %+v", got, seen)
	}
}

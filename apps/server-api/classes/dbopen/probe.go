package dbopen

import (
	"context"

	"github.com/sorglos-it/cirrodesk/shared/config"
)

// NodeState is what one database node said in a probe: Node as cfg.Nodes
// names it (host:port), Up while it serves, Size the number of nodes it
// counts in its cluster (0 when it did not answer).
type NodeState struct {
	Node string
	Up   bool
	Size int
}

// Probe asks every node of cfg how it is. apps/server-db registers the one for
// MariaDB; a database without nodes of its own (SQLite) has none.
type Probe func(ctx context.Context, cfg config.DB) []NodeState

var probe Probe

// RegisterProbe makes p the probe, like Register for the opener.
func RegisterProbe(p Probe) {
	mu.Lock()
	defer mu.Unlock()
	probe = p
}

// ProbeNodes asks the registered probe and answers nil without one.
func ProbeNodes(ctx context.Context, cfg config.DB) []NodeState {
	mu.Lock()
	p := probe
	mu.Unlock()
	if p == nil {
		return nil
	}
	return p(ctx, cfg)
}

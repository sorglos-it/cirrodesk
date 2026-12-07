package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/appstore"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/controllers"
	"github.com/sorglos-it/cirrodesk/apps/server-api/classes/relay"
	"github.com/sorglos-it/cirrodesk/shared/core"
	"github.com/sorglos-it/cirrodesk/shared/sign"
	"github.com/sorglos-it/cirrodesk/shared/wire"
)

// The cases of P356-1 run on the fake clock of testing/synctest: a pass of a
// hundred seconds takes none, and relay.CallTimeout is the real one.

// slowNode is a licenceCall that answers every licence, valid, after per, and
// notes the apps in the order it answered them.
type slowNode struct {
	per time.Duration
	mu  sync.Mutex
	got []string
}

func (n *slowNode) call(ctx context.Context, _ string, params, _ json.RawMessage) ([]byte, wire.Code, error) {
	var p core.AppParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, wire.CodeProtocol, nil
	}
	select {
	case <-time.After(n.per):
	case <-ctx.Done():
		return nil, wire.CodeTimeout, nil
	}
	n.mu.Lock()
	n.got = append(n.got, p.App)
	n.mu.Unlock()
	return []byte(`{"app":"` + p.App + `","state":"valid"}`), "", nil
}

func (n *slowNode) answered() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.got...)
}

// manyApps returns 20 app IDs, last the one given, for a node with many paid
// apps; with 5 s each they take 100 s, twice relay.CallTimeout.
func manyApps(last string) []string {
	apps := make([]string, 0, 20)
	for i := range 19 {
		apps = append(apps, fmt.Sprintf("org.sorglos.app%02d", i))
	}
	return append(apps, last)
}

// sendAll is a licences that sends every app of apps through the real sender,
// in order, and stops at the first failure as a silent node would stop
// PushLicenses: what these cases measure is how long a pass may run.
func sendAll(apps []string) func(context.Context, string, pushedSend) error {
	return func(c context.Context, node string, send pushedSend) error {
		for _, app := range apps {
			if err := send(c, node, app, sign.Envelope{}); err != nil {
				return err
			}
		}
		return nil
	}
}

// TestASlowNodeGetsEveryLicenceAtItsHello is P356-1 case 3, at the hello: a
// node that answers every call, however slowly, gets every licence, even when
// all of them take longer than one call's deadline.
func TestASlowNodeGetsEveryLicenceAtItsHello(t *testing.T) {
	srv, _, _ := newServer(t)
	synctest.Test(t, func(t *testing.T) {
		node := &slowNode{per: 5 * time.Second}
		srv.licenceCall = node.call
		apps := manyApps(paidApp)
		var err error
		srv.licences = func(c context.Context, n string, send pushedSend) error {
			err = sendAll(apps)(c, n, send)
			return err
		}
		start := time.Now()
		srv.hello(context.Background(), &controllers.Tunnel{Node: "ctl-1"})
		if took := time.Since(start); took <= relay.CallTimeout {
			t.Fatalf("the pass took %v, so the case does not measure a pass longer than one call", took)
		}
		if got := node.answered(); err != nil || len(got) != len(apps) {
			t.Fatalf("hello delivered %d of %d licences (%v)", len(got), len(apps), err)
		}
	})
}

// TestTheLicenceJustTakenArrivesAtTheBackOfASlowNode is P356-1 case 3 for a
// round (the master's case 4): the licence an admin just took stands last on
// a node with many apps, and it arrives all the same.
func TestTheLicenceJustTakenArrivesAtTheBackOfASlowNode(t *testing.T) {
	srv, db, _ := newServer(t)
	putApp(t, db, paidApp, "ctl-1", true)
	synctest.Test(t, func(t *testing.T) {
		node := &slowNode{per: 5 * time.Second}
		srv.licenceCall = node.call
		apps := manyApps(paidApp)
		srv.licences = sendAll(apps)
		c, cancel := context.WithCancel(context.Background())
		srv.push.start(c)
		srv.licenceTaken(context.Background(), paidApp)
		time.Sleep(time.Duration(len(apps)+1) * 5 * time.Second)
		synctest.Wait()
		cancel()
		srv.push.close()
		got := node.answered()
		if len(got) != len(apps) || got[len(got)-1] != paidApp {
			t.Fatalf("the round delivered %d of %d licences, the last %v", len(got), len(apps), got)
		}
	})
}

// TestACallEndsWithItsPass is P356-1 case 1 and U7: when the pass ends (the
// tunnel of a hello closed, the server stops), the call that runs ends with
// it at once, and not when its own deadline comes.
func TestACallEndsWithItsPass(t *testing.T) {
	srv, _, _ := newServer(t)
	synctest.Test(t, func(t *testing.T) {
		srv.licenceCall = (&slowNode{per: time.Hour}).call
		c, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- srv.pushLicense(c, "ctl-1", paidApp, sign.Envelope{}) }()
		time.Sleep(10 * time.Second)
		cancel()
		synctest.Wait()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("a call whose pass ended: got %v, want context.Canceled", err)
			}
		default:
			t.Fatal("the call still runs after its pass ended")
		}
	})
}

// TestASilentNodeIsTheCallsOwnClock is P356-1 case 2 and the master's first
// condition: silence is this API's own clock running out while the pass
// lives -- after one relay.CallTimeout, and not before.
func TestASilentNodeIsTheCallsOwnClock(t *testing.T) {
	srv, _, _ := newServer(t)
	synctest.Test(t, func(t *testing.T) {
		srv.licenceCall = (&slowNode{per: time.Hour}).call
		start := time.Now()
		err := srv.pushLicense(context.Background(), "ctl-1", paidApp, sign.Envelope{})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("a node that never answers: got %v, want context.DeadlineExceeded", err)
		}
		if took := time.Since(start); took != relay.CallTimeout {
			t.Fatalf("silence was found after %v, want relay.CallTimeout", took)
		}
	})
}

// TestNoCodeOfTheControllerStopsAPass is the master's two conditions on the
// abort: E_TIMEOUT answered while this API's clock still runs is a refusal of
// that one licence, and E_UNREACHABLE answered is not "gone". Neither error
// is one that PushLicenses stops at.
func TestNoCodeOfTheControllerStopsAPass(t *testing.T) {
	srv, _, _ := newServer(t)
	for _, code := range []wire.Code{wire.CodeTimeout, wire.CodeUnreachable} {
		srv.licenceCall = func(context.Context, string, json.RawMessage, json.RawMessage) ([]byte, wire.Code, error) {
			return nil, code, nil
		}
		err := srv.pushLicense(ctx, "ctl-1", paidApp, sign.Envelope{})
		if err == nil {
			t.Fatalf("%s: a refused licence went through", code)
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, appstore.ErrGone) {
			t.Errorf("%s answered by the controller stops the pass: %v", code, err)
		}
	}
}

// TestAnAbsentTunnelIsGone: what this API knows itself -- no tunnel to the
// node -- is appstore.ErrGone, through the call Build wires.
func TestAnAbsentTunnelIsGone(t *testing.T) {
	srv, _, _ := newServer(t)
	if srv.licenceCall == nil {
		t.Fatal("Build left licenceCall unset")
	}
	err := srv.pushLicense(ctx, "ctl-away", paidApp, sign.Envelope{})
	if !errors.Is(err, appstore.ErrGone) {
		t.Fatalf("a licence for a node without a tunnel: got %v, want appstore.ErrGone", err)
	}
}

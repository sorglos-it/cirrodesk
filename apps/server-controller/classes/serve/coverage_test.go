package serve

import (
	"testing"

	"github.com/sorglos-it/cirrodesk/shared/core"
)

// notServedYet are the actions of service controller that this controller
// does not carry out yet, each with the branch that builds it. Whoever lands
// one in main strikes its line here; the case below fails until they do.
//
// The API forwards every controller action it has no handler for to the relay
// (coreapp/dispatch.go), and its own coverage case counts that as reached. So
// until this case existed nothing failed when a controller refused an action
// that the API and the shell call - which is how these four went unnoticed
// (coverage check of 06.12.2026, cd-saetze-kernaktionen.md).
//
// Keyed by the action name alone, which holds while the names of service
// controller are unique across apps (trust in cd.users, the rest in cd.store);
// a second app with a controller action of the same name needs a key of app,
// service and name, as serve.go's name has, or one exception would cover both.
var notServedYet = map[string]string{
	core.ActDeactivate: "cd-zaehler, ctl-entfernen",
	core.ActUninstall:  "cd-zaehler, ctl-entfernen",
	core.ActDeleteData: "cd-zaehler, ctl-entfernen",
	core.ActLicense:    "cd-migrate, ctl-lizenz",
}

// TestEveryControllerActionOfTheContractIsServed holds every action of
// service controller in core.All against a server wired with everything it
// can be wired with: each one is in acts or streams, or it stands in
// notServedYet. An exception that is served by now, or that names no
// controller action, fails too, so the list cannot outlive its reason.
func TestEveryControllerActionOfTheContractIsServed(t *testing.T) {
	s := New(Deps{Installer: &fakeInstaller{}, Updater: &fakeUpdater{}, Backup: &fakeBackup{}})
	controller := map[string]bool{}
	for _, a := range core.All() {
		if a.Service != core.ServiceController {
			continue
		}
		controller[a.Name] = true
		served := s.Serves(a.App, a.Service, a.Name)
		who, excepted := notServedYet[a.Name]
		switch {
		case !served && !excepted:
			t.Errorf("%s/%s/%s is in the contract and this controller does not serve it", a.App, a.Service, a.Name)
		case served && excepted:
			t.Errorf("%s/%s/%s is served now: strike it from notServedYet (%s)", a.App, a.Service, a.Name, who)
		}
	}
	for name := range notServedYet {
		if !controller[name] {
			t.Errorf("notServedYet names %q, which is no action of service controller", name)
		}
	}
}

package healthdashboard_test

import (
	"fmt"

	healthdashboard "github.com/ezenki-hq/ezenki-lattice/health-dashboard"
)

func ExampleNew() {
	ui, err := healthdashboard.New(healthdashboard.Config{PermissionNamespace: "ops-health"})
	if err != nil {
		panic(err)
	}
	components := ui.GetDashboardComponents()
	permissions := ui.GetAdminPermissionDefinitions()
	fmt.Println(components[0].ID(), permissions[0].Key, permissions[1].Key)
	// Output:
	// health ops-health.read ops-health.run
}

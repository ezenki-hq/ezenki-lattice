package data

import "fmt"

// ModelRegistration supplies optional registration-time policy for a model.
// A zero value keeps the model available to the data module and dashboard.
type ModelRegistration struct {
	Model             any
	DashboardExcluded bool
}

func unwrapModelRegistration(value any) (model any, dashboardExcluded bool, err error) {
	switch registration := value.(type) {
	case ModelRegistration:
		model, dashboardExcluded = registration.Model, registration.DashboardExcluded
	case *ModelRegistration:
		if registration == nil {
			return nil, false, fmt.Errorf("model registration descriptor is nil")
		}
		model, dashboardExcluded = registration.Model, registration.DashboardExcluded
	default:
		return value, false, nil
	}
	switch model.(type) {
	case ModelRegistration, *ModelRegistration:
		return nil, false, fmt.Errorf("nested model registration descriptor")
	}
	return model, dashboardExcluded, nil
}

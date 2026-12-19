package datadashboard

import (
	"errors"
	"gorm.io/gorm"
	"strings"
	"testing"
)

func TestSafeOperationErrors(t *testing.T) {
	for _, tc := range []struct {
		err        error
		status     int
		notContain string
	}{{gorm.ErrRecordNotFound, 404, ""}, {gorm.ErrDuplicatedKey, 409, ""}, {errors.New("UNIQUE constraint failed: users.api_key = 'sensitive-secret'"), 409, "sensitive-secret"}, {errors.New("bad SQL SELECT secret FROM users"), 422, "SELECT"}} {
		safe := safeOperationError(tc.err)
		if safe == nil || safe.Status != tc.status {
			t.Errorf("error %v mapped to %+v", tc.err, safe)
			continue
		}
		if tc.notContain != "" && strings.Contains(safe.Error(), tc.notContain) {
			t.Errorf("safe message leaked %q: %s", tc.notContain, safe.Error())
		}
	}
}

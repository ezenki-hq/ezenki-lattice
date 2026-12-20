package main

import (
	"context"
	"fmt"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/gorm"
)

type seedModule struct{ db *gorm.DB }

func newSeedModule(db *gorm.DB) *seedModule { return &seedModule{db: db} }

func (*seedModule) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	providers := manager.FindModules[data.Module]()
	if len(providers) != 1 {
		return nil, fmt.Errorf("example seed requires exactly one Data module (found %d)", len(providers))
	}
	for key := range providers {
		return []string{key}, nil
	}
	return nil, nil
}

func (m *seedModule) Initialize(ctx context.Context, _ *core.ModuleManager, _ string) error {
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := seed(tx); err != nil {
			return fmt.Errorf("seed example records: %w", err)
		}
		return nil
	})
}

package data

import (
	"context"
	"fmt"
	"sort"

	"github.com/ezenki-hq/ezenki-lattice/core"
)

func (m *module) Initialize(ctx context.Context, _ *core.ModuleManager, key string) error {
	definitions := m.GetModels()
	keys := make([]string, 0, len(definitions))
	for modelKey := range definitions {
		keys = append(keys, modelKey)
	}
	sort.Strings(keys)
	models := make([]any, 0, len(keys))
	for _, modelKey := range keys {
		if err := ctx.Err(); err != nil {
			return err
		}
		models = append(models, definitions[modelKey].New())
	}
	if len(models) == 0 {
		return nil
	}
	if err := m.db.WithContext(ctx).AutoMigrate(models...); err != nil {
		return fmt.Errorf("module %q initialize: migrate schemas: %w", key, err)
	}
	return ctx.Err()
}

var _ core.InitializeModule = (*module)(nil)

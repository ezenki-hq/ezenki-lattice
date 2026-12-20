package data_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/gorm"
)

type IntegrationArticle struct {
	ID      uint
	Title   string
	HookRan bool
}

func (article *IntegrationArticle) BeforeCreate(*gorm.DB) error {
	article.HookRan = true
	return nil
}

type modelRegistrar struct{}

func (*modelRegistrar) Setup(_ context.Context, manager *core.ModuleManager, _ string) ([]string, error) {
	for _, module := range manager.FindModules[data.Module]() {
		err := module.AddModels(map[string]any{"integration-articles": IntegrationArticle{}})
		return []string{"data"}, err
	}
	return nil, errors.New("data module is missing")
}

func (*modelRegistrar) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}

type databaseConsumer struct {
	cancel context.CancelFunc
	done   chan error
}

func (consumer *databaseConsumer) Run(ctx context.Context, manager *core.ModuleManager, _ string) (runErr error) {
	defer func() { consumer.done <- runErr }()
	var module data.Module
	for _, found := range manager.FindModules[data.Module]() {
		module = found
		break
	}
	if module == nil {
		return errors.New("data module is missing during Run")
	}
	if _, ok := module.GetModel("integration-articles"); !ok {
		return errors.New("Setup did not register the integration model")
	}
	db := module.GetDB()
	typed := IntegrationArticle{Title: "typed"}
	if err := db.Create(&typed).Error; err != nil {
		return err
	}
	if !typed.HookRan {
		return errors.New("typed create skipped model hook")
	}
	definition, _ := module.GetModel("integration-articles")
	dynamic := definition.New().(*IntegrationArticle)
	if err := definition.SetValues(dynamic, map[string]any{"Title": "dynamic"}); err != nil {
		return err
	}
	if err := db.Create(dynamic).Error; err != nil {
		return err
	}
	if !dynamic.HookRan {
		return errors.New("dynamic create skipped model hook")
	}
	loaded := definition.New().(*IntegrationArticle)
	if err := db.First(loaded, "title = ?", "dynamic").Error; err != nil {
		return err
	}
	if value, err := definition.GetValue(loaded, "Title"); err != nil || value != "dynamic" {
		return fmt.Errorf("dynamic query value = %v, error = %v", value, err)
	}
	rows := definition.NewSlice().(*[]IntegrationArticle)
	if err := db.Find(rows).Error; err != nil {
		return err
	}
	if len(*rows) != 2 || !(*rows)[0].HookRan || !(*rows)[1].HookRan {
		return fmt.Errorf("query rows = %#v", *rows)
	}
	titles := map[string]bool{(*rows)[0].Title: (*rows)[0].HookRan, (*rows)[1].Title: (*rows)[1].HookRan}
	if len(titles) != 2 || !titles["typed"] || !titles["dynamic"] {
		return fmt.Errorf("query titles and hook effects = %#v", titles)
	}
	consumer.cancel()
	<-ctx.Done()
	return nil
}

func TestCoreDataGORMIntegration(t *testing.T) {
	db := newDB(t)
	if err := db.AutoMigrate(&IntegrationArticle{}); err != nil {
		t.Fatal(err)
	}
	dataModule, err := data.New(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	consumer := &databaseConsumer{cancel: cancel, done: make(chan error, 1)}
	err = core.RunLattice(ctx, map[string]core.Module{
		"data":     dataModule,
		"register": &modelRegistrar{},
		"consumer": consumer,
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-consumer.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("consumer did not complete its database operations")
	}
}

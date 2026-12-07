package admin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/event"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type AdminProvider interface{}
type Module interface {
	core.Module
	core.SetupModule
	AdminProvider
}
type module struct {
	config        Config
	mu            sync.RWMutex
	db            *gorm.DB
	events        event.EventProvider
	key           string
	bootstrapHash string
}

func New(cfg Config) (Module, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	copyConfig := cfg
	copyConfig.JWTSigningSecret = append([]byte(nil), cfg.JWTSigningSecret...)
	copyConfig.AuthenticationPipeline = append([]string(nil), cfg.AuthenticationPipeline...)
	if cfg.InitialSuperAdmin != nil {
		initial := *cfg.InitialSuperAdmin
		email, err := normalizeEmail(initial.Email)
		if err != nil {
			return nil, err
		}
		initial.Email = email
		hash, err := hashPassword(initial.Password)
		if err != nil {
			return nil, err
		}
		initial.Password = ""
		copyConfig.InitialSuperAdmin = &initial
		return &module{config: copyConfig, bootstrapHash: hash}, nil
	}
	return &module{config: copyConfig}, nil
}
func (m *module) Setup(ctx context.Context, manager *core.ModuleManager, key string) error {
	providers := manager.FindModules[data.Module]()
	if len(providers) != 1 {
		return fmt.Errorf("admin requires exactly one Data module")
	}
	var store data.Module
	for _, provider := range providers {
		store = provider
	}
	if err := store.AddModels(map[string]any{modelAdmin: adminRecord{}, modelRole: AdminRole{}, modelPermission: AdminPermission{}, modelRoleAssignment: AdminRoleAssignment{}, modelRolePermission: AdminRolePermission{}, modelAuthAttempt: AdminAuthAttempt{}}); err != nil {
		return fmt.Errorf("register admin models: %w", err)
	}
	eventProviders := manager.FindModules[event.EventProvider]()
	if len(eventProviders) > 1 {
		return fmt.Errorf("admin found multiple Event providers")
	}
	var eventProvider event.EventProvider
	for _, provider := range eventProviders {
		eventProvider = provider
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.db, m.events, m.key = store.GetDB().Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}), eventProvider, key
	return nil
}
func (m *module) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	<-ctx.Done()
	return nil
}
func newID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	raw := hex.EncodeToString(id[:])
	return strings.Join([]string{raw[:8], raw[8:12], raw[12:16], raw[16:20], raw[20:]}, "-"), nil
}

package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/core"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"github.com/ezenki-hq/ezenki-lattice/event"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Module interface {
	core.Module
	core.SetupModule
	AdminProvider
	AdminSearchProvider
}
type module struct {
	config          Config
	mu              sync.RWMutex
	db              *gorm.DB
	events          event.EventProvider
	key             string
	bootstrapHash   string
	bootstrapEvents []pendingEvent
	steps           []stepRegistration
	fingerprint     string
	permissions     []PermissionDefinition
	limiter         *loginLimiter
}

type pendingEvent struct {
	kind    string
	payload any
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
		initial.Name = strings.TrimSpace(initial.Name)
		hash, err := hashPassword(initial.Password)
		if err != nil {
			return nil, err
		}
		initial.Password = ""
		copyConfig.InitialSuperAdmin = &initial
		return &module{config: copyConfig, bootstrapHash: hash, limiter: newLoginLimiter(copyConfig.LoginRateLimit)}, nil
	}
	return &module{config: copyConfig, limiter: newLoginLimiter(copyConfig.LoginRateLimit)}, nil
}
func (m *module) Setup(ctx context.Context, manager *core.ModuleManager, key string) ([]string, error) {
	providers := manager.FindModules[data.Module]()
	if len(providers) != 1 {
		return nil, fmt.Errorf("admin requires exactly one Data module")
	}
	var store data.Module
	dependencies := make([]string, 0, 2+len(m.config.AuthenticationPipeline))
	for providerKey, provider := range providers {
		store, dependencies = provider, append(dependencies, providerKey)
	}
	for key, model := range map[string]any{modelAdmin: adminRecord{}, modelRole: AdminRole{}, modelPermission: AdminPermission{}, modelRoleAssignment: AdminRoleAssignment{}, modelRolePermission: AdminRolePermission{}, modelAuthAttempt: AdminAuthAttempt{}} {
		if existing, ok := store.GetModel(key); ok {
			if existing.Type() != reflect.TypeOf(model) {
				return nil, fmt.Errorf("admin model key %q has incompatible type", key)
			}
			if !existing.DashboardExcluded() {
				return nil, fmt.Errorf("admin model key %q was pre-registered without dashboard exclusion; re-register it with data.ModelRegistration{Model: ..., DashboardExcluded: true}", key)
			}
			continue
		}
		if err := store.AddModels(map[string]any{key: data.ModelRegistration{Model: model, DashboardExcluded: true}}); err != nil {
			return nil, fmt.Errorf("register admin model %q: %w", key, err)
		}
	}
	eventProviders := manager.FindModules[event.EventProvider]()
	if len(eventProviders) > 1 {
		return nil, fmt.Errorf("admin found multiple Event providers")
	}
	var eventProvider event.EventProvider
	for providerKey, provider := range eventProviders {
		eventProvider = provider
		dependencies = append(dependencies, providerKey)
	}
	steps := make([]stepRegistration, 0, len(m.config.AuthenticationPipeline))
	for _, stepKey := range m.config.AuthenticationPipeline {
		mod, ok := manager.GetModule(stepKey)
		if !ok {
			return nil, fmt.Errorf("authentication step module %q is missing", stepKey)
		}
		step, ok := mod.(AdminAuthenticationStep)
		if !ok {
			return nil, fmt.Errorf("module %q does not implement AdminAuthenticationStep", stepKey)
		}
		steps = append(steps, stepRegistration{key: stepKey, step: step})
		dependencies = append(dependencies, stepKey)
	}
	fingerprintBytes := sha256.Sum256([]byte(key + "\x00" + m.config.JWTIssuer + "\x00" + strings.Join(m.config.AuthenticationPipeline, "\x00")))
	permissions, err := collectPermissions(manager)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.steps, m.fingerprint = steps, hex.EncodeToString(fingerprintBytes[:])
	m.db, m.events, m.key = store.GetDB().Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}), eventProvider, key
	m.permissions = permissions
	m.mu.Unlock()
	return dependencies, nil
}

func (m *module) Initialize(ctx context.Context, _ *core.ModuleManager, key string) error {
	m.mu.RLock()
	db := m.db.WithContext(ctx)
	permissions := append([]PermissionDefinition(nil), m.permissions...)
	m.mu.RUnlock()
	var emitted []pendingEvent
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	if err := db.Transaction(func(tx *gorm.DB) error {
		for _, definition := range permissions {
			var permission AdminPermission
			err := tx.Where("key = ?", definition.Key).First(&permission).Error
			if err == nil {
				if permission.Name != definition.Name || permission.Description != definition.Description {
					if err := tx.Model(&permission).Updates(map[string]any{"name": definition.Name, "description": definition.Description}).Error; err != nil {
						return err
					}
				}
				continue
			}
			if err != gorm.ErrRecordNotFound {
				return err
			}
			id, err := newID()
			if err != nil {
				return err
			}
			permission = AdminPermission{ID: id, Key: definition.Key, Name: definition.Name, Description: definition.Description}
			if err := tx.Create(&permission).Error; err != nil {
				return err
			}
		}
		var role AdminRole
		roleErr := tx.Where("id = ?", SuperAdminRoleID).First(&role).Error
		created := roleErr == gorm.ErrRecordNotFound
		if roleErr != nil && !created {
			return roleErr
		}
		if created {
			role = AdminRole{ID: SuperAdminRoleID, Name: SuperAdminRoleName, Description: "Protected role with implicit access to every permission."}
			if err := tx.Create(&role).Error; err != nil {
				return err
			}
			emitted = append(emitted, pendingEvent{"admin.role.created", RoleEventData{RoleID: role.ID}})
		}
		if role.Name != SuperAdminRoleName {
			return fmt.Errorf("protected Super Admin role identity is invalid")
		}
		var conflicting AdminRole
		if err := tx.Where("name = ? AND id <> ?", SuperAdminRoleName, SuperAdminRoleID).First(&conflicting).Error; err == nil {
			return fmt.Errorf("reserved Super Admin role name already exists")
		} else if err != gorm.ErrRecordNotFound {
			return err
		}
		if created && m.config.InitialSuperAdmin != nil {
			id, err := newID()
			if err != nil {
				return err
			}
			admin := adminRecord{Admin: Admin{ID: id, Email: m.config.InitialSuperAdmin.Email, Name: m.config.InitialSuperAdmin.Name, Active: true}, PasswordHash: m.bootstrapHash}
			if err := tx.Create(&admin).Error; err != nil {
				return fmt.Errorf("create initial Super Admin: %w", err)
			}
			if err := tx.Create(&AdminRoleAssignment{AdminID: id, RoleID: SuperAdminRoleID}).Error; err != nil {
				return err
			}
			emitted = append(emitted, pendingEvent{"admin.created", AdminEventData{AdminID: id}}, pendingEvent{"admin.role.assigned", RoleAssignmentEventData{AdminID: id, RoleID: SuperAdminRoleID}})
		}
		return nil
	}); err != nil {
		return fmt.Errorf("module %q initialize: %w", key, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	m.bootstrapEvents = emitted
	m.mu.Unlock()
	return nil
}

var _ core.InitializeModule = (*module)(nil)

func (m *module) Run(ctx context.Context, _ *core.ModuleManager, _ string) error {
	m.mu.RLock()
	events, key, queue := m.events, m.key, append([]pendingEvent(nil), m.bootstrapEvents...)
	db := m.db
	m.mu.RUnlock()
	for _, item := range queue {
		if events != nil {
			events.Publish(ctx, event.Event{Source: key, Type: item.kind, Data: item.payload})
		}
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if db != nil {
				_ = db.WithContext(ctx).Where("expires_at <= ?", time.Now().UTC()).Delete(&AdminAuthAttempt{}).Error
			}
		}
	}
}

func collectPermissions(manager *core.ModuleManager) ([]PermissionDefinition, error) {
	providers := manager.FindModules[AdminPermissionProvider]()
	keys := make([]string, 0, len(providers))
	for key := range providers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	builtins := []PermissionDefinition{{"admin.admins.read", "Read administrators", "View administrator accounts."}, {"admin.admins.write", "Manage administrators", "Create and update administrator accounts."}, {"admin.roles.read", "Read roles", "View roles and permissions."}, {"admin.roles.write", "Manage roles", "Create and update roles."}, {"admin.permissions.read", "Read permissions", "View permission definitions."}, {"admin.permissions.assign", "Assign permissions", "Assign permissions to roles."}}
	definitions := map[string]PermissionDefinition{}
	for _, definition := range builtins {
		definitions[definition.Key] = definition
	}
	for _, moduleKey := range keys {
		for _, definition := range providers[moduleKey].GetAdminPermissionDefinitions() {
			if strings.TrimSpace(definition.Key) == "" || strings.TrimSpace(definition.Name) == "" {
				return nil, fmt.Errorf("permission provider %q returned an invalid definition", moduleKey)
			}
			if previous, ok := definitions[definition.Key]; ok {
				if previous != definition {
					return nil, fmt.Errorf("conflicting permission definition %q", definition.Key)
				}
				continue
			}
			if !strings.HasPrefix(definition.Key, moduleKey+".") {
				return nil, fmt.Errorf("permission %q must use provider namespace %q", definition.Key, moduleKey)
			}
			definitions[definition.Key] = definition
		}
	}
	result := make([]PermissionDefinition, 0, len(definitions))
	for _, definition := range definitions {
		result = append(result, definition)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Key < result[j].Key })
	return result, nil
}

type AdminEventData struct{ AdminID string }
type RoleEventData struct{ RoleID string }
type RoleAssignmentEventData struct{ AdminID, RoleID string }
type PermissionAssignmentEventData struct{ RoleID, PermissionKey string }
type LoginFailureEventData struct{ Reason string }
type TokenGeneratedEventData struct {
	AdminID, TokenID string
	ExpiresAt        time.Time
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

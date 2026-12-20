package datadashboard

import (
	"context"
	"fmt"
	"reflect"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func relatedRecords(ctx context.Context, db *gorm.DB, owner *modelPolicy, record any, name string, spec querySpec) (queryResult, error) {
	rel, err := usableRelation(owner, name)
	if err != nil || record == nil {
		return queryResult{}, fmt.Errorf("relationship unavailable")
	}
	base := db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx).Model(rel.Target.Definition.New())
	conditions := rel.Schema.ToQueryConditions(ctx, reflect.ValueOf(record))
	if rel.Schema.JoinTable != nil {
		base = base.Clauses(clause.From{Joins: []clause.Join{{Table: clause.Table{Name: rel.Schema.JoinTable.Table}, ON: clause.Where{Exprs: conditions}}}})
	} else {
		base = base.Clauses(clause.Where{Exprs: conditions})
	}
	return queryRecordsFromBase(ctx, base, rel.Target, spec)
}

func relationshipOptions(ctx context.Context, db *gorm.DB, owner *modelPolicy, name string, spec querySpec) (queryResult, error) {
	rel, err := usableRelation(owner, name)
	if err != nil {
		return queryResult{}, err
	}
	if !rel.Editable {
		return queryResult{}, fmt.Errorf("relationship is read only")
	}
	return queryRecords(ctx, db, rel.Target, spec)
}

func applyRelationships(ctx context.Context, db *gorm.DB, owner *modelPolicy, record any, inputs map[string]relationInput) error {
	if len(inputs) == 0 {
		return nil
	}
	if db == nil || record == nil || owner == nil || owner.Excluded || owner.ConfigError != nil {
		return fmt.Errorf("owner unavailable")
	}
	if value := reflect.ValueOf(record); value.Kind() != reflect.Pointer {
		ptr := reflect.New(value.Type())
		ptr.Elem().Set(value)
		record = ptr.Interface()
	}
	for name, input := range inputs {
		rel, err := usableRelation(owner, name)
		if err != nil || !rel.Available {
			return fmt.Errorf("relationship unavailable")
		}
		if input.State == "" || input.State == "keep" {
			continue
		}
		if !rel.Editable {
			return fmt.Errorf("relationship is read only")
		}
		if rel.Kind == "belongs_to" {
			if input.State != "set" && input.State != "clear" {
				return fmt.Errorf("invalid relationship state")
			}
			if len(input.AddKeys)+len(input.RemoveKeys) > 0 || input.State == "clear" && len(input.Keys) > 0 {
				return fmt.Errorf("contradictory relationship input")
			}
			if input.State == "clear" && !ownerReferencesNullable(rel) {
				return fmt.Errorf("relationship cannot be cleared")
			}
			if input.State == "set" && len(input.Keys) != 1 {
				return fmt.Errorf("select one related record")
			}
			var target any
			if input.State == "set" {
				target, err = findRecord(ctx, db, rel.Target, input.Keys[0])
				if err != nil {
					return err
				}
			}
			cols := []string{}
			for _, ref := range rel.References {
				var value any
				if target != nil {
					value, _ = ref.Target.ValueOf(ctx, reflect.ValueOf(target))
				}
				value, err = relationshipFieldValue(ref.Owner.FieldType, value)
				if err != nil {
					return err
				}
				if err := owner.Definition.SetValue(record, ref.Owner.Name, value); err != nil {
					return err
				}
				cols = append(cols, ref.Owner.DBName)
			}
			if err := persistRelationshipFields(ctx, db, owner, record, cols); err != nil {
				return err
			}
			continue
		}
		if rel.Kind != "has_many" && rel.Kind != "has_one" && rel.Kind != "many_to_many" {
			return fmt.Errorf("unsupported relationship")
		}
		if rel.Kind != "many_to_many" && (!rel.Target.Operations.Update || !rel.Editable) {
			return fmt.Errorf("target update is not allowed")
		}
		if input.State == "patch" {
			if rel.Kind != "has_many" && rel.Kind != "many_to_many" {
				return fmt.Errorf("patch requires a collection")
			}
			if len(input.Keys) > 0 {
				return fmt.Errorf("contradictory relationship input")
			}
			adds, err := loadSelected(ctx, db, rel.Target, input.AddKeys)
			if err != nil {
				return err
			}
			removes, err := loadSelected(ctx, db, rel.Target, input.RemoveKeys)
			if err != nil {
				return err
			}
			if err = rejectOverlappingKeys(rel.Target, input.AddKeys, input.RemoveKeys); err != nil {
				return err
			}
			assoc := db.WithContext(ctx).Model(record).Association(name)
			if len(removes) > 0 {
				typed := typedModelSlice(rel.Target, removes)
				if typed == nil {
					return fmt.Errorf("invalid related records")
				}
				if err = assoc.Delete(typed); err != nil {
					return err
				}
			}
			if len(adds) > 0 {
				typed := typedModelSlice(rel.Target, adds)
				if typed == nil {
					return fmt.Errorf("invalid related records")
				}
				if err = db.WithContext(ctx).Model(record).Association(name).Append(typed); err != nil {
					return err
				}
			}
			continue
		}
		if input.State != "set" && input.State != "clear" {
			return fmt.Errorf("invalid relationship state")
		}
		if len(input.AddKeys)+len(input.RemoveKeys) > 0 || input.State == "clear" && len(input.Keys) > 0 {
			return fmt.Errorf("contradictory relationship input")
		}
		selectedKeys := input.Keys
		if input.State == "clear" {
			selectedKeys = nil
		}
		selected, err := loadSelected(ctx, db, rel.Target, selectedKeys)
		if err != nil {
			return err
		}
		if rel.Kind == "has_one" && len(selected) > 1 {
			return fmt.Errorf("select one related record")
		}
		if rel.Kind == "has_one" && input.State == "clear" && !targetReferencesNullable(rel) {
			return fmt.Errorf("relationship cannot be cleared")
		}
		if rel.Kind != "many_to_many" {
			if err := validateReplacementDetach(ctx, db, owner, record, name, rel, selectedKeys); err != nil {
				return err
			}
		}
		typed := typedModelSlice(rel.Target, selected)
		if typed == nil {
			return fmt.Errorf("invalid related records")
		}
		if err = db.WithContext(ctx).Model(record).Association(name).Replace(typed); err != nil {
			return err
		}
	}
	return nil
}

func typedModelSlice(policy *modelPolicy, records []any) any {
	if policy == nil {
		return nil
	}
	t := reflect.SliceOf(reflect.PointerTo(policy.Definition.Type()))
	out := reflect.MakeSlice(t, 0, len(records))
	for _, record := range records {
		if record == nil || reflect.TypeOf(record) != t.Elem() {
			return nil
		}
		out = reflect.Append(out, reflect.ValueOf(record))
	}
	return out.Interface()
}

func validateReplacementDetach(ctx context.Context, db *gorm.DB, owner *modelPolicy, record any, name string, rel *relationPolicy, selected []map[string]any) error {
	if targetReferencesNullable(rel) {
		return nil
	}
	selectedSet := map[string]bool{}
	for _, key := range selected {
		sig, err := keySignature(rel.Target.Definition, key)
		if err != nil {
			return fmt.Errorf("invalid relationship identity")
		}
		selectedSet[sig] = true
	}
	for page := 1; ; page++ {
		result, err := relatedRecords(ctx, db, owner, record, name, querySpec{Page: page, PerPage: 100})
		if err != nil {
			return err
		}
		for _, item := range result.Records {
			keys, err := recordKey(rel.Target.Definition, item)
			if err != nil {
				return err
			}
			sig, err := keySignature(rel.Target.Definition, keys)
			if err != nil {
				return err
			}
			if !selectedSet[sig] {
				return fmt.Errorf("relationship cannot be detached")
			}
		}
		if page >= result.Page || page*100 >= int(result.Total) {
			break
		}
	}
	return nil
}
func recordKey(def *data.ModelDefinition, record any) (map[string]any, error) {
	out := map[string]any{}
	for _, field := range def.Schema().PrimaryFields {
		value, _ := field.ValueOf(context.Background(), reflect.ValueOf(record))
		out[field.Name] = value
	}
	return out, nil
}

func relationshipFieldValue(target reflect.Type, value any) (any, error) {
	if value == nil {
		if target.Kind() == reflect.Pointer || target.Kind() == reflect.Interface || target.Kind() == reflect.Map || target.Kind() == reflect.Slice {
			return reflect.Zero(target).Interface(), nil
		}
		return nil, fmt.Errorf("incompatible relationship reference")
	}
	t := reflect.TypeOf(value)
	if t.AssignableTo(target) {
		return value, nil
	}
	if target.Kind() == reflect.Pointer && t.AssignableTo(target.Elem()) {
		ptr := reflect.New(target.Elem())
		ptr.Elem().Set(reflect.ValueOf(value))
		return ptr.Interface(), nil
	}
	if t.ConvertibleTo(target) {
		return reflect.ValueOf(value).Convert(target).Interface(), nil
	}
	return nil, fmt.Errorf("incompatible relationship reference")
}

func usableRelation(owner *modelPolicy, name string) (*relationPolicy, error) {
	if owner == nil || owner.Excluded || owner.ConfigError != nil || !owner.Operations.Read {
		return nil, fmt.Errorf("owner unavailable")
	}
	r := owner.Relationships[name]
	if r == nil || !r.Available || r.Target == nil || r.Target.Excluded || r.Target.ConfigError != nil || !r.Target.Operations.Read {
		return nil, fmt.Errorf("relationship unavailable")
	}
	return r, nil
}
func loadSelected(ctx context.Context, db *gorm.DB, p *modelPolicy, keys []map[string]any) ([]any, error) {
	if len(keys) > 100 {
		return nil, fmt.Errorf("too many related records")
	}
	out := make([]any, 0, len(keys))
	seen := map[string]bool{}
	for _, key := range keys {
		sig, err := keySignature(p.Definition, key)
		if err != nil {
			return nil, fmt.Errorf("invalid relationship identity")
		}
		if seen[sig] {
			continue
		}
		seen[sig] = true
		record, err := findRecord(ctx, db, p, key)
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, nil
}
func rejectOverlappingKeys(p *modelPolicy, a, b []map[string]any) error {
	seen := map[string]bool{}
	for _, keys := range a {
		sig, err := keySignature(p.Definition, keys)
		if err != nil {
			return fmt.Errorf("invalid relationship identity")
		}
		seen[sig] = true
	}
	for _, keys := range b {
		sig, err := keySignature(p.Definition, keys)
		if err != nil || seen[sig] {
			return fmt.Errorf("contradictory relationship patch")
		}
	}
	return nil
}
func ownerReferencesNullable(r *relationPolicy) bool {
	for _, ref := range r.References {
		if ref.Owner == nil || ref.Owner.NotNull || !nullableGoType(ref.Owner.FieldType) {
			return false
		}
	}
	return true
}
func targetReferencesNullable(r *relationPolicy) bool {
	for _, ref := range r.References {
		if ref.Target == nil || ref.Target.NotNull || !nullableGoType(ref.Target.FieldType) {
			return false
		}
	}
	return true
}
func persistRelationshipFields(ctx context.Context, db *gorm.DB, p *modelPolicy, record any, columns []string) error {
	if len(columns) == 0 {
		return nil
	}
	value := reflect.ValueOf(record)
	if value.Kind() != reflect.Pointer {
		ptr := reflect.New(value.Type())
		ptr.Elem().Set(value)
		record = ptr.Interface()
	}
	return db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx).Model(record).Omit(clause.Associations).Select(columns).Updates(record).Error
}

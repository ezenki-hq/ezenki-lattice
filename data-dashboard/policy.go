package datadashboard

import (
	"database/sql"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/gorm/schema"
)

type relationPolicy struct {
	Name       string
	Kind       string
	Schema     *schema.Relationship
	Target     *modelPolicy
	References []relationReference
	Collection bool
	Available  bool
	Editable   bool
}
type relationReference struct {
	Owner, Target, Join *schema.Field
	PrimaryValue        string
}

type modelPolicy struct {
	Definition       *data.ModelDefinition
	Meta             ModelMetadata
	Operations       Operations
	Fields           []*fieldPolicy
	ByName           map[string]*fieldPolicy
	Relationships    map[string]*relationPolicy
	TableFields      []string
	SearchableFields []string
	DefaultSort      []SortField
	StableOrdering   bool
	Excluded         bool
	ConfigError      error
}
type fieldPolicy struct {
	Info               FieldInfo
	SchemaField        *schema.Field
	renderer           string
	metaReadOnly       bool
	relationRestricted bool
}

func buildPolicies(definitions map[string]*data.ModelDefinition, renderers map[string]FieldRenderer) map[string]*modelPolicy {
	keys := make([]string, 0, len(definitions))
	for key := range definitions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	policies := make(map[string]*modelPolicy, len(definitions))
	tableExcluded := map[string]bool{}
	tableInvalid := map[string]error{}
	tableSensitive := map[string]map[string]bool{}
	for _, key := range keys {
		definition := definitions[key]
		if definition == nil {
			continue
		}
		p := compilePolicy(definition, renderers)
		policies[key] = p
		table := definition.Schema().Table
		if definition.DashboardExcluded() {
			tableExcluded[table] = true
		}
		if p.ConfigError != nil && tableInvalid[table] == nil {
			tableInvalid[table] = fmt.Errorf("invalid dashboard metadata for table %q", table)
		}
		cols := tableSensitive[table]
		if cols == nil {
			cols = map[string]bool{}
			tableSensitive[table] = cols
		}
		for _, f := range p.Fields {
			if f.Info.Sensitive {
				cols[f.SchemaField.DBName] = true
			}
		}
	}
	for _, p := range policies {
		table := p.Definition.Schema().Table
		p.Excluded = p.Excluded || tableExcluded[table]
		if err := tableInvalid[table]; err != nil {
			p.ConfigError = err
		}
		for _, f := range p.Fields {
			if tableSensitive[table][f.SchemaField.DBName] {
				f.Info.Sensitive = true
			}
		}
		if p.Meta.SearchableFields != nil {
			for _, name := range p.SearchableFields {
				if p.ByName[name] != nil && p.ByName[name].Info.Sensitive {
					p.ConfigError = fmt.Errorf("search field is sensitive")
				}
			}
		}
		if p.Meta.DefaultSort != nil {
			for _, sortField := range p.Meta.DefaultSort {
				if f := p.ByName[sortField.Field]; f != nil && f.Info.Sensitive {
					p.ConfigError = fmt.Errorf("sort field is sensitive")
				}
			}
		}
		filteredSort := p.DefaultSort[:0]
		seenSort := map[string]bool{}
		for _, sortField := range p.DefaultSort {
			if f := p.ByName[sortField.Field]; f != nil && !f.Info.Sensitive && !seenSort[sortField.Field] {
				filteredSort = append(filteredSort, sortField)
				seenSort[sortField.Field] = true
			}
		}
		p.DefaultSort = filteredSort
		for _, schemaField := range p.Definition.Schema().PrimaryFields {
			if f := p.ByName[schemaField.Name]; f != nil && !f.Info.Sensitive && !seenSort[f.Info.Name] && sortableField(f) {
				p.DefaultSort = append(p.DefaultSort, SortField{Field: f.Info.Name})
				seenSort[f.Info.Name] = true
			}
		}
		if len(p.DefaultSort) == 0 {
			for _, f := range p.Fields {
				if !f.Info.Sensitive && sortableField(f) {
					p.DefaultSort = append(p.DefaultSort, SortField{Field: f.Info.Name})
					break
				}
			}
		}
		p.StableOrdering = len(p.DefaultSort) > 0
		filtered := p.SearchableFields[:0]
		for _, name := range p.SearchableFields {
			if f := p.ByName[name]; f != nil && !f.Info.Sensitive {
				filtered = append(filtered, name)
			}
		}
		p.SearchableFields = filtered

		if p.ConfigError != nil {
			p.Excluded = true
		}
	}
	invalidTables := map[string]bool{}
	for _, p := range policies {
		if p.ConfigError != nil {
			invalidTables[p.Definition.Schema().Table] = true
		}
	}
	for _, p := range policies {
		if invalidTables[p.Definition.Schema().Table] {
			p.ConfigError = fmt.Errorf("invalid dashboard metadata for table %q", p.Definition.Schema().Table)
			p.Excluded = true
		}
	}
	compileRelationshipPolicies(policies)
	return policies
}

func compilePolicy(def *data.ModelDefinition, renderers map[string]FieldRenderer) *modelPolicy {
	p := &modelPolicy{Definition: def, ByName: map[string]*fieldPolicy{}, Relationships: map[string]*relationPolicy{}, Excluded: def.DashboardExcluded()}
	if provider, ok := def.New().(MetadataProvider); ok {
		p.Meta = provider.DataDashboardMetadata()
	}
	p.Operations = Operations{Read: true, Create: true, Update: true, Delete: true}
	if p.Meta.Operations != nil {
		p.Operations = *p.Meta.Operations
	}
	p.Meta.TableFields = cloneStrings(p.Meta.TableFields)
	p.Meta.SearchableFields = cloneStrings(p.Meta.SearchableFields)
	p.Meta.DefaultSort = append([]SortField(nil), p.Meta.DefaultSort...)
	fieldsByName := def.Schema().FieldsByName
	names := make([]string, 0, len(fieldsByName))
	for name := range fieldsByName {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		f := fieldsByName[name]
		if f == nil || f.DBName == "" || f.DataType == "" || !f.Readable || isRelationship(def.Schema(), name) {
			continue
		}
		tagMeta := parseFieldTag(f.StructField.Tag.Get("admin"))
		meta, ok := p.Meta.Fields[name]
		if !ok {
			meta = tagMeta
		} else {
			meta.Sensitive = meta.Sensitive || tagMeta.Sensitive
			meta.ReadOnly = meta.ReadOnly || tagMeta.ReadOnly
			if meta.Label == "" {
				meta.Label = tagMeta.Label
			}
			if meta.Input == "" {
				meta.Input = tagMeta.Input
			}
			if meta.Renderer == "" {
				meta.Renderer = tagMeta.Renderer
			}
			if meta.Options == nil {
				meta.Options = tagMeta.Options
			}
		}
		meta.Options = append([]Option(nil), meta.Options...)
		if meta.Renderer != "" {
			if _, err := resolveRenderer(meta.Renderer, renderers); err != nil {
				p.ConfigError = fmt.Errorf("field %q has invalid renderer", name)
			}
		}
		if !validInput(meta.Input) {
			p.ConfigError = fmt.Errorf("field %q has unsupported input type", name)
		}
		info := FieldInfo{Name: name, Label: fieldLabel(f, meta.Label), Kind: fieldKind(f), Input: meta.Input, GoType: f.FieldType, Nullable: !f.NotNull && nullableGoType(f.FieldType), Required: f.NotNull && !f.HasDefaultValue && !f.PrimaryKey && !generatedField(f), ReadOnly: meta.ReadOnly || !f.Updatable || !f.Creatable || generatedField(f), Sensitive: meta.Sensitive, Generated: generatedField(f), HasDefault: f.HasDefaultValue, Options: meta.Options}
		p.Fields = append(p.Fields, &fieldPolicy{Info: info, SchemaField: f, renderer: meta.Renderer, metaReadOnly: meta.ReadOnly})
		p.ByName[name] = p.Fields[len(p.Fields)-1]
	}
	for name := range p.Meta.Fields {
		if p.ByName[name] == nil {
			p.ConfigError = fmt.Errorf("metadata refers to unavailable field %q", name)
		}
	}
	if p.Meta.DisplayName == "" {
		p.Meta.DisplayName = def.Type().Name()
	}
	if strings.TrimSpace(p.Meta.DisplayName) == "" {
		p.Meta.DisplayName = "Records"
	}
	if p.Meta.RecordLabelField != "" {
		f := p.ByName[p.Meta.RecordLabelField]
		if f == nil || f.Info.Sensitive {
			p.ConfigError = fmt.Errorf("record label field is unavailable")
		}
	}
	if p.Meta.TableFields == nil {
		for _, f := range p.Fields {
			p.TableFields = append(p.TableFields, f.Info.Name)
		}
	} else {
		p.TableFields = cloneStrings(p.Meta.TableFields)
		for _, name := range p.TableFields {
			if p.ByName[name] == nil {
				p.ConfigError = fmt.Errorf("table field %q is unavailable", name)
			}
		}
	}
	if p.Meta.SearchableFields == nil {
		for _, f := range p.Fields {
			if !f.Info.Sensitive && textField(f) {
				p.SearchableFields = append(p.SearchableFields, f.Info.Name)
			}
		}
	} else {
		p.SearchableFields = cloneStrings(p.Meta.SearchableFields)
		for _, name := range p.SearchableFields {
			f := p.ByName[name]
			if f == nil || f.Info.Sensitive || !textField(f) {
				p.ConfigError = fmt.Errorf("search field %q is unavailable", name)
			}
		}
	}
	if p.Meta.DefaultSort != nil {
		p.DefaultSort = append([]SortField(nil), p.Meta.DefaultSort...)
	}
	for _, s := range p.DefaultSort {
		f := p.ByName[s.Field]
		if f == nil || f.Info.Sensitive || !sortableField(f) {
			p.ConfigError = fmt.Errorf("sort field %q is unavailable", s.Field)
		}
	}
	seenSort := map[string]bool{}
	for _, s := range p.DefaultSort {
		if seenSort[s.Field] {
			p.ConfigError = fmt.Errorf("duplicate default sort field")
		}
		seenSort[s.Field] = true
	}
	for _, f := range p.Fields {
		if f.SchemaField.PrimaryKey && !f.Info.Sensitive && sortableField(f) && !seenSort[f.Info.Name] {
			p.DefaultSort = append(p.DefaultSort, SortField{Field: f.Info.Name})
			seenSort[f.Info.Name] = true
		}
	}
	if len(p.DefaultSort) == 0 {
		for _, f := range p.Fields {
			if !f.Info.Sensitive && sortableField(f) {
				p.DefaultSort = append(p.DefaultSort, SortField{Field: f.Info.Name})
				break
			}
		}
	}
	p.StableOrdering = len(p.DefaultSort) > 0
	return p
}
func isRelationship(s *schema.Schema, name string) bool {
	s.Relationships.Mux.RLock()
	defer s.Relationships.Mux.RUnlock()
	_, ok := s.Relationships.Relations[name]
	return ok
}
func generatedField(f *schema.Field) bool {
	return f.AutoIncrement || f.AutoCreateTime != 0 || f.AutoUpdateTime != 0
}
func fieldKind(f *schema.Field) string {
	t := indirect(f.FieldType)
	switch t {
	case reflect.TypeOf(sql.NullString{}):
		return "string"
	case reflect.TypeOf(sql.NullInt64{}):
		return "integer"
	case reflect.TypeOf(sql.NullFloat64{}):
		return "number"
	case reflect.TypeOf(sql.NullBool{}):
		return "boolean"
	case reflect.TypeOf(sql.NullTime{}):
		return "datetime"
	}
	if f.Serializer != nil {
		return "json"
	}
	if t == reflect.TypeOf(time.Time{}) {
		return "datetime"
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Map, reflect.Slice, reflect.Array:
		return "json"
	}
	if f.DataType == schema.Time {
		return "datetime"
	}
	return "unsupported"
}
func indirect(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}
func textField(f *fieldPolicy) bool { return fieldKind(f.SchemaField) == "string" }
func sortableField(f *fieldPolicy) bool {
	switch fieldKind(f.SchemaField) {
	case "string", "integer", "number", "boolean", "datetime":
		return true
	}
	return false
}
func fieldLabel(f *schema.Field, override string) string {
	if override != "" {
		return override
	}
	tag := parseFieldTag(f.StructField.Tag.Get("admin"))
	if tag.Label != "" {
		return tag.Label
	}
	if f.Comment != "" {
		return f.Comment
	}
	var out strings.Builder
	for i, r := range f.Name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			out.WriteByte(' ')
		}
		out.WriteRune(r)
	}
	return out.String()
}
func parseFieldTag(tag string) FieldMetadata {
	var out FieldMetadata
	for _, part := range strings.Split(tag, ";") {
		part = strings.TrimSpace(part)
		switch {
		case part == "sensitive":
			out.Sensitive = true
		case part == "readonly" || part == "read-only":
			out.ReadOnly = true
		case strings.HasPrefix(part, "label="):
			out.Label = strings.TrimSpace(strings.TrimPrefix(part, "label="))
		case strings.HasPrefix(part, "input="):
			out.Input = strings.TrimSpace(strings.TrimPrefix(part, "input="))
		case strings.HasPrefix(part, "renderer="):
			out.Renderer = strings.TrimSpace(strings.TrimPrefix(part, "renderer="))
		}
	}
	return out
}
func validInput(v string) bool {
	switch v {
	case "", "text", "textarea", "number", "checkbox", "date", "time", "datetime-local", "select", "json":
		return true
	}
	return false
}
func cloneStrings(in []string) []string {
	if in == nil {
		return nil
	}
	return append([]string{}, in...)
}

func nullableGoType(t reflect.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind() == reflect.Pointer || t.Kind() == reflect.Map || t.Kind() == reflect.Slice || t.Kind() == reflect.Interface {
		return true
	}
	return t == reflect.TypeOf(sql.NullString{}) || t == reflect.TypeOf(sql.NullInt64{}) || t == reflect.TypeOf(sql.NullFloat64{}) || t == reflect.TypeOf(sql.NullBool{}) || t == reflect.TypeOf(sql.NullTime{})
}

func compileRelationshipPolicies(policies map[string]*modelPolicy) {
	keys := make([]string, 0, len(policies))
	for key := range policies {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		owner := policies[key]
		schemaValue := owner.Definition.Schema()
		schemaValue.Relationships.Mux.RLock()
		names := make([]string, 0, len(schemaValue.Relationships.Relations))
		for name := range schemaValue.Relationships.Relations {
			names = append(names, name)
		}
		sort.Strings(names)
		relations := make(map[string]*schema.Relationship, len(names))
		for _, name := range names {
			relations[name] = schemaValue.Relationships.Relations[name]
		}
		schemaValue.Relationships.Mux.RUnlock()
		for _, name := range names {
			rel := relations[name]
			if rel == nil || rel.FieldSchema == nil || rel.Polymorphic != nil {
				continue
			}
			rp := &relationPolicy{Name: name, Schema: rel, Kind: string(rel.Type), Collection: rel.Type == schema.HasMany || rel.Type == schema.Many2Many, Editable: true}
			rp.Target = resolveRelationshipTarget(rel.FieldSchema, policies)
			ownerRefsOK := true
			targetRefsOK := true
			for _, ref := range rel.References {
				item := relationReference{PrimaryValue: ref.PrimaryValue}
				switch rel.Type {
				case schema.BelongsTo:
					item.Owner = ref.ForeignKey
					item.Target = ref.PrimaryKey
					if item.Owner != nil {
						markRelationField(owner, item.Owner)
						if !relationFieldWritable(owner, item.Owner) {
							ownerRefsOK = false
						}
					}
				case schema.HasOne, schema.HasMany:
					item.Owner = ref.PrimaryKey
					item.Target = ref.ForeignKey
					if item.Target != nil && rp.Target != nil {
						markRelationField(rp.Target, item.Target)
						if !relationFieldWritable(rp.Target, item.Target) {
							targetRefsOK = false
						}
					}
				case schema.Many2Many:
					item.Join = ref.ForeignKey
					if ref.OwnPrimaryKey {
						item.Owner = ref.PrimaryKey
					} else {
						item.Target = ref.PrimaryKey
					}
				}
				rp.References = append(rp.References, item)
			}
			rp.Available = rp.Target != nil && !rp.Target.Excluded && rp.Target.ConfigError == nil && rp.Target.Operations.Read
			if rel.Type == schema.BelongsTo {
				rp.Editable = ownerRefsOK
			} else if rel.Type == schema.HasOne || rel.Type == schema.HasMany {
				rp.Editable = targetRefsOK && rp.Target != nil && rp.Target.Operations.Update
			} else if rel.Type == schema.Many2Many {
				rp.Editable = true
			}
			owner.Relationships[name] = rp
		}
	}
}
func resolveRelationshipTarget(target *schema.Schema, policies map[string]*modelPolicy) *modelPolicy {
	keys := make([]string, 0, len(policies))
	for key := range policies {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var exact, table *modelPolicy
	for _, key := range keys {
		candidate := policies[key]
		if candidate.Definition.Type() == target.ModelType {
			if exact == nil {
				exact = candidate
			}
		} else if candidate.Definition.Schema().Table == target.Table && table == nil {
			table = candidate
		}
	}
	if exact != nil {
		return exact
	}
	return table
}
func markRelationField(policy *modelPolicy, field *schema.Field) {
	for _, candidate := range policy.Fields {
		if candidate.SchemaField.DBName == field.DBName {
			candidate.relationRestricted = true
			candidate.Info.ReadOnly = true
		}
	}
}
func relationFieldWritable(policy *modelPolicy, field *schema.Field) bool {
	if policy == nil || field == nil {
		return false
	}
	for _, candidate := range policy.Fields {
		if candidate.SchemaField.DBName == field.DBName {
			return !candidate.Info.Sensitive && !candidate.metaReadOnly && field.Updatable && field.Creatable
		}
	}
	return false
}
func policyFieldByDBName(policy *modelPolicy, name string) *fieldPolicy {
	if policy == nil {
		return nil
	}
	for _, field := range policy.Fields {
		if field.SchemaField.DBName == name {
			return field
		}
	}
	return nil
}

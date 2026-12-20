package datadashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

type querySpec struct {
	Page, PerPage int
	Search        string
	Filters       []filterSpec
	Sort          []SortField
}
type filterSpec struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}
type queryResult struct {
	Records []any
	Total   int64
	Page    int
}

func parseQuery(values url.Values, policy *modelPolicy) (querySpec, error) {
	spec := querySpec{Page: 1, PerPage: 8}
	if policy == nil || policy.Excluded || policy.ConfigError != nil || !policy.Operations.Read {
		return spec, fmt.Errorf("model unavailable")
	}
	allowed := map[string]bool{"page": true, "size": true, "q": true, "sort": true, "filter": true}
	for k, v := range values {
		if !allowed[k] || len(v) != 1 {
			return spec, fmt.Errorf("invalid query parameters")
		}
	}
	var err error
	if v := values.Get("page"); v != "" {
		spec.Page, err = strconv.Atoi(v)
		if err != nil || spec.Page < 1 {
			return querySpec{}, fmt.Errorf("invalid page")
		}
	}
	if v := values.Get("size"); v != "" {
		spec.PerPage, err = strconv.Atoi(v)
		if err != nil || spec.PerPage < 1 || spec.PerPage > 100 {
			return querySpec{}, fmt.Errorf("invalid page size")
		}
	}
	spec.Search = values.Get("q")
	if len(spec.Search) > 512 {
		return querySpec{}, fmt.Errorf("search is too long")
	}
	if raw := values.Get("filter"); raw != "" {
		if len(raw) > 8192 {
			return querySpec{}, fmt.Errorf("filters are too large")
		}
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&spec.Filters); err != nil {
			return querySpec{}, fmt.Errorf("invalid filters")
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			return querySpec{}, fmt.Errorf("invalid filters")
		}
		if len(spec.Filters) > 20 {
			return querySpec{}, fmt.Errorf("too many filters")
		}
		for _, f := range spec.Filters {
			field := policy.ByName[f.Field]
			if !filterCompatible(field, f.Op) {
				return querySpec{}, fmt.Errorf("invalid filter")
			}
			if f.Op != "isnull" && f.Op != "notnull" {
				if _, err := parseScalar(field, f.Value, false); err != nil {
					return querySpec{}, fmt.Errorf("invalid filter value")
				}
			}
		}
	}
	if raw := values.Get("sort"); raw != "" {
		seen := map[string]bool{}
		for _, item := range strings.Split(raw, ",") {
			desc := strings.HasPrefix(item, "-")
			name := strings.TrimPrefix(item, "-")
			f := policy.ByName[name]
			if f == nil || f.Info.Sensitive || !sortableField(f) || seen[name] {
				return querySpec{}, fmt.Errorf("invalid sort")
			}
			seen[name] = true
			spec.Sort = append(spec.Sort, SortField{Field: name, Descending: desc})
		}
	}
	return spec, nil
}
func queryRecords(ctx context.Context, db *gorm.DB, p *modelPolicy, spec querySpec) (queryResult, error) {
	if db == nil || p == nil || p.Excluded || p.ConfigError != nil || !p.Operations.Read {
		return queryResult{}, fmt.Errorf("model unavailable")
	}
	if spec.Page < 1 || spec.PerPage < 1 || spec.PerPage > 100 || len(spec.Search) > 512 {
		return queryResult{}, fmt.Errorf("invalid pagination")
	}
	maxInt := int(^uint(0) >> 1)
	if spec.Page-1 > maxInt/spec.PerPage {
		return queryResult{}, fmt.Errorf("invalid pagination")
	}
	if err := validateQuerySpec(p, spec); err != nil {
		return queryResult{}, err
	}
	base := db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx).Model(p.Definition.New())
	return queryRecordsFromBase(ctx, base, p, spec)
}
func queryRecordsFromBase(ctx context.Context, base *gorm.DB, p *modelPolicy, spec querySpec) (queryResult, error) {
	if p == nil || p.Excluded || p.ConfigError != nil || !p.Operations.Read || spec.Page < 1 || spec.PerPage < 1 || spec.PerPage > 100 {
		return queryResult{}, fmt.Errorf("model unavailable")
	}
	if err := validateQuerySpec(p, spec); err != nil {
		return queryResult{}, err
	}
	filtered := applyQuery(base, p, spec)
	var total int64
	if err := filtered.Count(&total).Error; err != nil {
		return queryResult{}, err
	}
	last := 1
	if total > 0 {
		last = int((total-1)/int64(spec.PerPage) + 1)
	}
	if spec.Page > last {
		spec.Page = last
	}
	offset := (spec.Page - 1) * spec.PerPage
	records := p.Definition.NewSlice()
	q := applyQuery(base, p, spec).Select(queryColumns(p)).Clauses(orderClause(p, spec)).Limit(spec.PerPage).Offset(offset)
	if err := q.Find(records).Error; err != nil {
		return queryResult{}, err
	}
	slice := reflect.ValueOf(records).Elem()
	out := make([]any, slice.Len())
	for i := 0; i < slice.Len(); i++ {
		ptr := reflect.New(slice.Index(i).Type())
		ptr.Elem().Set(slice.Index(i))
		out[i] = ptr.Interface()
	}
	return queryResult{Records: out, Total: total, Page: spec.Page}, nil
}
func validateQuerySpec(p *modelPolicy, s querySpec) error {
	for _, f := range s.Filters {
		if !filterCompatible(p.ByName[f.Field], f.Op) {
			return fmt.Errorf("invalid filter")
		}
		if f.Op != "isnull" && f.Op != "notnull" {
			if _, e := parseScalar(p.ByName[f.Field], f.Value, false); e != nil {
				return fmt.Errorf("invalid filter value")
			}
		}
	}
	for _, f := range s.Sort {
		v := p.ByName[f.Field]
		if v == nil || v.Info.Sensitive || !sortableField(v) {
			return fmt.Errorf("invalid sort")
		}
	}
	return nil
}
func applyQuery(db *gorm.DB, p *modelPolicy, s querySpec) *gorm.DB {
	if s.Search != "" && len(p.SearchableFields) > 0 {
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(strings.ToLower(s.Search))
		exprs := make([]clause.Expression, 0, len(p.SearchableFields))
		for _, name := range p.SearchableFields {
			f := p.ByName[name]
			if f != nil && !f.Info.Sensitive {
				exprs = append(exprs, clause.Expr{SQL: "LOWER(?) LIKE ? ESCAPE '\\'", Vars: []any{clause.Column{Table: clause.CurrentTable, Name: f.SchemaField.DBName}, "%" + escaped + "%"}})
			}
		}
		if len(exprs) > 0 {
			db = db.Where(clause.Or(exprs...))
		}
	}
	for _, f := range s.Filters {
		field := p.ByName[f.Field]
		col := clause.Column{Table: clause.CurrentTable, Name: field.SchemaField.DBName}
		if f.Op == "isnull" {
			db = db.Where(clause.Eq{Column: col, Value: nil})
			continue
		}
		if f.Op == "notnull" {
			db = db.Where(clause.Neq{Column: col, Value: nil})
			continue
		}
		value, _ := parseScalar(field, f.Value, false)
		switch f.Op {
		case "eq":
			db = db.Where(clause.Eq{Column: col, Value: value})
		case "ne":
			db = db.Where(clause.Neq{Column: col, Value: value})
		case "lt":
			db = db.Where(clause.Lt{Column: col, Value: value})
		case "lte":
			db = db.Where(clause.Lte{Column: col, Value: value})
		case "gt":
			db = db.Where(clause.Gt{Column: col, Value: value})
		case "gte":
			db = db.Where(clause.Gte{Column: col, Value: value})
		case "contains":
			escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(strings.ToLower(f.Value))
			db = db.Where(clause.Expr{SQL: "LOWER(?) LIKE ? ESCAPE '\\'", Vars: []any{col, "%" + escaped + "%"}})
		}
	}
	return db
}
func orderClause(p *modelPolicy, s querySpec) clause.OrderBy {
	fields := s.Sort
	if len(fields) == 0 {
		fields = p.DefaultSort
	}
	out := clause.OrderBy{}
	seen := map[string]bool{}
	for _, s := range fields {
		f := p.ByName[s.Field]
		if f == nil || f.Info.Sensitive || seen[s.Field] {
			continue
		}
		seen[s.Field] = true
		out.Columns = append(out.Columns, clause.OrderByColumn{Column: clause.Column{Table: clause.CurrentTable, Name: f.SchemaField.DBName}, Desc: s.Descending})
	}
	for _, s := range p.DefaultSort {
		f := p.ByName[s.Field]
		if f != nil && !f.Info.Sensitive && !seen[s.Field] {
			seen[s.Field] = true
			out.Columns = append(out.Columns, clause.OrderByColumn{Column: clause.Column{Table: clause.CurrentTable, Name: f.SchemaField.DBName}})
		}
	}
	return out
}
func queryColumns(p *modelPolicy) []string {
	seen := map[string]bool{}
	columns := []string{}
	add := func(f *schema.Field) {
		if f != nil && !seen[f.DBName] {
			seen[f.DBName] = true
			columns = append(columns, f.DBName)
		}
	}
	for _, f := range p.Fields {
		if !f.Info.Sensitive {
			add(f.SchemaField)
		}
	}
	for _, f := range p.Definition.Schema().PrimaryFields {
		add(f)
	}
	return columns
}
func internalRecordColumns(p *modelPolicy) []string {
	seen := map[string]bool{}
	columns := []string{}
	add := func(f *schema.Field) {
		if f != nil && !seen[f.DBName] {
			seen[f.DBName] = true
			columns = append(columns, f.DBName)
		}
	}
	for _, f := range p.Fields {
		add(f.SchemaField)
	}
	for _, f := range p.Definition.Schema().PrimaryFields {
		add(f)
	}
	return columns
}
func findRecord(ctx context.Context, db *gorm.DB, p *modelPolicy, key map[string]any) (any, error) {
	fields := p.Definition.Schema().PrimaryFields
	if len(fields) == 0 {
		return nil, errNoPrimaryKey
	}
	if len(key) != len(fields) {
		return nil, fmt.Errorf("invalid record identity")
	}
	record := p.Definition.New()
	q := db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx).Model(record)
	for _, f := range fields {
		v, ok := key[f.Name]
		if !ok {
			return nil, fmt.Errorf("invalid record identity")
		}
		q = q.Where(clause.Eq{Column: clause.Column{Table: clause.CurrentTable, Name: f.DBName}, Value: v})
	}
	if err := q.Select(internalRecordColumns(p)).Take(record).Error; err != nil {
		return nil, err
	}
	return record, nil
}

package admin

import (
	"context"
	"strings"
)

// SearchAdmins returns administrators whose name or email contains query,
// matching case-insensitively. The total is calculated with the same filter as
// the returned page. Non-ASCII case folding follows the database's LOWER
// implementation and collation.
func (m *module) SearchAdmins(ctx context.Context, query string, page Page) ([]Admin, int64, error) {
	db, err := m.ready(ctx)
	if err != nil {
		return nil, 0, err
	}
	offset, limit, err := pageLimit(page)
	if err != nil {
		return nil, 0, err
	}
	query = strings.TrimSpace(query)
	if len(query) > 320 {
		return nil, 0, ErrInvalidInput
	}

	filtered := db.Model(&adminRecord{})
	if query != "" {
		pattern := "%" + escapeAdminSearchPattern(strings.ToLower(query)) + "%"
		filtered = filtered.Where("LOWER(name) LIKE ? ESCAPE '!' OR LOWER(email) LIKE ? ESCAPE '!'", pattern, pattern)
	}
	var total int64
	if err := filtered.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var records []adminRecord
	if err := filtered.Order("created_at, id").Offset(offset).Limit(limit).Find(&records).Error; err != nil {
		return nil, 0, err
	}
	result := make([]Admin, len(records))
	for i := range records {
		result[i] = records[i].Admin
	}
	return result, total, nil
}

func escapeAdminSearchPattern(value string) string {
	value = strings.ReplaceAll(value, "!", "!!")
	value = strings.ReplaceAll(value, "%", "!%")
	value = strings.ReplaceAll(value, "_", "!_")
	return value
}

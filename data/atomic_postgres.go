package data

import (
	"fmt"
	"gorm.io/gorm"
)

func findAndUpdatePostgres(query *gorm.DB, destination any, updates map[string]any, limit int) (int64, error) {
	_ = destination
	_ = updates
	_ = limit
	return 0, fmt.Errorf("postgres atomic update requires SKIP LOCKED support")
}

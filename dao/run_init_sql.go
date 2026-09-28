package dao

import (
	"fmt"
	"os"

	"gorm.io/gorm"
)

func RunInitDB(db *gorm.DB) error {
	sqlBytes, err := os.ReadFile("dao/init.sql")
	if err != nil {
		return fmt.Errorf("failed to read init.sql: %w", err)
	}

	if err := db.Exec(string(sqlBytes)).Error; err != nil {
		return fmt.Errorf("failed to execute init.sql: %w", err)
	}

	return nil
}
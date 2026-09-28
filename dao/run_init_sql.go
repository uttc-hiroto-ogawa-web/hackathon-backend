package dao

import (
	"os"
	"log"

	"gorm.io/gorm"
)

func RunInitDB(db *gorm.DB) error {
	sqlBytes, err := os.ReadFile("dao/init.sql")
	if err != nil {
		log.Fatalf("failed to read init.sql: %w", err)
	}

	if err := db.Exec(string(sqlBytes)).Error; err != nil {
		log.Fatalf("failed to execute init.sql: %w", err)
	}

	return nil
}
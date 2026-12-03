package ipmonitor

import (
	"context"
	"github.com/AviaryDevs/solovey-backend/storage/model"
	dbsqlite "github.com/AviaryDevs/solovey-backend/storage/sqlite"
	"gorm.io/gorm"
)

func initializeIPDatabase(path string) error {
	return dbsqlite.InitializeContext(context.Background(), path, dbsqlite.Bootstrap{
		BeforeOpen: func() error { return nil },
		AfterOpen:  func(db *gorm.DB) error { return db.AutoMigrate(&model.Client{}, &model.ClientIP{}, &model.Setting{}) },
	})
}

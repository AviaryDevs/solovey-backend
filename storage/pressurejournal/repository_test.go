package pressurejournal

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/AviaryDevs/solovey-backend/storage/model"
	domain "github.com/AviaryDevs/solovey-host/resourcepressure"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestRepositoryPersistsOnlyChangedSnapshotsAndKeepsOneScopeRow(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "pressure.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.ResourcePressureState{}, &model.ResourcePressureTransition{}); err != nil {
		t.Fatal(err)
	}
	repository := Repository{DB: func() *gorm.DB { return db }, Scope: "panel", MaxTransitions: 4}
	previous := domain.Snapshot{State: domain.StateUnknown, Revision: 1}
	current := domain.Snapshot{State: domain.StateNormal, PreviousState: domain.StateUnknown, Revision: 2, ObservedAt: 100,
		ReasonCodes: []string{"within_configured_bounds"}, ObservationDigest: fmt.Sprintf("%064d", 1)}
	if err := repository.Persist(context.Background(), previous, current); err != nil {
		t.Fatal(err)
	}
	current.Revision++
	current.ObservedAt++
	if err := repository.Persist(context.Background(), current, current); err != nil {
		t.Fatal(err)
	}
	var states int64
	if err := db.Model(&model.ResourcePressureState{}).Count(&states).Error; err != nil || states != 1 {
		t.Fatalf("state rows=%d err=%v", states, err)
	}
	var transitions int64
	if err := db.Model(&model.ResourcePressureTransition{}).Count(&transitions).Error; err != nil || transitions != 1 {
		t.Fatalf("transition rows=%d err=%v", transitions, err)
	}
}

func TestRepositoryRetentionKeepsNewestTransitions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:pressure-retention?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.ResourcePressureTransition{}); err != nil {
		t.Fatal(err)
	}
	const maxTransitions = 8
	rows := make([]model.ResourcePressureTransition, maxTransitions+3)
	for index := range rows {
		rows[index] = model.ResourcePressureTransition{FromState: "NORMAL", ToState: "WARNING", ReasonCode: "fixture",
			ObservationDigest: fmt.Sprintf("%064d", index+1), Revision: uint64(index + 1), CreatedAt: int64(index + 1)}
	}
	if err := db.CreateInBatches(&rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return prunePersistedTransitions(tx, maxTransitions) }); err != nil {
		t.Fatal(err)
	}
	var retained []model.ResourcePressureTransition
	if err := db.Order("sequence ASC").Find(&retained).Error; err != nil {
		t.Fatal(err)
	}
	if len(retained) != maxTransitions || retained[0].Sequence != 4 || retained[len(retained)-1].Sequence != uint64(len(rows)) {
		t.Fatalf("retention=%d first=%d last=%d", len(retained), retained[0].Sequence, retained[len(retained)-1].Sequence)
	}
}

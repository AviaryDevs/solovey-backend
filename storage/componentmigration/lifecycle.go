package componentmigration

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/AviaryDevs/solovey-backend/storage/model"
	hostmanifest "github.com/AviaryDevs/solovey-host/componenthost/manifest"
	hostmigrations "github.com/AviaryDevs/solovey-host/componenthost/migrations"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ScopeComponent = "component"

// InstalledOwner is the small durable projection required when an installed
// component has no owner implementation in the current binary. Product owns
// the source of this projection; Backend owns its journal persistence.
type InstalledOwner struct {
	ID       string
	Delivery string
}

type Step = hostmigrations.Step

var journalAdmission = struct {
	sync.Mutex
	active map[string]struct{}
}{active: map[string]struct{}{}}

func RecordUnavailableOwner(db *gorm.DB, item InstalledOwner) error {
	if db == nil {
		return errors.New("component migration journal database is not initialized")
	}
	if err := hostmanifest.ValidateID(item.ID); err != nil {
		return err
	}
	now := time.Now().Unix()
	digest := sha256.Sum256([]byte(item.ID + ":" + item.Delivery + ":unavailable"))
	row := model.MigrationJournal{Scope: ScopeComponent, OwnerID: item.ID, StepID: "installed-owner-availability",
		Checksum: hex.EncodeToString(digest[:]), State: hostmigrations.RecoveryRequired, CompatibilityState: "OWNER_UNAVAILABLE",
		ErrorCode: "installed_owner_unavailable", DropState: "BLOCKED", StartedAt: now, FinishedAt: now, UpdatedAt: now}
	return db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "scope"}, {Name: "owner_id"}, {Name: "step_id"}},
		DoUpdates: clause.Assignments(map[string]any{"checksum": row.Checksum, "state": row.State,
			"compatibility_state": row.CompatibilityState, "error_code": row.ErrorCode, "drop_state": row.DropState,
			"finished_at": row.FinishedAt, "updated_at": row.UpdatedAt})}).Create(&row).Error
}

func BeginStep(db *gorm.DB, step Step) (bool, error) {
	if db == nil || !step.Valid() {
		return false, hostmigrations.ErrInvalidStep
	}
	journalAdmission.Lock()
	defer journalAdmission.Unlock()
	activeKey := step.OwnerID + "\x00" + step.StepID
	if _, active := journalAdmission.active[activeKey]; active {
		return false, errors.New("component migration step is already running in this process")
	}
	run := false
	var admissionErr error
	err := db.Transaction(func(tx *gorm.DB) error {
		var existing model.MigrationJournal
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&existing, "scope = ? AND owner_id = ? AND step_id = ?", ScopeComponent, step.OwnerID, step.StepID).Error
		now := time.Now().Unix()
		if errors.Is(err, gorm.ErrRecordNotFound) {
			mode, status, decideErr := hostmigrations.Decide(step, nil)
			if decideErr != nil || mode != hostmigrations.Start {
				return errors.Join(decideErr, errors.New("new component migration step was not admitted"))
			}
			row := model.MigrationJournal{Scope: ScopeComponent, OwnerID: step.OwnerID, StepID: step.StepID, Checksum: step.Checksum,
				State: status.State, CompatibilityState: status.Compatibility, ErrorCode: status.ErrorCode, DropState: "NOT_REQUESTED",
				StartedAt: now, UpdatedAt: now}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			run = true
			return nil
		}
		if err != nil {
			return err
		}
		mode, status, decideErr := hostmigrations.Decide(step, &hostmigrations.JournalEntry{Checksum: existing.Checksum, State: existing.State})
		if decideErr != nil {
			admissionErr = decideErr
			return tx.Model(&existing).Updates(map[string]any{"state": status.State, "compatibility_state": status.Compatibility,
				"error_code": status.ErrorCode, "finished_at": now, "updated_at": now}).Error
		}
		switch mode {
		case hostmigrations.Skip:
			return nil
		case hostmigrations.Retry:
			result := tx.Model(&model.MigrationJournal{}).
				Where("scope = ? AND owner_id = ? AND step_id = ? AND checksum = ? AND state = ?",
					ScopeComponent, step.OwnerID, step.StepID, step.Checksum, existing.State).
				Updates(map[string]any{"state": status.State, "compatibility_state": status.Compatibility, "error_code": status.ErrorCode,
					"started_at": now, "finished_at": 0, "updated_at": now, "retry_count": gorm.Expr("retry_count + 1")})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errors.New("component migration admission changed concurrently")
			}
			run = true
			return nil
		default:
			return errors.New("component migration admission returned an unsupported disposition")
		}
	})
	if err == nil && admissionErr == nil && run {
		journalAdmission.active[activeKey] = struct{}{}
	}
	return run, errors.Join(err, admissionErr)
}

func FinishStep(db *gorm.DB, step Step, migrationErr error) error {
	activeKey := step.OwnerID + "\x00" + step.StepID
	defer func() {
		journalAdmission.Lock()
		delete(journalAdmission.active, activeKey)
		journalAdmission.Unlock()
	}()
	if db == nil || !step.Valid() {
		return errors.New("component migration journal database is not initialized")
	}
	status := hostmigrations.Finished(migrationErr)
	now := time.Now().Unix()
	result := db.Model(&model.MigrationJournal{}).Where("scope = ? AND owner_id = ? AND step_id = ? AND checksum = ? AND state = ?",
		ScopeComponent, step.OwnerID, step.StepID, step.Checksum, hostmigrations.Running).Updates(map[string]any{
		"state": status.State, "error_code": status.ErrorCode,
		"finished_at": now, "updated_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("component migration %s state changed", step.StepID)
	}
	return nil
}

func RecordValidationFailure(db *gorm.DB, step Step) error {
	if db == nil || !step.Valid() {
		return errors.New("component migration journal database is not initialized")
	}
	status := hostmigrations.FailedPostcondition()
	result := db.Model(&model.MigrationJournal{}).
		Where("scope = ? AND owner_id = ? AND step_id = ? AND checksum = ? AND state = ?", ScopeComponent, step.OwnerID, step.StepID, step.Checksum, hostmigrations.Applied).
		Updates(map[string]any{"state": status.State, "compatibility_state": status.Compatibility,
			"error_code": status.ErrorCode, "updated_at": time.Now().Unix()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("component validation journal changed concurrently")
	}
	return nil
}

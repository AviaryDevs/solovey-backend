package pressurejournal

import (
	"context"
	"errors"

	"github.com/AviaryDevs/solovey-backend/storage/model"
	domain "github.com/AviaryDevs/solovey-host/resourcepressure"
	"gorm.io/gorm"
)

const DefaultMaxTransitions = 512

// Repository persists pressure checkpoints and bounds transition history.
type Repository struct {
	DB             func() *gorm.DB
	Scope          string
	MaxTransitions int
}

func (r Repository) Persist(ctx context.Context, previous, current domain.Snapshot) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if r.DB == nil {
		return nil
	}
	db := r.DB()
	if db == nil {
		return nil
	}
	scope := r.Scope
	if scope == "" {
		scope = "panel"
	}
	maxTransitions := r.MaxTransitions
	if maxTransitions <= 0 {
		maxTransitions = DefaultMaxTransitions
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := model.ResourcePressureState{Scope: scope, State: string(current.State), PreviousState: string(current.PreviousState),
			ReasonCode: firstReason(current.ReasonCodes), ObservationDigest: current.ObservationDigest, Revision: current.Revision,
			ObservedAt: current.ObservedAt, UpdatedAt: current.ObservedAt}
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		if previous.State != current.State {
			if err := tx.Create(&model.ResourcePressureTransition{FromState: string(previous.State), ToState: string(current.State),
				ReasonCode: firstReason(current.ReasonCodes), ObservationDigest: current.ObservationDigest,
				Revision: current.Revision, CreatedAt: current.ObservedAt}).Error; err != nil {
				return err
			}
			return prunePersistedTransitions(tx, maxTransitions)
		}
		return nil
	})
}

func prunePersistedTransitions(tx *gorm.DB, maxTransitions int) error {
	if tx == nil || maxTransitions <= 0 {
		return errors.New("resource pressure transition repository is unavailable")
	}
	var floor uint64
	if err := tx.Model(&model.ResourcePressureTransition{}).Select("sequence").
		Order("sequence DESC").Offset(maxTransitions - 1).Limit(1).Scan(&floor).Error; err != nil {
		return err
	}
	if floor == 0 {
		return nil
	}
	return tx.Where("sequence < ?", floor).Delete(&model.ResourcePressureTransition{}).Error
}

func firstReason(reasons []string) string {
	if len(reasons) == 0 {
		return "pressure_reason_unavailable"
	}
	return reasons[0]
}

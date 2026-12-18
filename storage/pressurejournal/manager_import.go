package resourcepressure

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/AviaryDevs/solovey-backend/storage/model"
	dbsqlite "github.com/AviaryDevs/solovey-backend/storage/sqlite"
	domain "github.com/AviaryDevs/solovey-host/resourcepressure"
	"github.com/AviaryDevs/solovey-platform/pressureevidence"
	configstorage "github.com/AviaryDevs/solovey-ui/config/storage"
	panelpressure "github.com/AviaryDevs/solovey-ui/internal/ops/resourcepressure"
	"gorm.io/gorm"
)

const (
	PollInterval            = 15 * time.Second
	MaxPersistedTransitions = 512
)

type Collector interface {
	Collect(context.Context, time.Time) []domain.Signal
}

type Repository struct{ DB func() *gorm.DB }

type Manager struct {
	mu        sync.RWMutex
	observeMu sync.Mutex
	evaluator *domain.Evaluator
	collector Collector
	repo      Repository
	now       func() time.Time
	current   domain.Snapshot
	started   bool
	cancel    context.CancelFunc
	done      chan struct{}
}

var shared = newDefaultManager()

func Shared() *Manager { return shared }

func newDefaultManager() *Manager {
	evaluator, _ := domain.NewEvaluator(panelpressure.DefaultThresholds())
	return NewManager(evaluator, SystemCollector{
		Paths:      pressureevidence.Paths{DataPath: configstorage.GetDBFolderPath(), WALPath: configstorage.GetDBPath() + "-wal"},
		Thresholds: panelpressure.DefaultThresholds(),
	}, Repository{DB: dbsqlite.DB})
}

func NewManager(evaluator *domain.Evaluator, collector Collector, repository Repository) *Manager {
	if evaluator == nil {
		evaluator, _ = domain.NewEvaluator(panelpressure.DefaultThresholds())
	}
	if collector == nil {
		collector = SystemCollector{}
	}
	return &Manager{evaluator: evaluator, collector: collector, repo: repository, now: time.Now,
		current: domain.Snapshot{State: domain.StateUnknown, ReasonCodes: []string{"pressure_not_observed"}}}
}

func (m *Manager) Start(ctx context.Context) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	m.started = true
	m.cancel = cancel
	m.done = done
	m.mu.Unlock()
	_ = m.Observe(runCtx)
	go func() {
		defer close(done)
		ticker := time.NewTicker(PollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				m.mu.Lock()
				if m.done == done {
					m.started = false
					m.cancel = nil
					m.done = nil
				}
				m.mu.Unlock()
				return
			case <-ticker.C:
				observeCtx, stopObserve := context.WithTimeout(runCtx, 5*time.Second)
				_ = m.Observe(observeCtx)
				stopObserve()
			}
		}
	}()
}

func (m *Manager) Stop(ctx context.Context) error {
	if m == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.RLock()
	cancel, done := m.cancel, m.done
	m.mu.RUnlock()
	if cancel == nil || done == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) Observe(ctx context.Context) error {
	if m == nil || m.evaluator == nil || m.collector == nil {
		return errors.New("resource pressure manager is unavailable")
	}
	ctx, release, err := dbsqlite.AcquireOperation(ctx)
	if err != nil {
		return err
	}
	defer release()
	m.observeMu.Lock()
	defer m.observeMu.Unlock()
	now := m.now()
	snapshot := m.evaluator.Evaluate(now, m.collector.Collect(ctx, now))
	m.mu.RLock()
	previous := m.current
	m.mu.RUnlock()
	if snapshot.State != previous.State || snapshot.Revision != previous.Revision {
		if err := m.persist(ctx, previous, snapshot); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.current = snapshot
	m.mu.Unlock()
	return nil
}

func (m *Manager) Current() domain.Snapshot {
	if m == nil {
		return domain.Snapshot{State: domain.StateUnknown, ReasonCodes: []string{"pressure_manager_unavailable"}}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	copySnapshot := m.current
	copySnapshot.Signals = append([]domain.Signal(nil), m.current.Signals...)
	copySnapshot.ReasonCodes = append([]string(nil), m.current.ReasonCodes...)
	if copySnapshot.ObservedAt > 0 && m.now().After(time.Unix(copySnapshot.ObservedAt, 0).Add(domain.DefaultFreshness)) {
		copySnapshot.PreviousState, copySnapshot.State = copySnapshot.State, domain.StateUnknown
		copySnapshot.ReasonCodes = []string{"pressure_snapshot_stale"}
	}
	return copySnapshot
}

func (m *Manager) Admission(pressureClass string) panelpressure.Admission {
	return panelpressure.Decide(m.Current().State, pressureClass)
}

func (m *Manager) persist(ctx context.Context, previous, current domain.Snapshot) error {
	if m.repo.DB == nil || m.repo.DB() == nil {
		return nil
	}
	db := m.repo.DB().WithContext(ctx)
	return db.Transaction(func(tx *gorm.DB) error {
		row := model.ResourcePressureState{Scope: "panel", State: string(current.State), PreviousState: string(current.PreviousState),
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
			return prunePersistedTransitions(tx)
		}
		return nil
	})
}

func prunePersistedTransitions(tx *gorm.DB) error {
	if tx == nil {
		return errors.New("resource pressure transition repository is unavailable")
	}
	var floor uint64
	if err := tx.Model(&model.ResourcePressureTransition{}).Select("sequence").
		Order("sequence DESC").Offset(MaxPersistedTransitions - 1).Limit(1).Scan(&floor).Error; err != nil {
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

type SystemCollector = pressureevidence.SystemCollector

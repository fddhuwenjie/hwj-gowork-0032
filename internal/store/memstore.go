package store

import (
	"errors"
	"sync"

	"showcase-inspection/internal/domain"
)

var (
	ErrNotFound      = errors.New("记录不存在")
	ErrAlreadyExists = errors.New("记录已存在")
)

// Transaction exposes an isolated, lock-free view used by one atomic update.
type Transaction interface {
	SaveCollectionGroup(domain.CollectionGroup) error
	GetCollectionGroup(string) (domain.CollectionGroup, error)
	ListCollectionGroups() []domain.CollectionGroup
	SaveShowcase(domain.Showcase) error
	GetShowcase(string) (domain.Showcase, error)
	ListShowcases() []domain.Showcase
	SaveSensor(domain.Sensor) error
	GetSensor(string) (domain.Sensor, error)
	ListSensors() []domain.Sensor
	SaveThresholdScheme(domain.ThresholdScheme) error
	GetThresholdScheme(string) (domain.ThresholdScheme, error)
	ListThresholdSchemes() []domain.ThresholdScheme
	UpdateThresholdScheme(domain.ThresholdScheme) error
	SaveReadingWindow(domain.ReadingWindow) error
	GetReadingWindow(string) (domain.ReadingWindow, error)
	ListReadingWindows() []domain.ReadingWindow
	UpdateReadingWindow(domain.ReadingWindow) error
	SaveDisposalRecord(domain.DisposalRecord) error
	GetDisposalRecord(string) (domain.DisposalRecord, error)
	ListDisposalRecords() []domain.DisposalRecord
	UpdateDisposalRecord(domain.DisposalRecord) error
}

type Store interface {
	RunTransaction(func(Transaction) error) error
	Snapshot() Snapshot
	SaveCollectionGroup(domain.CollectionGroup) error
	GetCollectionGroup(string) (domain.CollectionGroup, error)
	ListCollectionGroups() ([]domain.CollectionGroup, error)
	SaveShowcase(domain.Showcase) error
	GetShowcase(string) (domain.Showcase, error)
	ListShowcases() ([]domain.Showcase, error)
	SaveSensor(domain.Sensor) error
	GetSensor(string) (domain.Sensor, error)
	ListSensors() ([]domain.Sensor, error)
	SaveThresholdScheme(domain.ThresholdScheme) error
	GetThresholdScheme(string) (domain.ThresholdScheme, error)
	ListThresholdSchemes() ([]domain.ThresholdScheme, error)
	UpdateThresholdScheme(domain.ThresholdScheme) error
	SaveReadingWindow(domain.ReadingWindow) error
	GetReadingWindow(string) (domain.ReadingWindow, error)
	ListReadingWindows() ([]domain.ReadingWindow, error)
	UpdateReadingWindow(domain.ReadingWindow) error
	SaveDisposalRecord(domain.DisposalRecord) error
	GetDisposalRecord(string) (domain.DisposalRecord, error)
	ListDisposalRecords() ([]domain.DisposalRecord, error)
	UpdateDisposalRecord(domain.DisposalRecord) error
}

type data struct {
	collectionGroups map[string]domain.CollectionGroup
	showcases        map[string]domain.Showcase
	sensors          map[string]domain.Sensor
	thresholdSchemes map[string]domain.ThresholdScheme
	readingWindows   map[string]domain.ReadingWindow
	disposalRecords  map[string]domain.DisposalRecord
}

// Snapshot is a deep-copied, consistent read view.
type Snapshot struct {
	CollectionGroups []domain.CollectionGroup
	Showcases        []domain.Showcase
	Sensors          []domain.Sensor
	ThresholdSchemes []domain.ThresholdScheme
	ReadingWindows   []domain.ReadingWindow
	DisposalRecords  []domain.DisposalRecord
}

type MemStore struct {
	mu sync.RWMutex
	data
}

func NewMemStore() *MemStore {
	return &MemStore{data: newData()}
}

func newData() data {
	return data{
		collectionGroups: make(map[string]domain.CollectionGroup),
		showcases:        make(map[string]domain.Showcase),
		sensors:          make(map[string]domain.Sensor),
		thresholdSchemes: make(map[string]domain.ThresholdScheme),
		readingWindows:   make(map[string]domain.ReadingWindow),
		disposalRecords:  make(map[string]domain.DisposalRecord),
	}
}

// RunTransaction executes the callback against a deep copy and commits only on success.
func (m *MemStore) RunTransaction(fn func(Transaction) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	working := cloneData(m.data)
	if err := fn(&memoryTx{data: working}); err != nil {
		return err
	}
	m.data = working
	return nil
}

func (m *MemStore) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return snapshotData(m.data)
}

func (m *MemStore) SaveCollectionGroup(v domain.CollectionGroup) error {
	return m.RunTransaction(func(tx Transaction) error { return tx.SaveCollectionGroup(v) })
}
func (m *MemStore) GetCollectionGroup(id string) (domain.CollectionGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return get(m.collectionGroups, id)
}
func (m *MemStore) ListCollectionGroups() ([]domain.CollectionGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return list(m.collectionGroups), nil
}

func (m *MemStore) SaveShowcase(v domain.Showcase) error {
	return m.RunTransaction(func(tx Transaction) error { return tx.SaveShowcase(v) })
}
func (m *MemStore) GetShowcase(id string) (domain.Showcase, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return get(m.showcases, id)
}
func (m *MemStore) ListShowcases() ([]domain.Showcase, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return list(m.showcases), nil
}

func (m *MemStore) SaveSensor(v domain.Sensor) error {
	return m.RunTransaction(func(tx Transaction) error { return tx.SaveSensor(v) })
}
func (m *MemStore) GetSensor(id string) (domain.Sensor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return get(m.sensors, id)
}
func (m *MemStore) ListSensors() ([]domain.Sensor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return list(m.sensors), nil
}

func (m *MemStore) SaveThresholdScheme(v domain.ThresholdScheme) error {
	return m.RunTransaction(func(tx Transaction) error { return tx.SaveThresholdScheme(v) })
}
func (m *MemStore) GetThresholdScheme(id string) (domain.ThresholdScheme, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	value, err := get(m.thresholdSchemes, id)
	return cloneThresholdScheme(value), err
}
func (m *MemStore) ListThresholdSchemes() ([]domain.ThresholdScheme, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneThresholdSchemes(list(m.thresholdSchemes)), nil
}
func (m *MemStore) UpdateThresholdScheme(v domain.ThresholdScheme) error {
	return m.RunTransaction(func(tx Transaction) error { return tx.UpdateThresholdScheme(v) })
}

func (m *MemStore) SaveReadingWindow(v domain.ReadingWindow) error {
	return m.RunTransaction(func(tx Transaction) error { return tx.SaveReadingWindow(v) })
}
func (m *MemStore) GetReadingWindow(id string) (domain.ReadingWindow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	value, err := get(m.readingWindows, id)
	return cloneReadingWindow(value), err
}
func (m *MemStore) ListReadingWindows() ([]domain.ReadingWindow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneReadingWindows(list(m.readingWindows)), nil
}
func (m *MemStore) UpdateReadingWindow(v domain.ReadingWindow) error {
	return m.RunTransaction(func(tx Transaction) error { return tx.UpdateReadingWindow(v) })
}

func (m *MemStore) SaveDisposalRecord(v domain.DisposalRecord) error {
	return m.RunTransaction(func(tx Transaction) error { return tx.SaveDisposalRecord(v) })
}
func (m *MemStore) GetDisposalRecord(id string) (domain.DisposalRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	value, err := get(m.disposalRecords, id)
	return cloneDisposalRecord(value), err
}
func (m *MemStore) ListDisposalRecords() ([]domain.DisposalRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneDisposalRecords(list(m.disposalRecords)), nil
}
func (m *MemStore) UpdateDisposalRecord(v domain.DisposalRecord) error {
	return m.RunTransaction(func(tx Transaction) error { return tx.UpdateDisposalRecord(v) })
}

type memoryTx struct{ data }

func (t *memoryTx) SaveCollectionGroup(v domain.CollectionGroup) error {
	return save(t.collectionGroups, v.ID, v)
}
func (t *memoryTx) GetCollectionGroup(id string) (domain.CollectionGroup, error) {
	return get(t.collectionGroups, id)
}
func (t *memoryTx) ListCollectionGroups() []domain.CollectionGroup { return list(t.collectionGroups) }
func (t *memoryTx) SaveShowcase(v domain.Showcase) error           { return save(t.showcases, v.ID, v) }
func (t *memoryTx) GetShowcase(id string) (domain.Showcase, error) { return get(t.showcases, id) }
func (t *memoryTx) ListShowcases() []domain.Showcase               { return list(t.showcases) }
func (t *memoryTx) SaveSensor(v domain.Sensor) error               { return save(t.sensors, v.ID, v) }
func (t *memoryTx) GetSensor(id string) (domain.Sensor, error)     { return get(t.sensors, id) }
func (t *memoryTx) ListSensors() []domain.Sensor                   { return list(t.sensors) }
func (t *memoryTx) SaveThresholdScheme(v domain.ThresholdScheme) error {
	return save(t.thresholdSchemes, v.ID, cloneThresholdScheme(v))
}
func (t *memoryTx) GetThresholdScheme(id string) (domain.ThresholdScheme, error) {
	value, err := get(t.thresholdSchemes, id)
	return cloneThresholdScheme(value), err
}
func (t *memoryTx) ListThresholdSchemes() []domain.ThresholdScheme {
	return cloneThresholdSchemes(list(t.thresholdSchemes))
}
func (t *memoryTx) UpdateThresholdScheme(v domain.ThresholdScheme) error {
	return update(t.thresholdSchemes, v.ID, cloneThresholdScheme(v))
}
func (t *memoryTx) SaveReadingWindow(v domain.ReadingWindow) error {
	return save(t.readingWindows, v.ID, cloneReadingWindow(v))
}
func (t *memoryTx) GetReadingWindow(id string) (domain.ReadingWindow, error) {
	value, err := get(t.readingWindows, id)
	return cloneReadingWindow(value), err
}
func (t *memoryTx) ListReadingWindows() []domain.ReadingWindow {
	return cloneReadingWindows(list(t.readingWindows))
}
func (t *memoryTx) UpdateReadingWindow(v domain.ReadingWindow) error {
	return update(t.readingWindows, v.ID, cloneReadingWindow(v))
}
func (t *memoryTx) SaveDisposalRecord(v domain.DisposalRecord) error {
	return save(t.disposalRecords, v.ID, cloneDisposalRecord(v))
}
func (t *memoryTx) GetDisposalRecord(id string) (domain.DisposalRecord, error) {
	value, err := get(t.disposalRecords, id)
	return cloneDisposalRecord(value), err
}
func (t *memoryTx) ListDisposalRecords() []domain.DisposalRecord {
	return cloneDisposalRecords(list(t.disposalRecords))
}
func (t *memoryTx) UpdateDisposalRecord(v domain.DisposalRecord) error {
	return update(t.disposalRecords, v.ID, cloneDisposalRecord(v))
}

func save[T any](items map[string]T, id string, value T) error {
	if _, ok := items[id]; ok {
		return ErrAlreadyExists
	}
	items[id] = value
	return nil
}

func update[T any](items map[string]T, id string, value T) error {
	if _, ok := items[id]; !ok {
		return ErrNotFound
	}
	items[id] = value
	return nil
}

func get[T any](items map[string]T, id string) (T, error) {
	value, ok := items[id]
	if !ok {
		var zero T
		return zero, ErrNotFound
	}
	return value, nil
}

func list[T any](items map[string]T) []T {
	result := make([]T, 0, len(items))
	for _, value := range items {
		result = append(result, value)
	}
	return result
}

func cloneData(source data) data {
	result := newData()
	for id, value := range source.collectionGroups {
		result.collectionGroups[id] = value
	}
	for id, value := range source.showcases {
		result.showcases[id] = value
	}
	for id, value := range source.sensors {
		result.sensors[id] = value
	}
	for id, value := range source.thresholdSchemes {
		result.thresholdSchemes[id] = cloneThresholdScheme(value)
	}
	for id, value := range source.readingWindows {
		result.readingWindows[id] = cloneReadingWindow(value)
	}
	for id, value := range source.disposalRecords {
		result.disposalRecords[id] = cloneDisposalRecord(value)
	}
	return result
}

func snapshotData(source data) Snapshot {
	copy := cloneData(source)
	return Snapshot{
		CollectionGroups: list(copy.collectionGroups),
		Showcases:        list(copy.showcases),
		Sensors:          list(copy.sensors),
		ThresholdSchemes: list(copy.thresholdSchemes),
		ReadingWindows:   list(copy.readingWindows),
		DisposalRecords:  list(copy.disposalRecords),
	}
}

func cloneThresholdScheme(value domain.ThresholdScheme) domain.ThresholdScheme {
	if value.PublishedAt != nil {
		timestamp := *value.PublishedAt
		value.PublishedAt = &timestamp
	}
	return value
}

func cloneThresholdSchemes(values []domain.ThresholdScheme) []domain.ThresholdScheme {
	result := make([]domain.ThresholdScheme, len(values))
	for i, value := range values {
		result[i] = cloneThresholdScheme(value)
	}
	return result
}

func cloneReadingWindow(value domain.ReadingWindow) domain.ReadingWindow {
	value.Readings = append([]domain.Reading(nil), value.Readings...)
	if value.EndTime != nil {
		timestamp := *value.EndTime
		value.EndTime = &timestamp
	}
	return value
}

func cloneReadingWindows(values []domain.ReadingWindow) []domain.ReadingWindow {
	result := make([]domain.ReadingWindow, len(values))
	for i, value := range values {
		result[i] = cloneReadingWindow(value)
	}
	return result
}

func cloneDisposalRecord(value domain.DisposalRecord) domain.DisposalRecord {
	value.WindowIDs = append([]string(nil), value.WindowIDs...)
	if value.StartedAt != nil {
		timestamp := *value.StartedAt
		value.StartedAt = &timestamp
	}
	if value.ClosedAt != nil {
		timestamp := *value.ClosedAt
		value.ClosedAt = &timestamp
	}
	return value
}

func cloneDisposalRecords(values []domain.DisposalRecord) []domain.DisposalRecord {
	result := make([]domain.DisposalRecord, len(values))
	for i, value := range values {
		result[i] = cloneDisposalRecord(value)
	}
	return result
}

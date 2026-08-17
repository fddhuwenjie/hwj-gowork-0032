package service

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"showcase-inspection/internal/clock"
	"showcase-inspection/internal/domain"
	"showcase-inspection/internal/store"
)

var (
	ErrInvalidName            = errors.New("名称不能为空")
	ErrInvalidSensitivity     = errors.New("敏感度等级必须在1-5之间")
	ErrInvalidThreshold       = errors.New("阈值参数无效")
	ErrInvalidReadingValue    = errors.New("读数参数无效")
	ErrSensorNotBelong        = errors.New("传感器不属于该展柜")
	ErrSensorDisabled         = errors.New("传感器已被停用")
	ErrSchemeNotDraft         = errors.New("阈值方案不是草稿状态，不能发布")
	ErrNoPublishedScheme      = errors.New("没有已发布的阈值方案")
	ErrWindowNotOpen          = errors.New("读数窗口未处于打开状态")
	ErrReadingBeforeWindow    = errors.New("读数时间不得早于窗口开始时间")
	ErrReadingInFuture        = errors.New("读数时间不得晚于当前时间")
	ErrReadingTimeNotIncrease = errors.New("读数时间必须严格递增")
	ErrDisposalStateInvalid   = errors.New("处置记录状态不允许该操作")
)

type Service struct {
	store     store.Store
	clock     clock.Clock
	idCounter atomic.Uint64
}

func NewService(s store.Store, c clock.Clock) *Service {
	return &Service{store: s, clock: c}
}

func (s *Service) nextID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, s.idCounter.Add(1))
}

func (s *Service) CreateCollectionGroup(name string, sensitivity int) (domain.CollectionGroup, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.CollectionGroup{}, ErrInvalidName
	}
	if sensitivity < 1 || sensitivity > 5 {
		return domain.CollectionGroup{}, ErrInvalidSensitivity
	}
	cg := domain.CollectionGroup{ID: s.nextID("cg"), Name: name, SensitivityLevel: sensitivity}
	if err := s.store.RunTransaction(func(tx store.Transaction) error {
		return tx.SaveCollectionGroup(cg)
	}); err != nil {
		return domain.CollectionGroup{}, err
	}
	return cg, nil
}

func (s *Service) CreateShowcase(name, collectionGroupID string) (domain.Showcase, error) {
	name = strings.TrimSpace(name)
	collectionGroupID = strings.TrimSpace(collectionGroupID)
	if name == "" || collectionGroupID == "" {
		return domain.Showcase{}, ErrInvalidName
	}
	sc := domain.Showcase{ID: s.nextID("sc"), Name: name, CollectionGroupID: collectionGroupID}
	if err := s.store.RunTransaction(func(tx store.Transaction) error {
		if _, err := tx.GetCollectionGroup(collectionGroupID); err != nil {
			return err
		}
		return tx.SaveShowcase(sc)
	}); err != nil {
		return domain.Showcase{}, err
	}
	return sc, nil
}

func (s *Service) CreateSensor(showcaseID, sensorType string) (domain.Sensor, error) {
	showcaseID = strings.TrimSpace(showcaseID)
	sensorType = strings.TrimSpace(sensorType)
	if showcaseID == "" {
		return domain.Sensor{}, ErrInvalidName
	}
	if sensorType == "" {
		sensorType = "temp_humidity"
	}
	sensor := domain.Sensor{ID: s.nextID("sen"), ShowcaseID: showcaseID, Type: sensorType, Enabled: true}
	if err := s.store.RunTransaction(func(tx store.Transaction) error {
		if _, err := tx.GetShowcase(showcaseID); err != nil {
			return err
		}
		return tx.SaveSensor(sensor)
	}); err != nil {
		return domain.Sensor{}, err
	}
	return sensor, nil
}

func (s *Service) CreateThresholdScheme(name string, values domain.ThresholdValues) (domain.ThresholdScheme, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.ThresholdScheme{}, ErrInvalidName
	}
	if !validThreshold(values) {
		return domain.ThresholdScheme{}, ErrInvalidThreshold
	}
	ts := domain.ThresholdScheme{ID: s.nextID("ts"), Name: name, Values: values, Status: domain.SchemeDraft, CreatedAt: s.clock.Now()}
	if err := s.store.RunTransaction(func(tx store.Transaction) error {
		return tx.SaveThresholdScheme(ts)
	}); err != nil {
		return domain.ThresholdScheme{}, err
	}
	return ts, nil
}

func (s *Service) PublishThresholdScheme(id string) (domain.ThresholdScheme, error) {
	var published domain.ThresholdScheme
	now := s.clock.Now()
	err := s.store.RunTransaction(func(tx store.Transaction) error {
		ts, err := tx.GetThresholdScheme(strings.TrimSpace(id))
		if err != nil {
			return err
		}
		if ts.Status != domain.SchemeDraft {
			return ErrSchemeNotDraft
		}
		// Deprecate currently published schemes before promoting the new one.
		// This runs inside the transaction so a failed publish (e.g. the target
		// is no longer a draft) leaves the previously published scheme intact.
		for _, scheme := range tx.ListThresholdSchemes() {
			if scheme.Status != domain.SchemePublished {
				continue
			}
			scheme.Status = domain.SchemeDeprecated
			if err := tx.UpdateThresholdScheme(scheme); err != nil {
				return err
			}
		}
		maxVersion := 0
		for _, candidate := range tx.ListThresholdSchemes() {
			if candidate.Version > maxVersion {
				maxVersion = candidate.Version
			}
		}
		ts.Status = domain.SchemePublished
		ts.Version = maxVersion + 1
		ts.PublishedAt = &now
		if err := tx.UpdateThresholdScheme(ts); err != nil {
			return err
		}
		published = ts
		return nil
	})
	if err != nil {
		return domain.ThresholdScheme{}, err
	}
	return published, nil
}

func (s *Service) CreateReadingWindow(showcaseID, sensorID string) (domain.ReadingWindow, error) {
	showcaseID = strings.TrimSpace(showcaseID)
	sensorID = strings.TrimSpace(sensorID)
	if showcaseID == "" || sensorID == "" {
		return domain.ReadingWindow{}, ErrInvalidName
	}
	rw := domain.ReadingWindow{ID: s.nextID("rw"), ShowcaseID: showcaseID, SensorID: sensorID, StartTime: s.clock.Now(), Status: domain.WindowOpen, Readings: []domain.Reading{}}
	err := s.store.RunTransaction(func(tx store.Transaction) error {
		if _, err := tx.GetShowcase(showcaseID); err != nil {
			return err
		}
		sensor, err := tx.GetSensor(sensorID)
		if err != nil {
			return err
		}
		if sensor.ShowcaseID != showcaseID {
			return ErrSensorNotBelong
		}
		if !sensor.Enabled {
			return ErrSensorDisabled
		}
		scheme, err := latestPublishedScheme(tx.ListThresholdSchemes())
		if err != nil {
			return err
		}
		rw.ThresholdSchemeID = scheme.ID
		rw.Threshold = scheme.Values
		return tx.SaveReadingWindow(rw)
	})
	if err != nil {
		return domain.ReadingWindow{}, err
	}
	return rw, nil
}

func latestPublishedScheme(schemes []domain.ThresholdScheme) (domain.ThresholdScheme, error) {
	var latest domain.ThresholdScheme
	found := false
	for _, scheme := range schemes {
		if scheme.Status != domain.SchemePublished {
			continue
		}
		if !found || scheme.Version > latest.Version || (scheme.Version == latest.Version && scheme.ID > latest.ID) {
			latest = scheme
			found = true
		}
	}
	if !found {
		return domain.ThresholdScheme{}, ErrNoPublishedScheme
	}
	return latest, nil
}

func (s *Service) AppendReading(windowID string, readingTime time.Time, temperature, humidity float64) (domain.ReadingWindow, error) {
	if !validReading(temperature, humidity) {
		return domain.ReadingWindow{}, ErrInvalidReadingValue
	}
	now := s.clock.Now()
	if readingTime.After(now) {
		return domain.ReadingWindow{}, ErrReadingInFuture
	}
	var result domain.ReadingWindow
	err := s.store.RunTransaction(func(tx store.Transaction) error {
		rw, err := tx.GetReadingWindow(strings.TrimSpace(windowID))
		if err != nil {
			return err
		}
		if rw.Status != domain.WindowOpen {
			return ErrWindowNotOpen
		}
		if readingTime.Before(rw.StartTime) {
			return ErrReadingBeforeWindow
		}
		if len(rw.Readings) > 0 && !readingTime.After(rw.Readings[len(rw.Readings)-1].Time) {
			return ErrReadingTimeNotIncrease
		}
		sensor, err := tx.GetSensor(rw.SensorID)
		if err != nil {
			return err
		}
		if sensor.ShowcaseID != rw.ShowcaseID {
			return ErrSensorNotBelong
		}
		if !sensor.Enabled {
			return ErrSensorDisabled
		}
		rw.Readings = append(rw.Readings, domain.Reading{Time: readingTime, Temperature: temperature, Humidity: humidity})
		risk, err := detectRisk(tx, rw)
		if err != nil {
			return err
		}
		if risk.detected {
			if err := s.attachRisk(tx, &rw, risk, now); err != nil {
				return err
			}
		}
		if err := tx.UpdateReadingWindow(rw); err != nil {
			return err
		}
		result = rw
		return nil
	})
	if err != nil {
		return domain.ReadingWindow{}, err
	}
	return result, nil
}

type riskDetection struct {
	detected bool
	level    domain.RiskLevel
	reason   string
}

func (s *Service) attachRisk(tx store.Transaction, rw *domain.ReadingWindow, risk riskDetection, now time.Time) error {
	var active []domain.DisposalRecord
	for _, record := range tx.ListDisposalRecords() {
		if record.ShowcaseID == rw.ShowcaseID && record.Status != domain.DisposalClosed {
			active = append(active, record)
		}
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].CreatedAt.Equal(active[j].CreatedAt) {
			return active[i].ID < active[j].ID
		}
		return active[i].CreatedAt.Before(active[j].CreatedAt)
	})
	if len(active) == 0 {
		record := domain.DisposalRecord{ID: s.nextID("dr"), ShowcaseID: rw.ShowcaseID, RiskLevel: risk.level, Reason: risk.reason, WindowIDs: []string{rw.ID}, Status: domain.DisposalPending, CreatedAt: now}
		if err := tx.SaveDisposalRecord(record); err != nil {
			return err
		}
	} else {
		record := active[0]
		if !contains(record.WindowIDs, rw.ID) {
			record.WindowIDs = append(record.WindowIDs, rw.ID)
		}
		if riskRank(risk.level) > riskRank(record.RiskLevel) {
			record.RiskLevel = risk.level
			record.Reason = risk.reason
		}
		if err := tx.UpdateDisposalRecord(record); err != nil {
			return err
		}
	}
	rw.Status = domain.WindowClosed
	rw.EndTime = &now
	return nil
}

func (s *Service) StartDisposal(id string) (domain.DisposalRecord, error) {
	var result domain.DisposalRecord
	now := s.clock.Now()
	err := s.store.RunTransaction(func(tx store.Transaction) error {
		record, err := tx.GetDisposalRecord(strings.TrimSpace(id))
		if err != nil {
			return err
		}
		if record.Status != domain.DisposalPending {
			return ErrDisposalStateInvalid
		}
		record.Status = domain.DisposalInProgress
		record.StartedAt = &now
		if err := tx.UpdateDisposalRecord(record); err != nil {
			return err
		}
		result = record
		return nil
	})
	if err != nil {
		return domain.DisposalRecord{}, err
	}
	return result, nil
}

func (s *Service) CloseDisposal(id string) (domain.DisposalRecord, error) {
	var result domain.DisposalRecord
	now := s.clock.Now()
	err := s.store.RunTransaction(func(tx store.Transaction) error {
		record, err := tx.GetDisposalRecord(strings.TrimSpace(id))
		if err != nil {
			return err
		}
		if record.Status != domain.DisposalInProgress {
			return ErrDisposalStateInvalid
		}
		record.Status = domain.DisposalClosed
		record.ClosedAt = &now
		if err := tx.UpdateDisposalRecord(record); err != nil {
			return err
		}
		result = record
		return nil
	})
	if err != nil {
		return domain.DisposalRecord{}, err
	}
	return result, nil
}

type RiskShowcaseInfo struct {
	ShowcaseID        string           `json:"showcase_id"`
	ShowcaseName      string           `json:"showcase_name"`
	CollectionGroupID string           `json:"collection_group_id"`
	SensitivityLevel  int              `json:"sensitivity_level"`
	RiskLevel         domain.RiskLevel `json:"risk_level"`
	Reason            string           `json:"reason"`
	WindowIDs         []string         `json:"window_ids"`
}

func (s *Service) GetRiskShowcases() ([]RiskShowcaseInfo, error) {
	snapshot := s.store.Snapshot()
	showcases := make(map[string]domain.Showcase, len(snapshot.Showcases))
	groups := make(map[string]domain.CollectionGroup, len(snapshot.CollectionGroups))
	for _, showcase := range snapshot.Showcases {
		showcases[showcase.ID] = showcase
	}
	for _, group := range snapshot.CollectionGroups {
		groups[group.ID] = group
	}
	byShowcase := make(map[string]*RiskShowcaseInfo)
	for _, record := range snapshot.DisposalRecords {
		if record.Status == domain.DisposalClosed {
			continue
		}
		showcase, ok := showcases[record.ShowcaseID]
		if !ok {
			return nil, store.ErrNotFound
		}
		group, ok := groups[showcase.CollectionGroupID]
		if !ok {
			return nil, store.ErrNotFound
		}
		info := byShowcase[showcase.ID]
		if info == nil {
			info = &RiskShowcaseInfo{ShowcaseID: showcase.ID, ShowcaseName: showcase.Name, CollectionGroupID: group.ID, SensitivityLevel: group.SensitivityLevel, RiskLevel: record.RiskLevel, Reason: record.Reason, WindowIDs: []string{}}
			byShowcase[showcase.ID] = info
		}
		if riskRank(record.RiskLevel) > riskRank(info.RiskLevel) {
			info.RiskLevel = record.RiskLevel
			info.Reason = record.Reason
		}
		for _, windowID := range record.WindowIDs {
			if !contains(info.WindowIDs, windowID) {
				info.WindowIDs = append(info.WindowIDs, windowID)
			}
		}
	}
	result := make([]RiskShowcaseInfo, 0, len(byShowcase))
	for _, info := range byShowcase {
		sort.Strings(info.WindowIDs)
		result = append(result, *info)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ShowcaseID < result[j].ShowcaseID })
	return result, nil
}

func detectRisk(tx store.Transaction, rw domain.ReadingWindow) (riskDetection, error) {
	need := rw.Threshold.ConsecutiveExceedCount
	if need <= 0 {
		return riskDetection{}, ErrInvalidThreshold
	}
	showcase, err := tx.GetShowcase(rw.ShowcaseID)
	if err != nil {
		return riskDetection{}, err
	}
	group, err := tx.GetCollectionGroup(showcase.CollectionGroupID)
	if err != nil {
		return riskDetection{}, err
	}
	start := -1
	found := false
	var maxNormalized, maxTemp, maxHumidity float64
	var maxDuration time.Duration
	for i, reading := range rw.Readings {
		if !exceeds(reading, rw.Threshold) {
			start = -1
			continue
		}
		if start == -1 {
			start = i
		}
		if i-start+1 < need {
			continue
		}
		found = true
		normalized, temp, humidity := segmentAmplitude(rw.Readings[start:i+1], rw.Threshold)
		maxNormalized = math.Max(maxNormalized, normalized)
		maxTemp = math.Max(maxTemp, temp)
		maxHumidity = math.Max(maxHumidity, humidity)
		maxDuration = maxDurationValue(maxDuration, rw.Readings[i].Time.Sub(rw.Readings[start].Time))
	}
	if !found {
		return riskDetection{}, nil
	}
	return riskDetection{detected: true, level: calculateRiskLevel(group.SensitivityLevel, maxNormalized, maxDuration), reason: formatReason(maxTemp, maxHumidity, maxDuration)}, nil
}

func validThreshold(values domain.ThresholdValues) bool {
	return finite(values.TempMax) && finite(values.TempMin) && finite(values.HumidityMax) && finite(values.HumidityMin) && values.TempMax > values.TempMin && values.HumidityMax > values.HumidityMin && values.HumidityMin >= 0 && values.HumidityMax <= 100 && values.ConsecutiveExceedCount > 0
}

func validReading(temperature, humidity float64) bool {
	return finite(temperature) && finite(humidity) && temperature >= -100 && temperature <= 100 && humidity >= 0 && humidity <= 100
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func exceeds(reading domain.Reading, values domain.ThresholdValues) bool {
	return reading.Temperature > values.TempMax || reading.Temperature < values.TempMin || reading.Humidity > values.HumidityMax || reading.Humidity < values.HumidityMin
}

func segmentAmplitude(readings []domain.Reading, values domain.ThresholdValues) (normalized, maxTemp, maxHumidity float64) {
	for _, reading := range readings {
		temp := math.Max(reading.Temperature-values.TempMax, values.TempMin-reading.Temperature)
		humidity := math.Max(reading.Humidity-values.HumidityMax, values.HumidityMin-reading.Humidity)
		maxTemp = math.Max(maxTemp, temp)
		maxHumidity = math.Max(maxHumidity, humidity)
	}
	normalized = math.Max(maxTemp/10, maxHumidity/50)
	return normalized, maxTemp, maxHumidity
}

func calculateRiskLevel(sensitivity int, amplitude float64, duration time.Duration) domain.RiskLevel {
	score := 0.4*float64(sensitivity-1)/4 + 0.3*math.Min(1, amplitude) + 0.3*math.Min(1, duration.Seconds()/3600)
	if score < 0.4 {
		return domain.RiskLevelLow
	}
	if score < 0.7 {
		return domain.RiskLevelMedium
	}
	return domain.RiskLevelHigh
}

func formatReason(maxTemp, maxHumidity float64, duration time.Duration) string {
	parts := make([]string, 0, 3)
	if maxTemp > 0 {
		parts = append(parts, fmt.Sprintf("温度超限 %.2f°C", maxTemp))
	}
	if maxHumidity > 0 {
		parts = append(parts, fmt.Sprintf("湿度超限 %.2f%%RH", maxHumidity))
	}
	parts = append(parts, fmt.Sprintf("连续超限持续 %s", duration))
	return strings.Join(parts, "，")
}

func riskRank(level domain.RiskLevel) int {
	switch level {
	case domain.RiskLevelLow:
		return 1
	case domain.RiskLevelMedium:
		return 2
	case domain.RiskLevelHigh:
		return 3
	default:
		return 0
	}
}

func maxDurationValue(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

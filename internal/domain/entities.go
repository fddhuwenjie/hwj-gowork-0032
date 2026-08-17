package domain

import "time"

type RiskLevel string

const (
	RiskLevelNone   RiskLevel = "none"
	RiskLevelLow    RiskLevel = "low"
	RiskLevelMedium RiskLevel = "medium"
	RiskLevelHigh   RiskLevel = "high"
)

type SchemeStatus string

const (
	SchemeDraft      SchemeStatus = "draft"
	SchemePublished  SchemeStatus = "published"
	SchemeDeprecated SchemeStatus = "deprecated"
)

type WindowStatus string

const (
	WindowOpen   WindowStatus = "open"
	WindowClosed WindowStatus = "closed"
)

type DisposalStatus string

const (
	DisposalPending    DisposalStatus = "pending"
	DisposalInProgress DisposalStatus = "in_progress"
	DisposalClosed     DisposalStatus = "closed"
)

type CollectionGroup struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	SensitivityLevel int    `json:"sensitivity_level"` // 1-5
}

type Showcase struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	CollectionGroupID string `json:"collection_group_id"`
}

type Sensor struct {
	ID         string `json:"id"`
	ShowcaseID string `json:"showcase_id"`
	Type       string `json:"type"`
	Enabled    bool   `json:"enabled"`
}

type ThresholdValues struct {
	TempMax                float64 `json:"temp_max"`
	TempMin                float64 `json:"temp_min"`
	HumidityMax            float64 `json:"humidity_max"`
	HumidityMin            float64 `json:"humidity_min"`
	ConsecutiveExceedCount int     `json:"consecutive_exceed_count"`
}

type ThresholdScheme struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Values      ThresholdValues `json:"values"`
	Status      SchemeStatus    `json:"status"`
	Version     int             `json:"version"`
	CreatedAt   time.Time       `json:"created_at"`
	PublishedAt *time.Time      `json:"published_at,omitempty"`
}

type Reading struct {
	Time        time.Time `json:"time"`
	Temperature float64   `json:"temperature"`
	Humidity    float64   `json:"humidity"`
}

type ReadingWindow struct {
	ID                string          `json:"id"`
	ShowcaseID        string          `json:"showcase_id"`
	SensorID          string          `json:"sensor_id"`
	ThresholdSchemeID string          `json:"threshold_scheme_id"`
	Threshold         ThresholdValues `json:"threshold"`
	StartTime         time.Time       `json:"start_time"`
	EndTime           *time.Time      `json:"end_time,omitempty"`
	Status            WindowStatus    `json:"status"`
	Readings          []Reading       `json:"readings"`
}

type DisposalRecord struct {
	ID         string         `json:"id"`
	ShowcaseID string         `json:"showcase_id"`
	RiskLevel  RiskLevel      `json:"risk_level"`
	Reason     string         `json:"reason"`
	WindowIDs  []string       `json:"window_ids"`
	Status     DisposalStatus `json:"status"`
	CreatedAt  time.Time      `json:"created_at"`
	StartedAt  *time.Time     `json:"started_at,omitempty"`
	ClosedAt   *time.Time     `json:"closed_at,omitempty"`
}

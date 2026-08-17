package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"showcase-inspection/internal/domain"
	"showcase-inspection/internal/service"
	"showcase-inspection/internal/store"
)

type Handler struct{ svc *service.Service }

func NewHandler(svc *service.Service) http.Handler {
	h := &Handler{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/collection-groups", h.handleCreateCollectionGroup)
	mux.HandleFunc("/api/showcases", h.handleCreateShowcase)
	mux.HandleFunc("/api/sensors", h.handleCreateSensor)
	mux.HandleFunc("/api/threshold-schemes", h.handleCreateThresholdScheme)
	mux.HandleFunc("/api/threshold-schemes/", h.handlePublishThresholdScheme)
	mux.HandleFunc("/api/reading-windows", h.handleCreateReadingWindow)
	mux.HandleFunc("/api/reading-windows/", h.handleAppendReading)
	mux.HandleFunc("/api/disposal-records/", h.handleDisposalAction)
	mux.HandleFunc("/api/risk-showcases", h.handleGetRiskShowcases)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	writeJSON(w, statusForError(err), map[string]string{"error": err.Error()})
}

func statusForError(err error) int {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, store.ErrAlreadyExists),
		errors.Is(err, service.ErrSensorNotBelong),
		errors.Is(err, service.ErrSensorDisabled),
		errors.Is(err, service.ErrSchemeNotDraft),
		errors.Is(err, service.ErrNoPublishedScheme),
		errors.Is(err, service.ErrWindowNotOpen),
		errors.Is(err, service.ErrDisposalStateInvalid):
		return http.StatusConflict
	case errors.Is(err, service.ErrInvalidName),
		errors.Is(err, service.ErrInvalidSensitivity),
		errors.Is(err, service.ErrInvalidThreshold),
		errors.Is(err, service.ErrInvalidReadingValue),
		errors.Is(err, service.ErrReadingBeforeWindow),
		errors.Is(err, service.ErrReadingInFuture),
		errors.Is(err, service.ErrReadingTimeNotIncrease):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func readJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("请求 JSON 无效: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("请求体只能包含一个 JSON 对象")
	}
	return nil
}

func requirePost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "方法不允许"})
	return false
}

func (h *Handler) handleCreateCollectionGroup(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var req struct {
		Name             string `json:"name"`
		SensitivityLevel int    `json:"sensitivity_level"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	value, err := h.svc.CreateCollectionGroup(req.Name, req.SensitivityLevel)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": value})
}

func (h *Handler) handleCreateShowcase(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var req struct {
		Name              string `json:"name"`
		CollectionGroupID string `json:"collection_group_id"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	value, err := h.svc.CreateShowcase(req.Name, req.CollectionGroupID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": value})
}

func (h *Handler) handleCreateSensor(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var req struct {
		ShowcaseID string `json:"showcase_id"`
		Type       string `json:"type"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	value, err := h.svc.CreateSensor(req.ShowcaseID, req.Type)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": value})
}

func (h *Handler) handleCreateThresholdScheme(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var req struct {
		Name                   string  `json:"name"`
		TempMax                float64 `json:"temp_max"`
		TempMin                float64 `json:"temp_min"`
		HumidityMax            float64 `json:"humidity_max"`
		HumidityMin            float64 `json:"humidity_min"`
		ConsecutiveExceedCount int     `json:"consecutive_exceed_count"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	value, err := h.svc.CreateThresholdScheme(req.Name, domain.ThresholdValues{
		TempMax: req.TempMax, TempMin: req.TempMin, HumidityMax: req.HumidityMax,
		HumidityMin: req.HumidityMin, ConsecutiveExceedCount: req.ConsecutiveExceedCount,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": value})
}

func (h *Handler) handlePublishThresholdScheme(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	parts := pathParts(r.URL.Path)
	if len(parts) != 4 || parts[3] != "publish" || parts[2] == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "路径无效"})
		return
	}
	value, err := h.svc.PublishThresholdScheme(parts[2])
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": value})
}

func (h *Handler) handleCreateReadingWindow(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var req struct {
		ShowcaseID string `json:"showcase_id"`
		SensorID   string `json:"sensor_id"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	value, err := h.svc.CreateReadingWindow(req.ShowcaseID, req.SensorID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": value})
}

func (h *Handler) handleAppendReading(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	parts := pathParts(r.URL.Path)
	if len(parts) != 4 || parts[3] != "readings" || parts[2] == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "路径无效"})
		return
	}
	var req struct {
		Time        string  `json:"time"`
		Temperature float64 `json:"temperature"`
		Humidity    float64 `json:"humidity"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	readingTime, err := time.Parse(time.RFC3339, req.Time)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "time 必须使用 RFC3339 格式"})
		return
	}
	value, err := h.svc.AppendReading(parts[2], readingTime, req.Temperature, req.Humidity)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": value})
}

func (h *Handler) handleDisposalAction(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	parts := pathParts(r.URL.Path)
	if len(parts) != 4 || parts[2] == "" || (parts[3] != "start" && parts[3] != "close") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "路径无效"})
		return
	}
	var (
		value domain.DisposalRecord
		err   error
	)
	if parts[3] == "start" {
		value, err = h.svc.StartDisposal(parts[2])
	} else {
		value, err = h.svc.CloseDisposal(parts[2])
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": value})
}

func (h *Handler) handleGetRiskShowcases(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "方法不允许"})
		return
	}
	if r.URL.RawQuery != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "该接口不支持查询参数"})
		return
	}
	values, err := h.svc.GetRiskShowcases()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": values})
}

func pathParts(path string) []string {
	return strings.Split(strings.Trim(path, "/"), "/")
}

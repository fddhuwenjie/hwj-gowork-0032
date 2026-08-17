package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"showcase-inspection/internal/service"
	"showcase-inspection/internal/store"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func newTestHandler() (http.Handler, time.Time) {
	now := time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC)
	return NewHandler(service.NewService(store.NewMemStore(), fixedClock{now: now})), now
}

func request(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func responseID(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	var response struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("解析响应失败: %v body=%s", err, recorder.Body.String())
	}
	if response.Data.ID == "" {
		t.Fatalf("响应缺少 ID: %s", recorder.Body.String())
	}
	return response.Data.ID
}

func TestHTTPCompleteFlowAndReadingRoute(t *testing.T) {
	handler, now := newTestHandler()
	group := request(t, handler, http.MethodPost, "/api/collection-groups", `{"name":"书画","sensitivity_level":4}`)
	if group.Code != http.StatusCreated {
		t.Fatalf("创建藏品组状态码=%d body=%s", group.Code, group.Body.String())
	}
	groupID := responseID(t, group)
	showcase := request(t, handler, http.MethodPost, "/api/showcases", `{"name":"一号柜","collection_group_id":"`+groupID+`"}`)
	showcaseID := responseID(t, showcase)
	sensor := request(t, handler, http.MethodPost, "/api/sensors", `{"showcase_id":"`+showcaseID+`","type":"temp_humidity"}`)
	sensorID := responseID(t, sensor)
	scheme := request(t, handler, http.MethodPost, "/api/threshold-schemes", `{"name":"标准方案","temp_max":30,"temp_min":15,"humidity_max":70,"humidity_min":30,"consecutive_exceed_count":1}`)
	schemeID := responseID(t, scheme)
	published := request(t, handler, http.MethodPost, "/api/threshold-schemes/"+schemeID+"/publish", "")
	if published.Code != http.StatusOK {
		t.Fatalf("发布方案状态码=%d body=%s", published.Code, published.Body.String())
	}
	window := request(t, handler, http.MethodPost, "/api/reading-windows", `{"showcase_id":"`+showcaseID+`","sensor_id":"`+sensorID+`"}`)
	windowID := responseID(t, window)
	reading := request(t, handler, http.MethodPost, "/api/reading-windows/"+windowID+"/readings", `{"time":"`+now.Format(time.RFC3339)+`","temperature":35,"humidity":80}`)
	if reading.Code != http.StatusOK {
		t.Fatalf("追加读数状态码=%d body=%s", reading.Code, reading.Body.String())
	}
	risk := request(t, handler, http.MethodGet, "/api/risk-showcases", "")
	if risk.Code != http.StatusOK {
		t.Fatalf("查询风险状态码=%d body=%s", risk.Code, risk.Body.String())
	}
	var response struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(risk.Body.Bytes(), &response); err != nil || len(response.Data) != 1 {
		t.Fatalf("风险响应异常: err=%v body=%s", err, risk.Body.String())
	}
}

func TestHTTPValidationAndErrorMapping(t *testing.T) {
	handler, now := newTestHandler()
	tests := []struct {
		name   string
		method string
		path   string
		body   string
		want   int
	}{
		{"unknown field", http.MethodPost, "/api/collection-groups", `{"name":"书画","sensitivity_level":3,"extra":true}`, http.StatusBadRequest},
		{"trailing json", http.MethodPost, "/api/collection-groups", `{"name":"书画","sensitivity_level":3}{}`, http.StatusBadRequest},
		{"missing parent", http.MethodPost, "/api/showcases", `{"name":"一号柜","collection_group_id":"missing"}`, http.StatusNotFound},
		{"missing window", http.MethodPost, "/api/reading-windows/missing/readings", `{"time":"` + now.Format(time.RFC3339) + `","temperature":20,"humidity":50}`, http.StatusNotFound},
		{"invalid route", http.MethodPost, "/api/reading-windows/missing/unknown", `{}`, http.StatusNotFound},
		{"unsupported query", http.MethodGet, "/api/risk-showcases?status=open", "", http.StatusBadRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := request(t, handler, test.method, test.path, test.body)
			if response.Code != test.want {
				t.Fatalf("状态码=%d want=%d body=%s", response.Code, test.want, response.Body.String())
			}
		})
	}

	group := request(t, handler, http.MethodPost, "/api/collection-groups", `{"name":"书画","sensitivity_level":3}`)
	groupID := responseID(t, group)
	showcase := request(t, handler, http.MethodPost, "/api/showcases", `{"name":"一号柜","collection_group_id":"`+groupID+`"}`)
	showcaseID := responseID(t, showcase)
	sensor := request(t, handler, http.MethodPost, "/api/sensors", `{"showcase_id":"`+showcaseID+`"}`)
	sensorID := responseID(t, sensor)
	conflict := request(t, handler, http.MethodPost, "/api/reading-windows", `{"showcase_id":"`+showcaseID+`","sensor_id":"`+sensorID+`"}`)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("缺少已发布方案应返回 409，实际=%d body=%s", conflict.Code, conflict.Body.String())
	}
}

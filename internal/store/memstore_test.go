package store

import (
	"errors"
	"testing"
	"time"

	"showcase-inspection/internal/domain"
)

func TestCompositeValuesAreDeepCopied(t *testing.T) {
	mem := NewMemStore()
	end := time.Date(2025, 2, 1, 10, 0, 0, 0, time.UTC)
	originalEnd := end
	window := domain.ReadingWindow{
		ID: "rw-1", EndTime: &end, Status: domain.WindowClosed,
		Readings: []domain.Reading{{Time: end, Temperature: 20, Humidity: 50}},
	}
	if err := mem.SaveReadingWindow(window); err != nil {
		t.Fatal(err)
	}
	window.Readings[0].Temperature = 99
	*window.EndTime = end.Add(time.Hour)

	got, err := mem.GetReadingWindow(window.ID)
	if err != nil {
		t.Fatal(err)
	}
	got.Readings[0].Temperature = -99
	*got.EndTime = end.Add(2 * time.Hour)

	again, err := mem.GetReadingWindow(window.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Readings[0].Temperature != 20 || !again.EndTime.Equal(originalEnd) {
		t.Fatalf("内部窗口被外部修改: %+v", again)
	}

	closed := end.Add(time.Hour)
	record := domain.DisposalRecord{ID: "dr-1", WindowIDs: []string{"rw-1"}, ClosedAt: &closed}
	if err := mem.SaveDisposalRecord(record); err != nil {
		t.Fatal(err)
	}
	record.WindowIDs[0] = "changed"
	listed, err := mem.ListDisposalRecords()
	if err != nil {
		t.Fatal(err)
	}
	listed[0].WindowIDs[0] = "also-changed"
	stored, err := mem.GetDisposalRecord(record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.WindowIDs[0] != "rw-1" {
		t.Fatalf("内部处置窗口列表被外部修改: %+v", stored.WindowIDs)
	}
}

func TestTransactionFailureRollsBackAllWrites(t *testing.T) {
	mem := NewMemStore()
	wantErr := errors.New("forced failure")
	err := mem.RunTransaction(func(tx Transaction) error {
		if err := tx.SaveCollectionGroup(domain.CollectionGroup{ID: "cg-1", Name: "测试", SensitivityLevel: 3}); err != nil {
			return err
		}
		if err := tx.SaveShowcase(domain.Showcase{ID: "sc-1", CollectionGroupID: "cg-1"}); err != nil {
			return err
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("期望事务错误 %v，实际 %v", wantErr, err)
	}
	if len(mem.Snapshot().CollectionGroups) != 0 || len(mem.Snapshot().Showcases) != 0 {
		t.Fatalf("失败事务留下了部分写入: %+v", mem.Snapshot())
	}
}

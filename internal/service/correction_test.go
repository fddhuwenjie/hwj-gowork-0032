package service

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"showcase-inspection/internal/domain"
)

func TestPublishedSchemeVersionIsDeterministicAtSameTime(t *testing.T) {
	svc, _ := newTestService()
	values := domain.ThresholdValues{TempMin: 10, TempMax: 30, HumidityMin: 20, HumidityMax: 70, ConsecutiveExceedCount: 2}
	first, err := svc.CreateThresholdScheme("第一版", values)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreateThresholdScheme("第二版", values)
	if err != nil {
		t.Fatal(err)
	}
	first, err = svc.PublishThresholdScheme(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err = svc.PublishThresholdScheme(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Version != 1 || second.Version != 2 {
		t.Fatalf("发布版本不递增: first=%d second=%d", first.Version, second.Version)
	}

	group, err := svc.CreateCollectionGroup("纸本文物", 4)
	if err != nil {
		t.Fatal(err)
	}
	showcase, err := svc.CreateShowcase("A柜", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	sensor, err := svc.CreateSensor(showcase.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	window, err := svc.CreateReadingWindow(showcase.ID, sensor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if window.ThresholdSchemeID != second.ID {
		t.Fatalf("相同发布时间未选择最高版本: got=%s want=%s", window.ThresholdSchemeID, second.ID)
	}
}

func TestReadingBoundaryAndConcurrentAppendAreAtomic(t *testing.T) {
	svc, clk := newTestService()
	_, showcase, sensor, _ := setupBasicEntities(t, svc)
	window, err := svc.CreateReadingWindow(showcase.ID, sensor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AppendReading(window.ID, window.StartTime.Add(-time.Nanosecond), 20, 50); !errors.Is(err, ErrReadingBeforeWindow) {
		t.Fatalf("窗口开始前读数应失败，实际 %v", err)
	}
	if _, err := svc.AppendReading(window.ID, clk.t.Add(time.Second), 20, 50); !errors.Is(err, ErrReadingInFuture) {
		t.Fatalf("未来读数应失败，实际 %v", err)
	}

	readingTime := clk.t
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.AppendReading(window.ID, readingTime, 20, 50); err == nil {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("同一时间并发追加成功 %d 次，期望 1 次", successes.Load())
	}
	stored, err := svc.store.GetReadingWindow(window.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Readings) != 1 || stored.Status != domain.WindowOpen {
		t.Fatalf("并发失败破坏窗口状态: %+v", stored)
	}
}

func TestRiskWindowsJoinOneActiveDisposal(t *testing.T) {
	svc, clk := newTestService()
	group, err := svc.CreateCollectionGroup("丝织品", 5)
	if err != nil {
		t.Fatal(err)
	}
	showcase, err := svc.CreateShowcase("恒湿柜", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	firstSensor, err := svc.CreateSensor(showcase.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	secondSensor, err := svc.CreateSensor(showcase.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	scheme, err := svc.CreateThresholdScheme("快速告警", domain.ThresholdValues{TempMin: 15, TempMax: 30, HumidityMin: 30, HumidityMax: 70, ConsecutiveExceedCount: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishThresholdScheme(scheme.ID); err != nil {
		t.Fatal(err)
	}
	firstWindow, err := svc.CreateReadingWindow(showcase.ID, firstSensor.ID)
	if err != nil {
		t.Fatal(err)
	}
	secondWindow, err := svc.CreateReadingWindow(showcase.ID, secondSensor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AppendReading(firstWindow.ID, clk.t, 35, 80); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AppendReading(secondWindow.ID, clk.t, 36, 82); err != nil {
		t.Fatal(err)
	}
	records, err := svc.store.ListDisposalRecords()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || len(records[0].WindowIDs) != 2 {
		t.Fatalf("风险窗口未归入同一活动处置: %+v", records)
	}
	for _, id := range []string{firstWindow.ID, secondWindow.ID} {
		stored, err := svc.store.GetReadingWindow(id)
		if err != nil {
			t.Fatal(err)
		}
		if stored.Status != domain.WindowClosed || stored.EndTime == nil {
			t.Fatalf("风险窗口未原子关闭: %+v", stored)
		}
	}
	risk, err := svc.GetRiskShowcases()
	if err != nil {
		t.Fatal(err)
	}
	if len(risk) != 1 || len(risk[0].WindowIDs) != 2 || risk[0].WindowIDs[0] > risk[0].WindowIDs[1] {
		t.Fatalf("风险查询不完整或排序不稳定: %+v", risk)
	}
}

func TestConcurrentDisposalTransitionOnlySucceedsOnce(t *testing.T) {
	svc, clk := newTestService()
	_, showcase, sensor, _ := setupBasicEntities(t, svc)
	window, err := svc.CreateReadingWindow(showcase.ID, sensor.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		clk.t = clk.t.Add(time.Minute)
		if _, err := svc.AppendReading(window.ID, clk.t, 35, 80); err != nil {
			t.Fatal(err)
		}
	}
	records, err := svc.store.ListDisposalRecords()
	if err != nil || len(records) != 1 {
		t.Fatalf("处置记录准备失败: records=%+v err=%v", records, err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.StartDisposal(records[0].ID); err == nil {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("并发开始处置成功 %d 次，期望 1 次", successes.Load())
	}
}

func TestEmptyRiskQueryReturnsNonNilSlice(t *testing.T) {
	svc, _ := newTestService()
	result, err := svc.GetRiskShowcases()
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || len(result) != 0 {
		t.Fatalf("空风险查询应返回空切片，实际 %#v", result)
	}
}

// TestRepublishOldSchemeKeepsCurrentPublished guards against a regression where
// republishing an already-published (or deprecated) scheme deprecated the
// current published scheme before the draft-state check failed, leaving no
// published scheme for subsequent reading windows.
func TestRepublishOldSchemeKeepsCurrentPublished(t *testing.T) {
	svc, _ := newTestService()

	// Publish the regular scheme first, then the revised scheme.
	regular, err := svc.CreateThresholdScheme("常规方案", domain.ThresholdValues{
		TempMin: 15, TempMax: 30, HumidityMin: 30, HumidityMax: 70, ConsecutiveExceedCount: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishThresholdScheme(regular.ID); err != nil {
		t.Fatal(err)
	}
	revised, err := svc.CreateThresholdScheme("修订方案", domain.ThresholdValues{
		TempMin: 16, TempMax: 28, HumidityMin: 35, HumidityMax: 65, ConsecutiveExceedCount: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishThresholdScheme(revised.ID); err != nil {
		t.Fatal(err)
	}

	// Misoperation: republish the regular scheme. It is no longer a draft, so
	// the request must fail with a status conflict and must not touch the
	// current revised scheme.
	if _, err := svc.PublishThresholdScheme(regular.ID); !errors.Is(err, ErrSchemeNotDraft) {
		t.Fatalf("重复发布旧方案应返回状态冲突，实际 err=%v", err)
	}
	got, err := svc.store.GetThresholdScheme(revised.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.SchemePublished {
		t.Fatalf("修订方案应仍为已发布，实际状态 %s", got.Status)
	}

	// A new reading window must still be creatable and bound to the revised
	// scheme with its threshold snapshot.
	group, err := svc.CreateCollectionGroup("纸本文物", 4)
	if err != nil {
		t.Fatal(err)
	}
	showcase, err := svc.CreateShowcase("A柜", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	sensor, err := svc.CreateSensor(showcase.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	window, err := svc.CreateReadingWindow(showcase.ID, sensor.ID)
	if err != nil {
		t.Fatalf("重复发布失败后仍应能创建窗口，实际 err=%v", err)
	}
	if window.ThresholdSchemeID != revised.ID {
		t.Fatalf("新窗口应绑定当前修订方案 %s，实际 %s", revised.ID, window.ThresholdSchemeID)
	}
	if window.Threshold != revised.Values {
		t.Fatalf("新窗口阈值快照应取自修订方案，实际 %+v", window.Threshold)
	}
}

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

func TestCrossShowcaseDisposalsStayIndependent(t *testing.T) {
	svc, clk := newTestService()

	// 两个展柜分属不同藏品组：书画柜与青铜器柜
	paintingGroup, err := svc.CreateCollectionGroup("书画组", 4)
	if err != nil {
		t.Fatal(err)
	}
	paintingShowcase, err := svc.CreateShowcase("书画柜", paintingGroup.ID)
	if err != nil {
		t.Fatal(err)
	}
	paintingSensor, err := svc.CreateSensor(paintingShowcase.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	bronzeGroup, err := svc.CreateCollectionGroup("青铜器组", 3)
	if err != nil {
		t.Fatal(err)
	}
	bronzeShowcase, err := svc.CreateShowcase("青铜器柜", bronzeGroup.ID)
	if err != nil {
		t.Fatal(err)
	}
	bronzeSensor, err := svc.CreateSensor(bronzeShowcase.ID, "")
	if err != nil {
		t.Fatal(err)
	}

	// 单次超限即告警的方案
	scheme, err := svc.CreateThresholdScheme("快速告警", domain.ThresholdValues{TempMin: 15, TempMax: 30, HumidityMin: 30, HumidityMax: 70, ConsecutiveExceedCount: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishThresholdScheme(scheme.ID); err != nil {
		t.Fatal(err)
	}

	// 书画柜先告警，处置推进到 in_progress
	paintingWindow, err := svc.CreateReadingWindow(paintingShowcase.ID, paintingSensor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AppendReading(paintingWindow.ID, clk.t, 35, 80); err != nil {
		t.Fatal(err)
	}
	paintingDisposal := onlyDisposalFor(t, svc, paintingShowcase.ID)
	if paintingDisposal.Status != domain.DisposalPending {
		t.Fatalf("书画柜处置状态期望 pending，实际 %s", paintingDisposal.Status)
	}
	if _, err := svc.StartDisposal(paintingDisposal.ID); err != nil {
		t.Fatalf("推进书画柜处置失败: %v", err)
	}

	// 青铜器柜随后连续超限告警
	bronzeWindow, err := svc.CreateReadingWindow(bronzeShowcase.ID, bronzeSensor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AppendReading(bronzeWindow.ID, clk.t, 40, 90); err != nil {
		t.Fatal(err)
	}

	// 两个展柜应各自维护独立的处置，互不串联
	allRecords, err := svc.store.ListDisposalRecords()
	if err != nil {
		t.Fatal(err)
	}
	if len(allRecords) != 2 {
		t.Fatalf("期望2条处置记录（每柜各一），实际 %d 条: %+v", len(allRecords), allRecords)
	}
	bronzeDisposal := domain.DisposalRecord{}
	for _, record := range allRecords {
		switch record.ShowcaseID {
		case paintingShowcase.ID:
			if len(record.WindowIDs) != 1 || record.WindowIDs[0] != paintingWindow.ID {
				t.Fatalf("书画柜处置混入其它展柜窗口: %+v", record.WindowIDs)
			}
		case bronzeShowcase.ID:
			bronzeDisposal = record
			if len(record.WindowIDs) != 1 || record.WindowIDs[0] != bronzeWindow.ID {
				t.Fatalf("青铜器柜处置窗口归属错误: %+v", record.WindowIDs)
			}
		default:
			t.Fatalf("处置记录归属未知展柜: %s", record.ShowcaseID)
		}
	}
	if bronzeDisposal.ID == "" {
		t.Fatal("青铜器柜未创建独立处置记录")
	}

	// 风险查询应能独立返回两个展柜，各自只含本柜窗口
	risk, err := svc.GetRiskShowcases()
	if err != nil {
		t.Fatal(err)
	}
	if len(risk) != 2 {
		t.Fatalf("期望风险查询返回2个展柜，实际 %d 个: %+v", len(risk), risk)
	}
	seen := map[string]bool{}
	for _, info := range risk {
		seen[info.ShowcaseID] = true
		switch info.ShowcaseID {
		case paintingShowcase.ID:
			if len(info.WindowIDs) != 1 || info.WindowIDs[0] != paintingWindow.ID {
				t.Fatalf("书画柜风险查询窗口归属错误: %+v", info.WindowIDs)
			}
		case bronzeShowcase.ID:
			if len(info.WindowIDs) != 1 || info.WindowIDs[0] != bronzeWindow.ID {
				t.Fatalf("青铜器柜风险查询窗口归属错误: %+v", info.WindowIDs)
			}
		}
	}
	if !seen[paintingShowcase.ID] || !seen[bronzeShowcase.ID] {
		t.Fatalf("风险查询缺少展柜: %+v", seen)
	}
}

func onlyDisposalFor(t *testing.T, svc *Service, showcaseID string) domain.DisposalRecord {
	t.Helper()
	records, err := svc.store.ListDisposalRecords()
	if err != nil {
		t.Fatal(err)
	}
	var matched []domain.DisposalRecord
	for _, record := range records {
		if record.ShowcaseID == showcaseID {
			matched = append(matched, record)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("展柜 %s 期望1条处置记录，实际 %d 条: %+v", showcaseID, len(matched), matched)
	}
	return matched[0]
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

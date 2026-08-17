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

// 旧窗口必须始终按创建时绑定的阈值快照判断，后续发布的更严格方案不得串用到既有窗口。
func TestOldWindowKeepsCreationThresholdAfterStricterPublish(t *testing.T) {
	svc, clk := newTestService()
	_, sc, sensor, scheme := setupBasicEntities(t, svc)
	// 常规方案：温度上限 30、连续超限 3

	// 旧窗口在常规方案下创建，绑定其阈值快照。
	oldWindow, err := svc.CreateReadingWindow(sc.ID, sensor.ID)
	if err != nil {
		t.Fatalf("创建旧窗口失败: %v", err)
	}
	if oldWindow.ThresholdSchemeID != scheme.ID {
		t.Fatalf("旧窗口应绑定常规方案 %s，实际 %s", scheme.ID, oldWindow.ThresholdSchemeID)
	}

	// 随后发布更严格的新方案：阈值更低且连续超限次数更少。
	stricter, err := svc.CreateThresholdScheme("更严格方案", domain.ThresholdValues{
		TempMin: 16, TempMax: 28, HumidityMin: 35, HumidityMax: 65, ConsecutiveExceedCount: 2,
	})
	if err != nil {
		t.Fatalf("创建更严格方案失败: %v", err)
	}
	if _, err := svc.PublishThresholdScheme(stricter.ID); err != nil {
		t.Fatalf("发布更严格方案失败: %v", err)
	}

	// 追加两条“仍符合原方案”的读数：29°C 落在常规方案 30°C 上限之内，不算超限；
	// 但若误用新方案阈值，29°C 超过 28°C 且连续两次即可触发关闭。
	for i := 0; i < 2; i++ {
		clk.t = clk.t.Add(time.Minute)
		oldWindow, err = svc.AppendReading(oldWindow.ID, clk.t, 29, 50)
		if err != nil {
			t.Fatalf("追加符合原方案的读数失败: %v", err)
		}
	}

	// 旧窗口应保持打开：按创建时绑定的常规方案阈值判断，未被提前关闭。
	if oldWindow.Status != domain.WindowOpen {
		t.Fatalf("旧窗口应保持打开，却被提前关闭，状态 %s", oldWindow.Status)
	}
	stored, err := svc.store.GetReadingWindow(oldWindow.ID)
	if err != nil {
		t.Fatalf("读取旧窗口失败: %v", err)
	}
	if stored.Status != domain.WindowOpen {
		t.Fatalf("旧窗口持久状态应为 open，实际 %s", stored.Status)
	}
	if stored.Threshold.TempMax != 30 || stored.Threshold.ConsecutiveExceedCount != 3 {
		t.Fatalf("旧窗口阈值快照被篡改: %+v", stored.Threshold)
	}

	// 旧窗口不应进入当前风险列表。
	risk, err := svc.GetRiskShowcases()
	if err != nil {
		t.Fatalf("查询风险失败: %v", err)
	}
	if len(risk) != 0 {
		t.Fatalf("旧窗口不应出现在风险列表中，实际 %+v", risk)
	}

	// 新窗口绑定更严格方案：同样的两条读数应触发关闭，确认新方案窗口按新阈值判断，
	// 且与旧窗口互不串用——风险列表只含新窗口，旧窗口不被卷入。
	newWindow, err := svc.CreateReadingWindow(sc.ID, sensor.ID)
	if err != nil {
		t.Fatalf("创建新窗口失败: %v", err)
	}
	if newWindow.ThresholdSchemeID != stricter.ID {
		t.Fatalf("新窗口应绑定更严格方案 %s，实际 %s", stricter.ID, newWindow.ThresholdSchemeID)
	}
	for i := 0; i < 2; i++ {
		clk.t = clk.t.Add(time.Minute)
		newWindow, err = svc.AppendReading(newWindow.ID, clk.t, 29, 50)
		if err != nil {
			t.Fatalf("追加新窗口读数失败: %v", err)
		}
	}
	if newWindow.Status != domain.WindowClosed {
		t.Fatalf("新窗口应按更严格方案关闭，状态 %s", newWindow.Status)
	}
	risk, err = svc.GetRiskShowcases()
	if err != nil {
		t.Fatalf("再次查询风险失败: %v", err)
	}
	if len(risk) != 1 || len(risk[0].WindowIDs) != 1 || risk[0].WindowIDs[0] != newWindow.ID {
		t.Fatalf("风险列表应只含新窗口 %s，实际 %+v", newWindow.ID, risk)
	}
}

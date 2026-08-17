package service

import (
	"errors"
	"testing"
	"time"

	"showcase-inspection/internal/domain"
	"showcase-inspection/internal/store"
)

type mockClock struct {
	t time.Time
}

func (m *mockClock) Now() time.Time { return m.t }

func newTestService() (*Service, *mockClock) {
	memStore := store.NewMemStore()
	clk := &mockClock{t: time.Date(2025, 1, 1, 9, 0, 0, 0, time.UTC)}
	svc := NewService(memStore, clk)
	return svc, clk
}

func setupBasicEntities(t *testing.T, svc *Service) (cg domain.CollectionGroup, sc domain.Showcase, sensor domain.Sensor, scheme domain.ThresholdScheme) {
	t.Helper()
	var err error
	cg, err = svc.CreateCollectionGroup("书画组", 3)
	if err != nil {
		t.Fatalf("创建藏品组失败: %v", err)
	}
	sc, err = svc.CreateShowcase("书画1号柜", cg.ID)
	if err != nil {
		t.Fatalf("创建展柜失败: %v", err)
	}
	sensor, err = svc.CreateSensor(sc.ID, "temp_humidity")
	if err != nil {
		t.Fatalf("创建传感器失败: %v", err)
	}
	scheme, err = svc.CreateThresholdScheme("标准方案", domain.ThresholdValues{
		TempMax:                30,
		TempMin:                15,
		HumidityMax:            70,
		HumidityMin:            30,
		ConsecutiveExceedCount: 3,
	})
	if err != nil {
		t.Fatalf("创建阈值方案失败: %v", err)
	}
	_, err = svc.PublishThresholdScheme(scheme.ID)
	if err != nil {
		t.Fatalf("发布阈值方案失败: %v", err)
	}
	return
}

func TestContinuousBusinessChainAndRiskDisposal(t *testing.T) {
	svc, clk := newTestService()
	_, sc, sensor, _ := setupBasicEntities(t, svc)

	// 创建窗口
	rw, err := svc.CreateReadingWindow(sc.ID, sensor.ID)
	if err != nil {
		t.Fatalf("创建窗口失败: %v", err)
	}

	// 追加两条正常读数
	clk.t = clk.t.Add(time.Minute)
	_, err = svc.AppendReading(rw.ID, clk.t, 20, 40)
	if err != nil {
		t.Fatalf("追加正常读数1失败: %v", err)
	}
	clk.t = clk.t.Add(time.Minute)
	_, err = svc.AppendReading(rw.ID, clk.t, 21, 41)
	if err != nil {
		t.Fatalf("追加正常读数2失败: %v", err)
	}

	// 追加三条连续超限读数
	for i := 0; i < 3; i++ {
		clk.t = clk.t.Add(time.Minute)
		rw, err = svc.AppendReading(rw.ID, clk.t, 35, 80)
		if err != nil {
			t.Fatalf("追加超限读数%d失败: %v", i+1, err)
		}
	}

	// 窗口应被自动关闭
	if rw.Status != domain.WindowClosed {
		t.Fatalf("期望窗口关闭，实际状态: %s", rw.Status)
	}

	// 应有一条 pending 处置记录
	disposals, err := svc.store.ListDisposalRecords()
	if err != nil {
		t.Fatal(err)
	}
	if len(disposals) != 1 {
		t.Fatalf("期望1条处置记录，实际 %d 条", len(disposals))
	}
	dr := disposals[0]
	if dr.Status != domain.DisposalPending {
		t.Fatalf("期望状态 pending，实际 %s", dr.Status)
	}

	// 开始处置
	dr, err = svc.StartDisposal(dr.ID)
	if err != nil {
		t.Fatalf("开始处置失败: %v", err)
	}
	if dr.Status != domain.DisposalInProgress {
		t.Fatalf("期望状态 in_progress，实际 %s", dr.Status)
	}

	// 关闭处置
	dr, err = svc.CloseDisposal(dr.ID)
	if err != nil {
		t.Fatalf("关闭处置失败: %v", err)
	}
	if dr.Status != domain.DisposalClosed {
		t.Fatalf("期望状态 closed，实际 %s", dr.Status)
	}

	// 查询当前风险展柜应为空
	riskList, err := svc.GetRiskShowcases()
	if err != nil {
		t.Fatal(err)
	}
	if len(riskList) != 0 {
		t.Fatalf("期望无风险展柜，实际 %d 个", len(riskList))
	}
}

func TestFailureDoesNotChangeState(t *testing.T) {
	svc, clk := newTestService()
	_, sc, sensor, _ := setupBasicEntities(t, svc)

	rw, err := svc.CreateReadingWindow(sc.ID, sensor.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 尝试追加逆序时间读数
	clk.t = clk.t.Add(time.Minute)
	_, err = svc.AppendReading(rw.ID, clk.t, 20, 40)
	if err != nil {
		t.Fatal(err)
	}
	// 时间倒退
	_, err = svc.AppendReading(rw.ID, clk.t.Add(-time.Minute), 21, 41)
	if err == nil {
		t.Fatal("期望时间倒退报错，但没有")
	}
	if !errors.Is(err, ErrReadingTimeNotIncrease) {
		t.Fatalf("期望 ErrReadingTimeNotIncrease，实际 %v", err)
	}

	// 窗口应仍然只有一条读数，状态 open
	updatedRW, _ := svc.store.GetReadingWindow(rw.ID)
	if len(updatedRW.Readings) != 1 {
		t.Fatalf("期望1条读数，实际 %d", len(updatedRW.Readings))
	}
	if updatedRW.Status != domain.WindowOpen {
		t.Fatalf("期望窗口 open，实际 %s", updatedRW.Status)
	}
}

func TestCompositeConstraints(t *testing.T) {
	svc, _ := newTestService()
	_, sc, _, _ := setupBasicEntities(t, svc)

	// 创建另一个展柜和传感器
	cg2, err := svc.CreateCollectionGroup("陶瓷组", 2)
	if err != nil {
		t.Fatal(err)
	}
	sc2, err := svc.CreateShowcase("陶瓷1号柜", cg2.ID)
	if err != nil {
		t.Fatal(err)
	}
	sensor2, err := svc.CreateSensor(sc2.ID, "temp_humidity")
	if err != nil {
		t.Fatal(err)
	}

	// 用展柜1的ID和传感器2创建窗口应失败
	_, err = svc.CreateReadingWindow(sc.ID, sensor2.ID)
	if err == nil {
		t.Fatal("期望传感器不属于展柜报错，但没有")
	}
	if !errors.Is(err, ErrSensorNotBelong) {
		t.Fatalf("期望 ErrSensorNotBelong，实际 %v", err)
	}
}

func TestSchemeVersionIsolation(t *testing.T) {
	svc, _ := newTestService()
	_, sc, sensor, scheme := setupBasicEntities(t, svc)

	// 方案已发布，尝试修改不可行（无修改方法，但可验证新窗口使用该方案）
	rw1, err := svc.CreateReadingWindow(sc.ID, sensor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rw1.ThresholdSchemeID != scheme.ID {
		t.Fatalf("期望窗口使用方案 %s，实际 %s", scheme.ID, rw1.ThresholdSchemeID)
	}

	// 创建新方案并发布
	scheme2, err := svc.CreateThresholdScheme("更严格方案", domain.ThresholdValues{
		TempMax:                28,
		TempMin:                16,
		HumidityMax:            65,
		HumidityMin:            35,
		ConsecutiveExceedCount: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.PublishThresholdScheme(scheme2.ID)
	if err != nil {
		t.Fatal(err)
	}

	rw2, err := svc.CreateReadingWindow(sc.ID, sensor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rw2.ThresholdSchemeID != scheme2.ID {
		t.Fatalf("期望新窗口使用方案 %s，实际 %s", scheme2.ID, rw2.ThresholdSchemeID)
	}
	if rw2.Threshold.TempMax != 28 || rw2.Threshold.ConsecutiveExceedCount != 2 {
		t.Fatalf("新窗口阈值快照不正确: %+v", rw2.Threshold)
	}

	// 旧窗口不受影响
	if rw1.Threshold.TempMax != 30 || rw1.Threshold.ConsecutiveExceedCount != 3 {
		t.Fatalf("旧窗口阈值快照被修改: %+v", rw1.Threshold)
	}
}

func TestRiskLevelCalculationBasedOnSensitivityAmplitudeDuration(t *testing.T) {
	svc, clk := newTestService()
	// 低敏感度组
	cgLow, _ := svc.CreateCollectionGroup("低敏感", 1)
	scLow, _ := svc.CreateShowcase("低敏感柜", cgLow.ID)
	sensorLow, _ := svc.CreateSensor(scLow.ID, "temp_humidity")
	schemeLow, _ := svc.CreateThresholdScheme("低方案", domain.ThresholdValues{
		TempMax: 30, TempMin: 15, HumidityMax: 70, HumidityMin: 30, ConsecutiveExceedCount: 2,
	})
	svc.PublishThresholdScheme(schemeLow.ID)
	rwLow, _ := svc.CreateReadingWindow(scLow.ID, sensorLow.ID)

	// 高敏感度组
	cgHigh, _ := svc.CreateCollectionGroup("高敏感", 5)
	scHigh, _ := svc.CreateShowcase("高敏感柜", cgHigh.ID)
	sensorHigh, _ := svc.CreateSensor(scHigh.ID, "temp_humidity")
	schemeHigh, _ := svc.CreateThresholdScheme("高方案", domain.ThresholdValues{
		TempMax: 30, TempMin: 15, HumidityMax: 70, HumidityMin: 30, ConsecutiveExceedCount: 2,
	})
	svc.PublishThresholdScheme(schemeHigh.ID)
	rwHigh, _ := svc.CreateReadingWindow(scHigh.ID, sensorHigh.ID)

	// 同样幅度和持续时间
	for i := 0; i < 2; i++ {
		clk.t = clk.t.Add(time.Minute)
		svc.AppendReading(rwLow.ID, clk.t, 35, 80)
		svc.AppendReading(rwHigh.ID, clk.t, 35, 80)
	}

	riskList, err := svc.GetRiskShowcases()
	if err != nil {
		t.Fatal(err)
	}
	if len(riskList) != 2 {
		t.Fatalf("期望2个风险展柜，实际 %d", len(riskList))
	}
	// 高敏感度展柜风险等级不应低于低敏感度
	var lowRisk, highRisk domain.RiskLevel
	for _, info := range riskList {
		if info.ShowcaseID == scLow.ID {
			lowRisk = info.RiskLevel
		}
		if info.ShowcaseID == scHigh.ID {
			highRisk = info.RiskLevel
		}
	}
	if highRisk == domain.RiskLevelNone || lowRisk == domain.RiskLevelNone {
		t.Fatal("风险等级计算失败")
	}
	if rankLess(highRisk, lowRisk) {
		t.Fatalf("高敏感度展柜风险等级 %s 不应低于低敏感度 %s", highRisk, lowRisk)
	}
}

func rankLess(a, b domain.RiskLevel) bool {
	order := map[domain.RiskLevel]int{
		domain.RiskLevelLow:    1,
		domain.RiskLevelMedium: 2,
		domain.RiskLevelHigh:   3,
	}
	return order[a] < order[b]
}

func TestReadingTimeMustIncreaseAndWindowClosedReject(t *testing.T) {
	svc, clk := newTestService()
	_, sc, sensor, _ := setupBasicEntities(t, svc)
	rw, _ := svc.CreateReadingWindow(sc.ID, sensor.ID)

	clk.t = clk.t.Add(time.Minute)
	svc.AppendReading(rw.ID, clk.t, 20, 40)

	// 时间相等应该失败
	_, err := svc.AppendReading(rw.ID, clk.t, 21, 41)
	if err == nil {
		t.Fatal("期望时间相等报错")
	}
	if !errors.Is(err, ErrReadingTimeNotIncrease) {
		t.Fatalf("期望 ErrReadingTimeNotIncrease，实际 %v", err)
	}

	// 关闭窗口后追加读数失败
	// 模拟通过产生风险关闭：连续3次超限
	clk.t = clk.t.Add(time.Minute)
	svc.AppendReading(rw.ID, clk.t, 35, 80)
	clk.t = clk.t.Add(time.Minute)
	svc.AppendReading(rw.ID, clk.t, 35, 80)
	clk.t = clk.t.Add(time.Minute)
	rw, _ = svc.AppendReading(rw.ID, clk.t, 35, 80) // 此时窗口应关闭

	if rw.Status != domain.WindowClosed {
		t.Fatalf("期望窗口关闭，实际 %s", rw.Status)
	}
	clk.t = clk.t.Add(time.Minute)
	_, err = svc.AppendReading(rw.ID, clk.t, 20, 40)
	if err == nil {
		t.Fatal("期望窗口已关闭报错，但没有")
	}
	if !errors.Is(err, ErrWindowNotOpen) {
		t.Fatalf("期望 ErrWindowNotOpen，实际 %v", err)
	}
}

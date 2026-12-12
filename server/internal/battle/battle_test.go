package battle

import (
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"testing"

	"sa/server/internal/data"
)

func rnd(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, 7)) }

func player(slot int) *Fighter {
	// 建角 8/6/4/2 点：HP 44、攻 7、防 5、速 2
	d := Derive(800, 600, 400, 200)
	return &Fighter{Slot: slot, Name: "p", Level: 1, HP: d.HP, MaxHP: d.HP, MP: 100, MaxMP: 100,
		Atk: d.Atk, Def: d.Def, Quick: d.Quick, Attr: [4]int{50, 50, 0, 0}, Luck: 1, Player: true,
		Base: [4]float64{800, 600, 400, 200}}
}

func TestDerive(t *testing.T) {
	d := Derive(800, 600, 400, 200)
	if d.HP != 44 || d.Atk != 7 || d.Def != 5 || d.Quick != 2 {
		t.Fatalf("换算不对：%+v", d)
	}
}

func TestAttrAdjust(t *testing.T) {
	none := [4]int{}
	// 无属性打无属性：AJ_SAME，伤害不变
	if got := attrAdjust(none, none, 100); got != 100 {
		t.Fatalf("无打无应为 100，得 %d", got)
	}
	// 纯火打纯风：1.5 倍；纯火打纯水：0.6 倍
	fire, wind, water := [4]int{0, 0, 100, 0}, [4]int{0, 0, 0, 100}, [4]int{0, 100, 0, 0}
	if got := attrAdjust(fire, wind, 100); got != 150 {
		t.Fatalf("火打风应为 150，得 %d", got)
	}
	if got := attrAdjust(fire, water, 100); got != 60 {
		t.Fatalf("火打水应为 60，得 %d", got)
	}
}

func TestGuardReducesDamage(t *testing.T) {
	b := New(rnd(1))
	a := &Fighter{Slot: 10, Level: 5, HP: 100, MaxHP: 100, Atk: 60, Def: 10, Quick: 10}
	d := player(0)
	d.HP, d.MaxHP = 1000, 1000
	d.guard = true
	sum := 0
	for i := 0; i < 200; i++ {
		e, _ := b.attackOnce(a, d, attackOpts{}, false)
		if e.Result == Dodge {
			t.Fatal("防御中不应闪避")
		}
		sum += e.Damage
	}
	b2 := New(rnd(1))
	d.guard, d.HP = false, 100000
	sum2 := 0
	for i := 0; i < 200; i++ {
		e, _ := b2.attackOnce(a, d, attackOpts{}, false)
		sum2 += e.Damage
	}
	if sum*2 > sum2 {
		t.Fatalf("防御后伤害应明显减少：防御 %d，不防御 %d", sum, sum2)
	}
}

func TestTurnAndOutcome(t *testing.T) {
	b := New(rnd(3))
	p := player(0)
	p.Atk = 200 // 一击必杀
	b.Add(p)
	e := &Fighter{Slot: EnemySlot(0), Name: "e", Level: 1, HP: 5, MaxHP: 5, Atk: 1, Def: 1, Quick: 1, Tactics: "at:1;1;1"}
	b.Add(e)
	var ev []Event
	for i := 0; i < 10; i++ {
		ev = b.Resolve(map[int]Command{0: {Kind: Attack, Target: e.Slot}})
		if over, _ := b.Over(); over {
			break
		}
	}
	over, win := b.Over()
	if !over || win != 0 {
		t.Fatalf("应打赢：%v %d %+v", over, win, ev)
	}
}

func TestEscapeAndTimeout(t *testing.T) {
	b := New(rnd(5))
	p := player(0)
	p.Luck = 5 // 运气 5：95% 逃跑
	b.Add(p)
	b.Add(&Fighter{Slot: EnemySlot(0), Level: 1, HP: 50, MaxHP: 50, Atk: 1, Def: 1, Quick: 1, Tactics: "gu:1"})
	ok := false
	for i := 0; i < 5 && !ok; i++ {
		for _, e := range b.Resolve(map[int]Command{0: {Kind: Escape}}) {
			if e.Actor == 0 && e.Kind == Escape && e.OK {
				ok = true
			}
		}
	}
	if !ok || !p.Escaped {
		t.Fatal("运气 5 应能逃掉")
	}
	if over, win := b.Over(); !over || win != 1 {
		t.Fatal("玩家逃掉后战斗结束（己方没赢）")
	}
	// 没给指令的玩家当作 None
	b2 := New(rnd(6))
	b2.Add(player(0))
	b2.Add(&Fighter{Slot: EnemySlot(0), Level: 1, HP: 50, MaxHP: 50, Tactics: "gu:1"})
	if ev := b2.Resolve(nil); len(ev) == 0 || ev[0].Kind != None && ev[1].Kind != None {
		t.Fatalf("超时应为 None：%+v", ev)
	}
}

func TestEnemyAITargetsPlayer(t *testing.T) {
	b := New(rnd(9))
	b.Add(player(0))
	e := &Fighter{Slot: EnemySlot(0), Tactics: "at:1;2;3|gu:0|es:0", HP: 1}
	b.Add(e)
	for i := 0; i < 20; i++ {
		if c := b.enemyAI(e); c.Kind != Attack || c.Target != 0 {
			t.Fatalf("应攻击玩家：%+v", c)
		}
	}
}

func TestKillExp(t *testing.T) {
	if KillExp(30, 10, 8) != 30 || KillExp(30, 20, 5) != 30*5/15 || KillExp(30, 40, 5) != 1 {
		t.Fatal("经验递减不符合原版")
	}
}

func TestPickEnemiesFromRealData(t *testing.T) {
	const dir = "../../../gamedata"
	if _, err := os.Stat(dir); err != nil {
		t.Skip("没有原版数据")
	}
	bd, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(bd.Areas) < 1000 || len(bd.Groups) < 600 || len(bd.Enemies) < 2000 || len(bd.Temps) < 1000 {
		t.Fatalf("数据数量不对：区域 %d 队伍 %d 敌人 %d 模板 %d", len(bd.Areas), len(bd.Groups), len(bd.Enemies), len(bd.Temps))
	}
	if bd.NextLevelExp(1) != 2 || bd.NextLevelExp(2) != 6 || bd.NextLevelExp(0) != 0 {
		t.Fatalf("exp.txt：1 级升 2 级应需 2（第 2 行）、2 升 3 要 6，得 %d", bd.NextLevelExp(1))
	}
	r := rnd(11)
	tried := 0
	for i := range bd.Areas {
		a := &bd.Areas[i]
		if a.ZOrder <= 0 {
			continue
		}
		specs := PickEnemies(bd, a, r, nil)
		if len(specs) == 0 {
			continue
		}
		tried++
		if len(specs) > a.EnemyMax {
			t.Fatalf("区域 %d 出了 %d 只，超过上限 %d", a.Index, len(specs), a.EnemyMax)
		}
		for j, s := range specs {
			if j >= 5 && s.Temp.Size == 1 {
				t.Fatalf("区域 %d：大型敌人排在第 %d 只（应只站前排）", a.Index, j+1)
			}
			f := NewEnemy(s, EnemySlot(j), bd.Skills, r)
			if f.HP <= 0 || f.Sprite < 100000 || f.Level < s.Enemy.LvMin || f.Level > s.Enemy.LvMax || f.Exp < 0 {
				t.Fatalf("敌人数据不对：%+v", f)
			}
		}
	}
	if tried < 500 {
		t.Fatalf("能出敌人的区域太少：%d", tried)
	}
	// 萨姆吉尔村外（floor 100）应该有遇敌区域，敌人是乌力一类的低级怪
	if a := bd.AreaAt(100, 650, 450); a == nil {
		t.Fatal("floor 100 (650,450) 应在遇敌区域内")
	}

	// 驗證薩姆吉爾村外圍（區域 21、22、23）抽樣敵人等級。
	// 透過多次抽樣確保所有抽出之敵人等級上限皆不超過 10 級，防止新手村周邊混入高等怪。
	for _, areaIdx := range []int{21, 22, 23} {
		var targetArea *data.EncountArea
		for i := range bd.Areas {
			if bd.Areas[i].Index == areaIdx {
				targetArea = &bd.Areas[i]
				break
			}
		}
		if targetArea == nil {
			t.Fatalf("未找到區域 %d", areaIdx)
		}
		for sample := 0; sample < 100; sample++ {
			specs := PickEnemies(bd, targetArea, r, nil)
			for _, s := range specs {
				if s.Enemy.LvMax > 10 {
					t.Fatalf("薩村外圍區域 %d 出現高等怪（ID: %d, LvMax: %d > 10）",
						areaIdx, s.Enemy.ID, s.Enemy.LvMax)
				}
			}
		}
	}
}

// 击飞（BATTLE_DamageSub 的 IsUltimate）：一下 ≥ 最大 HP × 1.2 + 20 直接击飞（2）、累计到了也击飞（1）、雷尔不会。
func TestUltimate(t *testing.T) {
	b := New(rnd(2))
	a := &Fighter{Slot: 10, Level: 50, HP: 1000, MaxHP: 1000, Atk: 100000, Quick: 10}
	d := player(0)
	d.HP, d.MaxHP = 500, 500
	e, _ := b.attackOnce(a, d, attackOpts{}, false)
	if e.Fly != 2 || !e.Dead || !d.Flown || d.HP != 0 {
		t.Fatalf("一下超过 1.2 倍最大 HP 应直接击飞：%+v flown=%v", e, d.Flown)
	}
	a.Atk = 150
	d = player(0)
	d.HP, d.MaxHP, d.Def = 100000, 1000, 0
	fly := 0
	for i := 0; i < 60 && fly == 0; i++ {
		e, _ := b.attackOnce(a, d, attackOpts{}, false)
		fly = e.Fly
	}
	if fly != 1 || !d.Flown || d.HP != 0 {
		t.Fatalf("累计伤害到了应击飞（1）：fly=%d flown=%v hp=%d ultimate=%d", fly, d.Flown, d.HP, d.ultimate)
	}
	ler := player(0)
	ler.Sprite, ler.HP, ler.MaxHP = 101813, 500, 500
	a.Atk = 100000
	if e, _ := b.attackOnce(a, ler, attackOpts{}, false); e.Fly != 0 || ler.Flown {
		t.Fatalf("雷尔不该被击飞：%+v", e)
	}
}

// rules.enemyGuardRate：敌人选防御的权重乘上倍率；NoEnemyGuard 完全不防御。
func TestEnemyGuardScale(t *testing.T) {
	count := func(scale float64, none bool) int {
		b := New(rnd(9))
		b.GuardScale, b.NoEnemyGuard = scale, none
		f := &Fighter{Slot: EnemySlot(0), Tactics: "at:10;1;1,gu:10"}
		b.Add(player(0))
		n := 0
		for i := 0; i < 2000; i++ {
			if b.enemyAI(f).Kind == Guard {
				n++
			}
		}
		return n
	}
	full, half, none := count(1, false), count(0.5, false), count(0, true)
	if none != 0 || half*10 > full*8 || half*10 < full*4 {
		t.Fatalf("防御次数：原版 %d、0.5 倍 %d、不防御 %d", full, half, none)
	}
}

// 队伍的出现道具 / 不出现道具（ENEMY_getEnemy 的 GROUP_APPEARBYITEMID / NOTAPPEARBYITEMID）：
// 宝珠地（队伍 711）要带结晶石 2764 才出现；逃走鲁尼帖斯（605）带着雅哈奴的日记 2698 就不出现。
func TestPickEnemiesByItem(t *testing.T) {
	const dir = "../../../gamedata"
	if _, err := os.Stat(dir); err != nil {
		t.Skip("没有原版数据")
	}
	bd, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	appear, hide := bd.Groups[711], bd.Groups[605]
	if appear == nil || appear.AppearItem != 2764 || hide == nil || hide.HideItem != 2698 {
		t.Fatalf("队伍数据不对：%+v %+v", appear, hide)
	}
	r := rnd(5)
	area := func(g int) *data.EncountArea {
		return &data.EncountArea{EnemyMax: 5, Groups: []int{g}, GroupProbs: []int{100}}
	}
	carry := func(id int) func(int) bool { return func(x int) bool { return x == id } }
	if len(PickEnemies(bd, area(711), r, nil)) != 0 || len(PickEnemies(bd, area(711), r, carry(1))) != 0 {
		t.Error("没带结晶石不应遇到宝珠")
	}
	if len(PickEnemies(bd, area(711), r, carry(2764))) == 0 {
		t.Error("带着结晶石应遇到宝珠")
	}
	if len(PickEnemies(bd, area(605), r, nil)) == 0 || len(PickEnemies(bd, area(605), r, carry(2698))) != 0 {
		t.Error("逃走鲁尼帖斯应在带着日记时不出现、没带时出现")
	}
}

// 以下夹具只使用内存数据，不依赖配置或修改真实游戏数据。
func babyPickFixture() (*data.BattleData, *data.EncountArea) {
	bd := &data.BattleData{
		Enemies: map[int]*data.Enemy{
			1: {ID: 1, TempNo: 1, PetFlag: 1, LvMin: 1, LvMax: 1, CreateMax: 10},
			2: {ID: 2, TempNo: 2, LvMin: 7, LvMax: 7, CreateMax: 10},
			3: {ID: 3, TempNo: 3, PetFlag: 1, LvMin: 8, LvMax: 8, CreateMax: 10},
		},
		Temps: map[int]*data.EnemyTemp{
			1: {TempNo: 1}, 2: {TempNo: 2}, 3: {TempNo: 3},
		},
		Groups: map[int]*data.Group{
			101: {ID: 101, AppearItem: -1, HideItem: -1, Enemies: []int{1}, Probs: []int{1}},
			102: {ID: 102, AppearItem: -1, HideItem: -1, Enemies: []int{2}, Probs: []int{1}},
		},
	}
	return bd, &data.EncountArea{EnemyMax: 1, Groups: []int{101, 102}, GroupProbs: []int{1, 99}}
}

type babyPickOutcome struct{ id, level int }

// 固定种子 + 五个二项分布标准差；1% -> 10% 的样本足以区分直接乘权重得到的约 9.17%。
func assertBattleSampleRate(t *testing.T, label string, hits, samples int, want float64) {
	t.Helper()
	if samples <= 0 {
		t.Fatalf("%s: 没有样本", label)
	}
	got := float64(hits) / float64(samples)
	tolerance := 5*math.Sqrt(want*(1-want)/float64(samples)) + 1/float64(samples)
	t.Logf("%s: %d/%d = %.5f%%，期望 %.5f%%", label, hits, samples, got*100, want*100)
	if want == 0 && hits != 0 || want == 1 && hits != samples || math.Abs(got-want) > tolerance {
		t.Errorf("%s: 概率 %.7f，期望 %.7f，容差 %.7f", label, got, want, tolerance)
	}
}

func assertBabyPickDistribution(t *testing.T, bd *data.BattleData, area *data.EncountArea, has func(int) bool, want map[babyPickOutcome]float64) {
	t.Helper()
	const samples = 100000
	r := rnd(20261209)
	counts := map[babyPickOutcome]int{}
	for i := 0; i < samples; i++ {
		out := PickEnemies(bd, area, r, has)
		if len(out) != 1 {
			t.Fatalf("样本 %d: EnemyMax=1 应出一只，实际 %d", i, len(out))
		}
		s := out[0]
		if s.Level < s.Enemy.LvMin || s.Level > s.Enemy.LvMax {
			t.Fatalf("样本 %d: 敌人 %d 等级 %d 越界 [%d,%d]", i, s.Enemy.ID, s.Level, s.Enemy.LvMin, s.Enemy.LvMax)
		}
		key := babyPickOutcome{s.Enemy.ID, s.Level}
		if _, ok := want[key]; !ok {
			t.Fatalf("样本 %d: 抽到了不应出现的敌人/等级 %+v", i, key)
		}
		counts[key]++
	}
	for key, p := range want {
		t.Logf("敌人 %d，等级 %d", key.id, key.level)
		assertBattleSampleRate(t, "叶节点概率", counts[key], samples, p)
	}
}

func TestPickEnemiesBabyProbabilityTree(t *testing.T) {
	t.Run("SeparateBabyGroupOnePercent", func(t *testing.T) {
		bd, area := babyPickFixture()
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{{1, 1}: .1, {2, 7}: .9})
	})
	t.Run("MixedGroupOnePercent", func(t *testing.T) {
		bd, area := babyPickFixture()
		area.Groups, area.GroupProbs = []int{101}, []int{1}
		bd.Groups[101].Enemies, bd.Groups[101].Probs = []int{1, 2}, []int{1, 99}
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{{1, 1}: .1, {2, 7}: .9})
	})
	t.Run("GroupEnemyAndLevelWeights", func(t *testing.T) {
		bd, area := babyPickFixture()
		// 原始叶概率：20% × 20% × 1/4 = 1%。所有非宝宝叶统一乘 b=0.9/0.99。
		area.GroupProbs = []int{20, 80}
		bd.Groups[101].Enemies, bd.Groups[101].Probs = []int{1, 2}, []int{20, 80}
		bd.Groups[102].Enemies = []int{3}
		bd.Enemies[1].LvMax = 4
		b := .9 / .99
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{
			{1, 1}: .1, {1, 2}: .01 * b, {1, 3}: .01 * b, {1, 4}: .01 * b,
			{2, 7}: .16 * b, {3, 8}: .8 * b,
		})
	})
	t.Run("UncatchableLevelOneAndHighLevelAreNotBabies", func(t *testing.T) {
		bd, area := babyPickFixture()
		area.Groups, area.GroupProbs = []int{101}, []int{1}
		bd.Groups[101].Enemies, bd.Groups[101].Probs = []int{1, 2, 3}, []int{1, 49, 50}
		bd.Enemies[2].LvMin, bd.Enemies[2].LvMax = 1, 1 // PetFlag=0
		b := .9 / .99
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{
			{1, 1}: .1, {2, 1}: .49 * b, {3, 8}: .5 * b,
		})
	})
}

func TestPickEnemiesBabyBaselineIsPerEnemy(t *testing.T) {
	bd, area := babyPickFixture()
	area.EnemyMax, area.Groups, area.GroupProbs = 10, []int{101}, []int{1}
	bd.Groups[101].Enemies, bd.Groups[101].Probs = []int{1, 2}, []int{1, 99}
	const samples = 60000
	r := rnd(20261210)
	firstBabies, babies, enemies, multiple := 0, 0, 0, 0
	for i := 0; i < samples; i++ {
		out := PickEnemies(bd, area, r, nil)
		if len(out) < 1 || len(out) > area.EnemyMax {
			t.Fatalf("样本 %d: 数量 %d 越界", i, len(out))
		}
		if len(out) > 1 {
			multiple++
		}
		for j, s := range out {
			enemies++
			if s.Enemy.PetFlag != 0 && s.Level == 1 {
				babies++
				if j == 0 {
					firstBabies++
				}
			}
		}
	}
	if multiple == 0 {
		t.Fatal("没有覆盖多只敌人的战斗")
	}
	assertBattleSampleRate(t, "每场第一只宝宝", firstBabies, samples, .1)
	assertBattleSampleRate(t, "所有敌人中的宝宝（非每场至少一只）", babies, enemies, .1)
}

func TestPickEnemiesBabyProbabilityBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name       string
		babyWeight int
	}{{"ExactlyTenPercentCaps", 10}, {"AboveTenPercentCaps", 40}} {
		t.Run(tc.name, func(t *testing.T) {
			bd, area := babyPickFixture()
			area.GroupProbs = []int{tc.babyWeight, 100 - tc.babyWeight}
			assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{{1, 1}: 1})
		})
	}
	t.Run("LevelRangeTenPercentCaps", func(t *testing.T) {
		bd, area := babyPickFixture()
		area.Groups, area.GroupProbs = []int{101}, []int{1}
		bd.Enemies[1].LvMax = 10
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{{1, 1}: 1})
	})
	t.Run("AllBabiesKeepOriginalWeights", func(t *testing.T) {
		bd, area := babyPickFixture()
		bd.Enemies[2].PetFlag = -1 // !=0，而非仅 ==1
		bd.Enemies[2].LvMin, bd.Enemies[2].LvMax = 1, 1
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{{1, 1}: .01, {2, 1}: .99})
	})
	t.Run("NoNaturalLevelOneKeepsWeightsAndLevels", func(t *testing.T) {
		bd, area := babyPickFixture()
		area.GroupProbs = []int{20, 80}
		bd.Enemies[1].LvMin, bd.Enemies[1].LvMax = 2, 4
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{
			{1, 2}: .2 / 3, {1, 3}: .2 / 3, {1, 4}: .2 / 3, {2, 7}: .8,
		})
	})
	t.Run("UncatchableLevelOneKeepsWeights", func(t *testing.T) {
		bd, area := babyPickFixture()
		area.GroupProbs = []int{20, 80}
		bd.Enemies[1].PetFlag = 0
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{{1, 1}: .2, {2, 7}: .8})
	})
	t.Run("ZeroWeightsDoNotAppearOrAffectBaseline", func(t *testing.T) {
		bd, area := babyPickFixture()
		bd.Enemies[3].LvMin, bd.Enemies[3].LvMax = 1, 1
		area.GroupProbs = []int{1, 0}
		bd.Groups[101].Enemies, bd.Groups[101].Probs = []int{3, 1, 2, 3}, []int{0, 1, 99, 0}
		bd.Groups[102].Enemies = []int{3}
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{{1, 1}: .1, {2, 7}: .9})
	})
	t.Run("AllZeroGroupWeightsPreserveLastEntry", func(t *testing.T) {
		bd, area := babyPickFixture()
		area.GroupProbs = []int{0, 0}
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{{2, 7}: 1})
	})
	t.Run("AllZeroEnemyWeightsPreserveLastEntry", func(t *testing.T) {
		bd, area := babyPickFixture()
		bd.Groups[101].Probs, bd.Groups[102].Probs = []int{0}, []int{0}
		assertBabyPickDistribution(t, bd, area, nil, map[babyPickOutcome]float64{{1, 1}: .1, {2, 7}: .9})
	})
	t.Run("CreateMaxZeroNeverAppears", func(t *testing.T) {
		bd, area := babyPickFixture()
		bd.Enemies[1].CreateMax = 0
		r := rnd(35)
		adults := 0
		for i := 0; i < 10000; i++ {
			for _, s := range PickEnemies(bd, area, r, nil) {
				if s.Enemy.ID != 2 || s.Level != 7 {
					t.Fatalf("CreateMax=0 的宝宝不应出现或使成年怪变成lv1：%+v", s)
				}
				adults++
			}
		}
		if adults == 0 {
			t.Fatal("CreateMax=0 分支不应阻止其他敌人出现")
		}
	})
}

func TestPickEnemiesBabyItemGates(t *testing.T) {
	for _, tc := range []struct {
		name string
		has  func(int) bool
		want map[babyPickOutcome]float64
	}{
		{"NilInventory", nil, map[babyPickOutcome]float64{{3, 1}: 1}},
		{"EmptyInventory", func(int) bool { return false }, map[babyPickOutcome]float64{{3, 1}: 1}},
		{"HideBabyAndMissingAppearItem", func(id int) bool { return id == 501 }, map[babyPickOutcome]float64{{2, 7}: 1}},
		{"RecomputeBaselineAfterGates", func(id int) bool { return id == 500 || id == 501 }, map[babyPickOutcome]float64{{1, 1}: .1, {2, 7}: .9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bd, area := babyPickFixture()
			bd.Groups[101].AppearItem = 500
			bd.Groups[103] = &data.Group{ID: 103, AppearItem: -1, HideItem: 501, Enemies: []int{3}, Probs: []int{1}}
			bd.Enemies[3].LvMin, bd.Enemies[3].LvMax = 1, 1
			area.Groups, area.GroupProbs = []int{101, 102, 103}, []int{1, 99, 900}
			assertBabyPickDistribution(t, bd, area, tc.has, tc.want)
		})
	}
	t.Run("AllGroupsBlocked", func(t *testing.T) {
		bd, area := babyPickFixture()
		bd.Groups[101].AppearItem, bd.Groups[102].AppearItem = 500, 500
		if out := PickEnemies(bd, area, rnd(36), nil); len(out) != 0 {
			t.Fatalf("门槛阻挡所有组时应无敌人：%+v", out)
		}
	})
}

func TestPickEnemiesBabySpawnLimits(t *testing.T) {
	for _, maxEnemies := range []int{0, 1, 3, 10} {
		t.Run(map[int]string{0: "Zero", 1: "One", 3: "Three", 10: "Ten"}[maxEnemies], func(t *testing.T) {
			bd, area := babyPickFixture()
			area.EnemyMax, area.Groups, area.GroupProbs = maxEnemies, []int{101}, []int{1}
			bd.Groups[101].Enemies, bd.Groups[101].Probs = []int{1, 2, 3}, []int{1, 4, 5}
			bd.Enemies[1].CreateMax, bd.Enemies[1].LvMax = 2, 4
			bd.Enemies[2].CreateMax, bd.Enemies[2].LvMax = 3, 9
			bd.Enemies[3].LvMax, bd.Temps[3].Size = 12, 1
			r := rnd(20261211)
			seenBig, seenBack, seenBabyLimit := false, false, false
			for i := 0; i < 3000; i++ {
				out := PickEnemies(bd, area, r, nil)
				if len(out) > maxEnemies || maxEnemies > 0 && len(out) == 0 {
					t.Fatalf("样本 %d: EnemyMax=%d，实际 %d", i, maxEnemies, len(out))
				}
				counts, big := map[int]int{}, 0
				for j, s := range out {
					counts[s.Enemy.ID]++
					if counts[s.Enemy.ID] > s.Enemy.CreateMax {
						t.Fatalf("敌人 %d 超过 CreateMax=%d", s.Enemy.ID, s.Enemy.CreateMax)
					}
					if s.Level < s.Enemy.LvMin || s.Level > s.Enemy.LvMax {
						t.Fatalf("敌人 %d 等级 %d 不在原范围", s.Enemy.ID, s.Level)
					}
					if s.Temp.Size == 1 {
						seenBig = true
						big++
						if j >= 5 || EnemySlot(j) < 15 {
							t.Fatalf("大型敌人进入后排：序号 %d，槽位 %d", j, EnemySlot(j))
						}
					}
					seenBack = seenBack || j >= 5
				}
				if big > 5 {
					t.Fatalf("大型敌人超过5只：%d", big)
				}
				seenBabyLimit = seenBabyLimit || counts[1] == bd.Enemies[1].CreateMax
			}
			if maxEnemies == 10 && (!seenBig || !seenBack || !seenBabyLimit) {
				t.Fatalf("边界未覆盖：大型=%v 后排=%v 同种上限=%v", seenBig, seenBack, seenBabyLimit)
			}
		})
	}
	t.Run("TotalCreateMax", func(t *testing.T) {
		bd, area := babyPickFixture()
		area.EnemyMax, area.Groups, area.GroupProbs = 10, []int{101}, []int{1}
		bd.Enemies[1].CreateMax = 2
		r := rnd(37)
		seenTwo := false
		for i := 0; i < 1000; i++ {
			out := PickEnemies(bd, area, r, nil)
			if len(out) < 1 || len(out) > 2 {
				t.Fatalf("总 CreateMax=2 应出1..2只，实际 %d", len(out))
			}
			seenTwo = seenTwo || len(out) == 2
		}
		if !seenTwo {
			t.Fatal("未覆盖总 CreateMax 上限")
		}
		bd.Enemies[1].CreateMax = 0
		if out := PickEnemies(bd, area, r, nil); len(out) != 0 {
			t.Fatalf("总 CreateMax=0 应无敌人：%+v", out)
		}
	})
}

func petQualityFixture() EnemySpec {
	return EnemySpec{
		Enemy: &data.Enemy{ID: 1, TempNo: 1, PetFlag: 1, LvMin: 1, LvMax: 30, CreateMax: 10, Exp: -1},
		Temp: &data.EnemyTemp{
			TempNo: 1, Name: "quality fixture", Image: 100001,
			Base: [4]int{30, 25, 22, 17}, InitNum: 37, LvUpPoint: 4, Get: 28,
			ModAI: 10, Slot: 4, Skills: [7]int{-1, -1, -1, -1, -1, -1, -1},
		},
		Level: 1,
	}
}

// 检查成长仍为模板±2；额外10点没有被当成成长，也没有被品质加成吞掉。
func checkPetQualitySample(t *testing.T, s EnemySpec, f *Fighter, originalBase [4]int, originalRank int) (int, [4]int) {
	t.Helper()
	if f.Seed == nil {
		t.Fatal("缺少 PetSeed")
	}
	if f.Seed.Rank != originalRank || f.Seed.Get != s.Temp.Get || f.Seed.Capture != (s.Enemy.PetFlag != 0) {
		t.Fatalf("Rank/捕获属性发生变化：rank=%d get=%d capture=%v", f.Seed.Rank, f.Seed.Get, f.Seed.Capture)
	}
	grow := float64((s.Level-1)*s.Temp.LvUpPoint + s.Temp.InitNum)
	index, sumAlloc, sumBase := 0, 0, 0.0
	var added [4]int
	for k, alloc := range f.Seed.Alloc {
		delta := alloc - originalBase[k]
		if delta < -2 || delta > 2 {
			t.Fatalf("第%d项成长越界：模板 %d，抽样 %d", k, originalBase[k], alloc)
		}
		index = index*5 + delta + 2 // 0..624；624 为四项全+2
		extra := f.Base[k]/grow - float64(alloc)
		if extra < 0 || extra > 10 || extra != math.Trunc(extra) {
			t.Fatalf("第%d项额外初始点不合法：%.6f", k, extra)
		}
		added[k] = int(extra)
		sumAlloc += alloc
		sumBase += f.Base[k]
	}
	if want := float64(sumAlloc+10) * grow; sumBase != want {
		t.Fatalf("Base总额 %.0f，期望 (sumAlloc=%d + 10)*成长 %.0f = %.0f", sumBase, sumAlloc, grow, want)
	}
	return index, added
}

func TestNewEnemyPetQualityDistribution(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rate    float64
		petFlag int
		want    float64
	}{
		{"DefaultBaseline", 0, 1, 1.0 / 625},
		{"FivefoldQuality", 5, 1, 5.0 / 625},
		{"UncatchableNotBoosted", 5, 0, 1.0 / 625},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := petQualityFixture()
			s.PetQualityRate, s.Enemy.PetFlag = tc.rate, tc.petFlag
			originalTemp, originalEnemy := *s.Temp, *s.Enemy
			originalRank := data.EnemyRank(s.Temp)
			const samples = 200000
			r := rnd(20261212)
			var counts [625]int
			var added [4]int
			for i := 0; i < samples; i++ {
				f := NewEnemy(s, EnemySlot(0), nil, r)
				index, extra := checkPetQualitySample(t, s, f, originalTemp.Base, originalRank)
				counts[index]++
				for k := range added {
					added[k] += extra[k]
				}
			}
			assertBattleSampleRate(t, "极品（四项全+2）", counts[624], samples, tc.want)
			// 条件于非极品，其余624种组合仍等概率；卡方自由度623，采用保守的6σ上界。
			expected := float64(samples-counts[624]) / 624
			chiSquare := 0.0
			for _, count := range counts[:624] {
				diff := float64(count) - expected
				chiSquare += diff * diff / expected
			}
			limit := 623 + 6*math.Sqrt(2*623)
			t.Logf("非极品624种组合条件分布：chi-square=%.2f，上限 %.2f", chiSquare, limit)
			if chiSquare > limit {
				t.Errorf("非极品组合不再均匀：chi-square %.2f > %.2f", chiSquare, limit)
			}
			for k, count := range added {
				t.Logf("额外10点的第%d项", k)
				assertBattleSampleRate(t, "额外点分配", count, samples*10, .25)
			}
			if !reflect.DeepEqual(*s.Temp, originalTemp) || *s.Enemy != originalEnemy || data.EnemyRank(s.Temp) != originalRank {
				t.Fatal("NewEnemy 修改了原始模板、敌人或模板Rank")
			}
		})
	}
}

func TestNewEnemyPetQualityDefaultsPreserveOriginalSampling(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rate    float64
		petFlag int
	}{
		{"Default", 0, 1}, {"RateOne", 1, 1}, {"BelowOne", .5, 1},
		{"NegativeRate", -5, 1}, {"Uncatchable", 5, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := petQualityFixture()
			s.PetQualityRate, s.Enemy.PetFlag = tc.rate, tc.petFlag
			r, reference := rnd(20261213), rnd(20261213)
			for i := 0; i < 2000; i++ {
				s.Level = 1 + i%30
				alloc := s.Temp.Base
				for k := range alloc {
					alloc[k] += reference.IntN(5) - 2
				}
				base := alloc
				for j := 0; j < 10; j++ {
					base[reference.IntN(4)]++
				}
				grow := float64((s.Level-1)*s.Temp.LvUpPoint + s.Temp.InitNum)
				f := NewEnemy(s, EnemySlot(0), nil, r)
				checkPetQualitySample(t, s, f, s.Temp.Base, data.EnemyRank(s.Temp))
				if f.Seed.Alloc != alloc {
					t.Fatalf("样本 %d: 原始四项±2抽样发生变化：得 %v，期望 %v", i, f.Seed.Alloc, alloc)
				}
				for k := range base {
					if want := float64(base[k]) * grow; f.Base[k] != want {
						t.Fatalf("样本 %d: 第%d项原始随机加10点改变，得 %.0f，期望 %.0f", i, k, f.Base[k], want)
					}
				}
			}
			if r.Uint64() != reference.Uint64() {
				t.Fatal("无加成路径额外消耗了随机数")
			}
		})
	}
}

func TestNewEnemyPetQualityPerfectAndRateCap(t *testing.T) {
	t.Run("NaturallyPerfectStaysPerfect", func(t *testing.T) {
		s := petQualityFixture()
		s.PetQualityRate = 5
		found := 0
		for seed := uint64(1); seed <= 20000; seed++ {
			reference := rnd(seed)
			perfect := true
			for k := 0; k < 4; k++ {
				if reference.IntN(5) != 4 {
					perfect = false
				}
			}
			if !perfect {
				continue
			}
			found++
			r := rnd(seed)
			f := NewEnemy(s, EnemySlot(0), nil, r)
			index, _ := checkPetQualitySample(t, s, f, s.Temp.Base, data.EnemyRank(s.Temp))
			if index != 624 {
				t.Fatalf("种子 %d: 天然全+2被覆盖", seed)
			}
			for i := 0; i < 10; i++ {
				reference.IntN(4)
			}
			if r.Uint64() != reference.Uint64() {
				t.Fatalf("种子 %d: 天然全+2不应再抽提升概率", seed)
			}
		}
		if found < 10 {
			t.Fatalf("天然极品样本不足：%d", found)
		}
	})
	for _, tc := range []struct {
		name string
		rate float64
	}{{"Exactly625", 625}, {"Above625", 1000}} {
		t.Run(tc.name, func(t *testing.T) {
			s := petQualityFixture()
			s.PetQualityRate, s.Enemy.PetFlag = tc.rate, -1
			original := *s.Temp
			r := rnd(20261214)
			for i := 0; i < 1000; i++ {
				s.Level = 1 + i%30
				f := NewEnemy(s, EnemySlot(0), nil, r)
				index, _ := checkPetQualitySample(t, s, f, original.Base, data.EnemyRank(&original))
				if index != 624 {
					t.Fatalf("rate=%.0f 应100%%提升为全+2，得 %v", tc.rate, f.Seed.Alloc)
				}
			}
			if !reflect.DeepEqual(*s.Temp, original) {
				t.Fatal("封顶加成修改了模板")
			}
		})
	}
}

package world

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// petEnemy 找一种可以捕获、模板编号为 tempNo 的敌人（乌力是 1）。
func petEnemy(t *testing.T, g *data.Game, tempNo int) *data.Enemy {
	t.Helper()
	for _, e := range g.Battle.Enemies {
		if e.TempNo == tempNo && e.PetFlag != 0 {
			return e
		}
	}
	t.Skipf("没有模板 %d 的可捕获敌人", tempNo)
	return nil
}

func enemyFighter(w *World, e *data.Enemy, level, slot int) *battle.Fighter {
	s := battle.EnemySpec{Enemy: e, Temp: w.game.Battle.Temps[e.TempNo], Level: level}
	return battle.NewEnemy(s, slot, w.game.Battle.Skills, w.rnd)
}

// petOwner 建一个在村子里的角色并上线。
func petOwner(t *testing.T, w *World, db store.Store, name string, level, charm int) (store.Character, *fakeClient) {
	t.Helper()
	acc, _ := db.CreateAccount(context.Background(), name, "pw", "")
	c, err := db.CreateCharacter(context.Background(), store.Character{AccountID: acc.ID, Name: name, Sprite: 100000, Level: level,
		Floor: 1000, X: 47, Y: 82, Vital: 20, Str: 20, Tgh: 10, Dex: 10, Earth: 10, Charm: charm})
	if err != nil {
		t.Fatal(err)
	}
	cl := &fakeClient{}
	w.Enter(c, cl)
	cl.take()
	return c, cl
}

// givePet 直接把一只宠物放进宠物栏（照捕获的方式产生）。
func givePet(t *testing.T, w *World, charID int, e *data.Enemy, level int) int {
	slot := -1
	w.Do(func() {
		p := w.players[charID]
		pet := petFromFighter(enemyFighter(w, e, level, 15), p.char.ID)
		slot = w.addPet(p, pet)
		w.petsChanged(p)
	})
	if slot < 0 {
		t.Fatal("宠物栏满了")
	}
	return slot
}

func TestPetBagCapacity(t *testing.T) {
	w := &World{}
	e := &entity{pets: parsePets("")}
	if PetSlots != 24 || MaxBattlePets != 5 || MaxStandbyPets != 4 {
		t.Fatal("宠物栏应为 24 格，出战加待命最多 5 只，待命最多 4 只")
	}
	for i := 0; i < 24; i++ {
		if e.pets.freeCount() != 24-i || w.addPet(e, &Pet{TempNo: i + 1, HP: i + 1}) != i {
			t.Fatalf("第 %d 只宠物应放入对应空格", i+1)
		}
	}
	before := e.pets.String()
	if w.addPet(e, &Pet{TempNo: 25}) != -1 || e.pets.free() != -1 || e.pets.freeCount() != 0 || e.pets.String() != before {
		t.Fatal("第 25 只应被拒绝，不能覆盖已有宠物")
	}
	var saved struct {
		Pets []*Pet `json:"pets"`
	}
	if err := json.Unmarshal([]byte(before), &saved); err != nil || len(saved.Pets) != 24 {
		t.Fatalf("应序列化 24 格：%v，实际 %d 格", err, len(saved.Pets))
	}
	if got := parsePets(before); !reflect.DeepEqual(got, e.pets) {
		t.Fatal("24 只宠物的存档应完整往返")
	}
}

func TestParsePetsLegacySixSlots(t *testing.T) {
	legacy := struct {
		Pets    [6]*Pet `json:"pets"`
		Battle  int     `json:"battle"`
		Standby int     `json:"standby"`
		Ride    int     `json:"ride"`
	}{Battle: -1, Standby: 31, Ride: 5}
	for i := range legacy.Pets {
		legacy.Pets[i] = &Pet{TempNo: i + 1, HP: 100 + i, FreeName: "旧宠物", Owner: 7}
	}
	out, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	b := parsePets(string(out))
	if b.Battle != -1 || b.Ride != 5 || b.Standby != 15 || b.state(4) != "rest" || b.freeCount() != 18 {
		t.Fatalf("旧 5 待命只应将多余宠物转休息：%+v", b)
	}
	for i, p := range legacy.Pets {
		if !reflect.DeepEqual(b.Pets[i], p) {
			t.Errorf("迁移不能删除或修改第 %d 只宠物", i+1)
		}
	}
	var saved struct {
		Pets []*Pet `json:"pets"`
	}
	if err := json.Unmarshal([]byte(b.String()), &saved); err != nil || len(saved.Pets) != 24 {
		t.Fatalf("旧存档应扩展为 24 格：%v，实际 %d 格", err, len(saved.Pets))
	}
	if !reflect.DeepEqual(parsePets(b.String()), b) {
		t.Fatal("迁移后再读档应保持不变")
	}
}

func TestParsePetsNormalizeStates(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		battle, ride, standby        int
		wantBattle, wantRide, wantSB int
	}{
		{"overlap-and-invalid-bits", 4, 3, (1 << 9) - 1 | 1<<24 | 1<<30, 4, 3, 1<<0 | 1<<5 | 1<<6 | 1<<7},
		{"negative-mask", 4, 3, -1, 4, 3, 1<<0 | 1<<5 | 1<<6 | 1<<7},
		{"battle-and-ride", 23, 23, 1 << 23, -1, 23, 0},
		{"mail", 2, 2, 1 << 2, -1, -1, 0},
		{"empty", 1, 1, 1 << 1, -1, -1, 0},
		{"invalid-slots", 24, -2, 1 << 24, -1, -1, 0},
		{"invalid-slots-reversed", -2, 24, 0, -1, -1, 0},
		{"high-slots", 23, 18, 1<<19 | 1<<20 | 1<<21 | 1<<22 | 1<<23, 23, 18, 1<<19 | 1<<20 | 1<<21 | 1<<22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &petBag{Battle: tc.battle, Ride: tc.ride, Standby: tc.standby}
			for i := range b.Pets {
				b.Pets[i] = &Pet{TempNo: i + 1, HP: 100}
			}
			b.Pets[1] = nil
			b.Pets[2].Away = true
			got := parsePets(b.String())
			if got.Battle != tc.wantBattle || got.Ride != tc.wantRide || got.Standby != tc.wantSB {
				t.Errorf("状态规范化错误：battle=%d ride=%d standby=%b", got.Battle, got.Ride, got.Standby)
			}
			if !reflect.DeepEqual(got.Pets, b.Pets) {
				t.Error("规范化只能调整状态，不能修改宠物")
			}
			if !reflect.DeepEqual(parsePets(got.String()), got) {
				t.Error("规范化应幂等")
			}
		})
	}
}

func TestCapture(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "catcher", 20, 100)
	id := int(c.ID)
	var target *battle.Fighter
	w.Do(func() {
		target = enemyFighter(w, ene, 1, battle.EnemySlot(0))
		target.HP = 1 // HP 越少越好抓
		w.startBattleWith(w.players[id], []*battle.Fighter{target}, nil, nil)
	})
	if _, ok := find[*proto.BattleStart](cl.take()); !ok {
		t.Fatal("应开始战斗")
	}
	var got *proto.Pets
	for turn := 0; turn < 30 && got == nil; turn++ {
		w.Do(func() {
			// 敌人不动、不会被打死，只看捕获
			w.players[id].fight.b.F[target.Slot].Tactics = "gu:1"
		})
		w.BattleCommand(id, "capture", target.Slot, -1)
		msgs := cl.take()
		tu, ok := find[*proto.BattleTurn](msgs)
		if !ok {
			t.Fatal("应收到 BattleTurn")
		}
		for _, ev := range tu.Events {
			if ev.Kind == "capture" && ev.OK {
				if p, ok := find[*proto.Pets](msgs); ok {
					got = p
				}
			}
		}
		if end, ok := find[*proto.BattleEnd](msgs); ok && got == nil {
			t.Fatalf("没抓到就结束了：%+v", end)
		}
	}
	if got == nil || len(got.Pets) != 1 {
		t.Fatalf("应抓到一只宠物：%+v", got)
	}
	pi := got.Pets[0]
	if pi.Name != target.Name || pi.Level != 1 || pi.HP != 1 || pi.Loyalty > battle.DefaultMaxAI || !pi.CanRename {
		t.Errorf("宠物应照抄敌人当时的数值、忠诚度最多 60：%+v", pi)
	}
	// 敌人被抓走了，战斗结束；宠物存进资料库
	w.Do(func() {
		if w.players[id].fight != nil {
			t.Error("唯一的敌人被抓走后战斗应结束")
		}
	})
	w.Leave(id, cl)
	flushSaves(w)
	saved, _ := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if b := parsePets(saved.Pets); b.Pets[0] == nil || b.Pets[0].TempNo != 1 || b.Pets[0].Owner != c.ID {
		t.Errorf("宠物应存档：%s", saved.Pets)
	}
}

func TestCaptureRules(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, _ := petOwner(t, w, db, "rules", 1, 60)
	id := int(c.ID)
	w.Do(func() {
		p := w.players[id]
		a := w.playerFighter(p, 0)
		d := enemyFighter(w, ene, 7, 15)
		if battle.CaptureRate(a, d) != 0 {
			t.Error("比自己高 5 级以上的抓不到")
		}
		d = enemyFighter(w, ene, 1, 15)
		if battle.CaptureRate(a, d) <= 0 {
			t.Error("同等级的可以抓")
		}
		// 需要道具的敌人（NeedEnemy 按模板编号）
		d.Seed.TempNo = 524
		if w.canCapture(p, d) {
			t.Error("没带 2456 时抓不到模板 524")
		}
		w.addItem(p.inv, w.newItem(w.game.Items[2456]))
		if !w.canCapture(p, d) {
			t.Error("带了 2456 就可以抓")
		}
		// 宠物栏满了抓不到
		d.Seed.TempNo = 1
		for i := 0; i < PetSlots; i++ {
			p.pets.Pets[i] = petFromFighter(enemyFighter(w, ene, 1, 15), p.char.ID)
		}
		if w.canCapture(p, d) {
			t.Error("宠物栏满了抓不到")
		}
	})
}

// TestPetBattle 用原版的经验分配（谁打倒谁拿）；TestPetBattleSharedExp 是预设的经验共享。
func TestPetBattle(t *testing.T)          { petBattle(t, false) }
func TestPetBattleSharedExp(t *testing.T) { petBattle(t, true) }

func petBattle(t *testing.T, share bool) {
	w, db, g := setup(t)
	w.Rules.ShareExp = share
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "tamer", 30, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, ene, 20)
	w.PetState(id, slot, "battle")
	if p, ok := find[*proto.Pets](lastOf(cl.take())); !ok || p.Battle != slot || p.Pets[0].State != "battle" {
		t.Fatalf("应改为出战：%+v", p)
	}
	before := 0
	w.Do(func() {
		p := w.players[id].pets.Pets[slot]
		p.VariableAI = 100 * 100 // 忠诚度满，一定听话
		before = p.Exp
		w.startBattleWith(w.players[id], []*battle.Fighter{enemyFighter(w, ene, 1, battle.EnemySlot(0))}, nil, nil)
	})
	st, ok := find[*proto.BattleStart](cl.take())
	if !ok {
		t.Fatal("应开始战斗")
	}
	hasPet := false
	for _, f := range st.Fighters {
		hasPet = hasPet || f.Slot == 5
	}
	if !hasPet {
		t.Fatalf("宠物应站在 5 号位：%+v", st.Fighters)
	}
	// 人下了指令还要等宠物
	w.BattleCommand(id, "guard", -1, -1)
	if _, ok := find[*proto.BattleTurn](cl.take()); ok {
		t.Fatal("宠物还没下指令，不应结算")
	}
	attack := -1
	for i, s := range w.game.Battle.Temps[1].Skills {
		if sk := w.game.Battle.Skills[s]; s >= 0 && sk != nil && sk.Func == "PETSKILL_NormalAttack" {
			attack = i
		}
	}
	if attack < 0 {
		t.Skip("乌力没有攻击技能")
	}
	var end *proto.BattleEnd
	for turn := 0; turn < 40 && end == nil; turn++ {
		if turn > 0 {
			w.BattleCommand(id, "guard", -1, -1)
		}
		w.BattlePetCommand(id, 5, attack, 15)
		msgs := cl.take()
		if _, ok := find[*proto.BattleTurn](msgs); !ok {
			t.Fatal("人和宠物都下了指令应结算")
		}
		end, _ = find[*proto.BattleEnd](msgs)
	}
	if end == nil || end.Result != "win" {
		t.Fatalf("宠物应打赢：%+v", end)
	}
	if share {
		// 经验共享：人与宠物拿一样多（按两者里较低的等级 20 折算）
		if len(end.Pets) != 1 || end.Pets[0].Exp <= 0 || end.Exp != end.Pets[0].Exp {
			t.Errorf("人与宠物应拿一样多的经验：%+v", end)
		}
	} else if end.Exp != 0 || len(end.Pets) != 1 || end.Pets[0].Exp <= 0 {
		// 原版：敌人是宠物打倒的，经验给宠物，人没有
		t.Errorf("经验应给打倒敌人的宠物：%+v", end)
	}

	w.Do(func() {
		if p := w.players[id].pets.Pets[slot]; p.Exp != before+end.Pets[0].Exp {
			t.Errorf("宠物经验应为 %d，实际 %d", before+end.Pets[0].Exp, p.Exp)
		}
	})
}

func TestPetLevelUp(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, _ := petOwner(t, w, db, "grower", 30, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, ene, 1)
	w.Do(func() {
		p := w.players[id].pets.Pets[slot]
		old := *p
		need := 0 // 经验按级累计：1→5 级要四级各自所需的和
		for l := 1; l < 5; l++ {
			need += w.game.Battle.NextLevelExp(l)
		}
		ups := w.petGainExp(nil, p, need)
		if ups != 4 || p.Level != 5 {
			t.Fatalf("应升到 5 级：升了 %d 级，现在 %d 级", ups, p.Level)
		}
		if p.Vital <= old.Vital || p.Str <= old.Str || p.Tgh <= old.Tgh || p.Dex <= old.Dex {
			t.Errorf("升级应按成长率加四项：%+v → %+v", old, *p)
		}
		if p.VariableAI != old.VariableAI+4*battle.AIFixPetLevelUp {
			t.Errorf("每升一级忠诚度变动 +500：%d → %d", old.VariableAI, p.VariableAI)
		}
		// 成长：每级加 成长率 × 4.5..6.0（档次决定范围）
		rank := rankRand[p.Rank]
		lo := float64(old.Alloc[0]) * float64(rank[0]) / 100 * 4
		hi := (float64(old.Alloc[0]) + 10) * float64(rank[1]) / 100 * 4
		if gain := float64(p.Vital - old.Vital); gain < lo-4 || gain > hi {
			t.Errorf("体力成长 %v 不在 [%v, %v]", gain, lo, hi)
		}
	})
}

func TestPetLoyalty(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, _ := petOwner(t, w, db, "loyal", 10, 50)
	id := int(c.ID)
	slot := givePet(t, w, id, ene, 10)
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[slot]
		modai := p.ModAI
		if modai <= 0 {
			modai = 100
		}
		want := min(100, int(float64(10*w.stats(e).Charm)*1.1/float64(10*modai)*100))
		if got := w.petLoyalty(e, p); got != want {
			t.Errorf("忠诚度应为 %d，实际 %d", want, got)
		}
		p.VariableAI = -100 * 100
		if got := w.petLoyalty(e, p); got != 0 {
			t.Errorf("变动值很低时忠诚度为 0：%d", got)
		}
	})
}

func TestPetWindow(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "keeper", 10, 60)
	id := int(c.ID)
	var slots []int
	for i := 0; i < PetSlots; i++ {
		slots = append(slots, givePet(t, w, id, ene, 1))
	}
	cl.take()
	// 没有出战宠物时，待命也只能有 MaxStandbyPets 只
	for _, s := range slots {
		w.PetState(id, s, "standby")
	}
	p, _ := find[*proto.Pets](lastOf(cl.take()))
	n := 0
	for _, pi := range p.Pets {
		if pi.State == "standby" {
			n++
		}
	}
	if p.Battle != -1 || n != MaxStandbyPets {
		t.Errorf("无出战时待命最多 %d 只，实际 %d", MaxStandbyPets, n)
	}
	w.PetState(id, slots[0], "standby") // 已待命的不重复占名额
	w.Do(func() {
		b := w.players[id].pets
		if b.Standby != (1<<MaxStandbyPets)-1 {
			t.Errorf("前 4 只应保持待命，其余休息：%b", b.Standby)
		}
	})
	cl.take()
	// 倒下（HP 0）的不能出战
	w.Do(func() { w.players[id].pets.Pets[slots[0]].HP = 0 })
	w.PetState(id, slots[0], "battle")
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p.Battle != -1 {
		t.Error("HP 0 的宠物不能出战")
	}
	// 改名：16 个字节以内；别人抓的不能改
	w.PetRename(id, slots[1], "小乌")
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p.Pets[1].FreeName != "小乌" {
		t.Errorf("应改名：%+v", p.Pets[1])
	}
	w.PetRename(id, slots[1], "一二三四五六七八九")
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p != nil {
		t.Error("超过 16 个字节的名字不改")
	}
	w.Do(func() { w.players[id].pets.Pets[slots[2]].Owner = 999999 })
	w.PetRename(id, slots[2], "abc")
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p != nil {
		t.Error("别人抓的宠物不能改名")
	}
	// 丢出（_PET_dropPet）：出战中的也能丢，丢了改为没有出战
	w.Do(func() { w.players[id].pets.Pets[slots[3]].HP = 10 })
	w.PetState(id, slots[3], "battle")
	w.PetDrop(id, slots[3])
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p.Battle != -1 || len(p.Pets) != PetSlots-1 {
		t.Error("出战中的宠物丢出后应改为没有出战")
	}
	w.PetDrop(id, slots[4])
	if p, _ := find[*proto.Pets](lastOf(cl.take())); len(p.Pets) != PetSlots-2 {
		t.Error("应再丢出一只")
	}
}

// lastOf 只留最后一则宠物栏讯息（连发时取最新的）。
func lastOf(msgs []proto.Message) []proto.Message {
	for i := len(msgs) - 1; i >= 0; i-- {
		if _, ok := msgs[i].(*proto.Pets); ok {
			return msgs[i:]
		}
	}
	return nil
}

// 宠物栏 24 格：高格位出战与 4 只待命仍只占战斗的 5..9 号位，骑宠不参战。
func TestPetBagTwentyFourSlots(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 193) // 红虎，人物形象 100000 可以骑乘
	c, cl := petOwner(t, w, db, "twentyfour", 60, 100)
	id := int(c.ID)
	for i := 0; i < 24; i++ {
		givePet(t, w, id, ene, 1)
	}
	w.Do(func() {
		for _, p := range w.players[id].pets.Pets {
			p.VariableAI = 100 * 100
		}
	})
	w.PetState(id, 23, "battle")
	w.PetRide(id, 23)
	p, _ := find[*proto.Pets](lastOf(cl.take()))
	if p == nil || len(p.Pets) != 24 || p.Battle != -1 || p.Ride != 23 || p.Pets[23].State != "ride" {
		t.Fatalf("最高格位应能骑乘，且不能同时出战：%+v", p)
	}
	w.PetState(id, 23, "standby") // 骑宠点状态只下骑，不直接待命
	w.PetState(id, 22, "battle")
	w.PetState(id, 23, "battle") // 只能有一只出战，原出战转休息
	for s := 19; s < 23; s++ {
		w.PetState(id, s, "standby")
	}
	w.PetState(id, 18, "standby") // 不能增加第 5 只待命
	w.PetState(id, 23, "standby") // 满待命时也不能把出战改为第 5 只待命
	w.PetRide(id, 18)
	p, _ = find[*proto.Pets](lastOf(cl.take()))
	if p == nil || p.Battle != 23 || p.Ride != 18 {
		t.Fatalf("出战应在 23 格、骑宠在 18 格：%+v", p)
	}
	for _, pi := range p.Pets {
		want := "rest"
		switch {
		case pi.Slot == 18:
			want = "ride"
		case pi.Slot == 23:
			want = "battle"
		case pi.Slot >= 19 && pi.Slot <= 22:
			want = "standby"
		}
		if pi.State != want {
			t.Errorf("第 %d 格状态 %s，应为 %s", pi.Slot, pi.State, want)
		}
	}
	w.Do(func() {
		e := w.players[id]
		before := e.pets.String()
		e.pets = parsePets(before)
		if e.pets.String() != before {
			t.Error("高格位状态序列化后应保持不变")
		}
		en := &battle.Fighter{Slot: 15, Name: "target", Level: 1, HP: 20000, MaxHP: 20000, Def: 1000, Quick: 1, Tactics: "gu:1", Exp: 100}
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
	})
	t.Cleanup(func() {
		w.Do(func() {
			if e := w.players[id]; e != nil && e.fight != nil && e.fight.room.timer != nil {
				e.fight.room.timer.Stop()
			}
		})
	})
	st, ok := find[*proto.BattleStart](cl.take())
	if !ok || st.PetLimit != 5 {
		t.Fatalf("应开始单人战斗：%+v", st)
	}
	seen := map[int]bool{}
	for _, f := range st.Fighters {
		if f.OwnerSlot == st.MySlot && f.PetSlot >= 0 {
			if f.PetSlot < 19 || f.PetSlot > 23 || f.Slot < 5 || f.Slot >= 10 || seen[f.PetSlot] {
				t.Errorf("只能让 19..23 格宠物各参战一次，不能带骑宠：%+v", f)
			}
			if f.Slot == 5 && f.PetSlot != 23 {
				t.Error("主战宠物应先入场")
			}
			seen[f.PetSlot] = true
		}
	}
	if len(seen) != MaxBattlePets {
		t.Errorf("应带 %d 只宠物参战，实际 %d 只", MaxBattlePets, len(seen))
	}
}

func TestPetSoloEntryCapacity(t *testing.T) {
	// 即使内存里有超额待命位，也不能把宠物栏容量当成战斗位数。
	w, id, _ := multiPetFixture(t, 24, 22, func(e *entity) { e.pets.Ride = 23 })
	w.Do(func() {
		ft := w.players[id].fight
		if len(ft.pets) != MaxBattlePets {
			t.Errorf("单人战斗最多 5 只宠物，实际 %d", len(ft.pets))
		}
		for pos, p := range ft.pets {
			if pos < 5 || pos >= 10 || p.bag == 23 {
				t.Errorf("骑宠不参战，宠物不能占用 5..9 之外的位置：pos=%d bag=%d", pos, p.bag)
			}
		}
	})
}

func TestPetFieldTargets(t *testing.T) {
	for _, kind := range []string{"item", "magic"} {
		t.Run(kind, func(t *testing.T) {
			w, db, g := setup(t)
			c, _ := petOwner(t, w, db, "fieldpets", 60, 100)
			other, _ := petOwner(t, w, db, "fieldmember", 60, 100)
			id, otherID := int(c.ID), int(other.ID)
			w.Do(func() {
				e, member := w.players[id], w.players[otherID]
				pt := &party{}
				pt.slots[0], pt.slots[4] = e, member
				e.party, member.party = pt, pt
				for i := range e.pets.Pets {
					e.pets.Pets[i] = &Pet{Level: 1, HP: 1, Vital: 3000}
				}
			})
			var def *data.ItemDef
			equip := -1
			if kind == "item" {
				def = itemByFunc(t, g, "ITEM_useRecovery", "体")
			} else {
				def, _ = magicItem(t, g, "MAGIC_OtherRecovery")
				equip = equipMagicItem(w, id, def)
			}
			for _, target := range []int{1, 6, 7, 20, 21, 22, 23, 24, 25, 29, 26, -1, 30} {
				w.Do(func() {
					e := w.players[id]
					e.char.HP, e.char.MP, w.players[otherID].char.HP = 1, 1000, 1
					for _, p := range e.pets.Pets {
						p.HP = 1
					}
				})
				slot := equip
				if kind == "item" {
					slot = bagSlot(w, id, def)
					w.ItemUse(id, slot, target)
				} else {
					w.MagicUse(id, slot, target)
				}
				w.Do(func() {
					e := w.players[id]
					for i, p := range e.pets.Pets {
						if (p.HP > 1) != (target == i+1) {
							t.Errorf("target=%d 宠物格位 %d 被错误回复或遗漏，HP=%d", target, i, p.HP)
						}
					}
					// 人物道具回复到满血时用 -1 表示。
					if (e.char.HP != 1) != (target == PetSlots+1) || (w.players[otherID].char.HP != 1) != (target == PetSlots+partyMax) {
						t.Errorf("target=%d 队员目标不应与宠物重叠", target)
					}
					valid := target >= 1 && target <= PetSlots || target == PetSlots+1 || target == PetSlots+partyMax
					if kind == "item" {
						if (e.inv[slot] == nil) != valid {
							t.Errorf("target=%d 道具只应在有效目标时消耗", target)
						}
					} else if (e.char.MP < 1000) != valid {
						t.Errorf("target=%d 咒术只应在有效目标时扣 MP", target)
					}
				})
			}
		})
	}
}

func TestPetInvalidSlots(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "invalidslots", 60, 100)
	id := int(c.ID)
	givePet(t, w, id, petEnemy(t, g, 193), 1)
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[23], e.pets.Pets[0] = e.pets.Pets[0], nil
		e.pets.Pets[23].VariableAI = 100 * 100
	})
	w.PetRide(id, 23)
	cl.take()
	var before string
	w.Do(func() { before = w.players[id].pets.String() })
	for _, slot := range []int{-2, -1, 24, 999999} {
		for _, state := range []string{"rest", "standby", "battle"} {
			w.PetState(id, slot, state)
		}
		w.PetRename(id, slot, "invalid")
		w.PetDrop(id, slot)
		if slot != -1 { // -1 是合法的下骑指令
			w.PetRide(id, slot)
		}
		w.Do(func() {
			e := w.players[id]
			if e.pets.String() != before || w.petAt(e, slot) != nil || battlePetReady(e, slot) {
				t.Errorf("非法格位 %d 应拒绝且不改变宠物状态", slot)
			}
		})
	}
	if len(cl.take()) != 0 {
		t.Error("非法格位不应触发宠物更新")
	}
	w.PetRide(id, -1)
	w.Do(func() {
		if w.players[id].pets.Ride != -1 {
			t.Error("-1 应仍可正常下骑")
		}
	})
}

// flushSaves 等存档队列把之前的存档写完。
func flushSaves(w *World) {
	done := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(done) } })
	<-done
}

// 护士的"宠物回复"（NPC_WindowHealerAllHeal）：宠物 HP 补满；宠物没受伤时说不必回复。
func TestNursePetHeal(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "WindowHealer", "")
	ene := petEnemy(t, g, 1)
	c, cl := besideNPC(t, w, db, "petnurse", n)
	id := int(c.ID)
	slot := givePet(t, w, id, ene, 5)
	w.Do(func() { w.players[id].pets.Pets[slot].HP = 1 })
	cl.take()
	w.Talk(id, n.id)
	win, _ := find[*proto.NpcWindow](cl.take())
	if win == nil {
		t.Fatal("应打开护士的选单")
	}
	w.NpcWindowReply(id, n.id, win.Seq, 0, "6")
	msgs := cl.take()
	p, _ := find[*proto.Pets](msgs)
	if done, _ := find[*proto.NpcWindow](msgs); p == nil || p.Pets[0].HP != p.Pets[0].MaxHp || done == nil || !strings.Contains(done.Text, "已经没问题了") {
		t.Fatalf("宠物应回复：%+v", msgs)
	}
}

// rules.petDeathLoss：宠物倒下扣掉相当于升几级的成长（每项 (成长率 + 2.5) × 档次倍率中间值 × 倍数，不低于 1）；0 不扣。
func TestPetDeathLoss(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "loser", 30, 100)
	id := int(c.ID)
	p := &Pet{Name: "小龙", Level: 20, Vital: 5000, Str: 4000, Tgh: 3000, Dex: 2, Alloc: [4]int{120, 100, 80, 60}, Rank: 2}
	w.Do(func() { w.petDeathLoss(w.players[id], p) })
	if p.Vital != 5000 || p.Str != 4000 {
		t.Fatalf("petDeathLoss 为 0 时不该扣：%+v", p)
	}
	w.Rules.PetDeathLoss = 2
	w.Do(func() { w.petDeathLoss(w.players[id], p) })
	f := float64(490+540) / 2 * 0.01
	want := func(v, grow int) int { return v - int((float64(grow)+2.5)*f*2) }
	if p.Vital != want(5000, 120) || p.Str != want(4000, 100) || p.Tgh != want(3000, 80) || p.Dex != 1 {
		t.Fatalf("扣的量不对：%+v（想要 体 %d 腕 %d 耐 %d 敏 1）", p, want(5000, 120), want(4000, 100), want(3000, 80))
	}
	got := false
	for _, m := range cl.take() {
		if c, ok := m.(*proto.ChatMsg); ok && strings.Contains(c.Text, "成长减少") {
			got = true
		}
	}
	if !got {
		t.Fatal("应提示成长减少")
	}
}

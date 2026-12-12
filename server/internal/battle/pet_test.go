package battle

import (
	"fmt"
	"slices"
	"testing"

	"sa/server/internal/data"
)

func pet(slot, loyalty int) *Fighter {
	d := Derive(1000, 1000, 1000, 1000)
	f := &Fighter{Slot: slot, Name: "pet", Level: 1, HP: d.HP, MaxHP: d.HP, Atk: d.Atk, Def: d.Def, Quick: d.Quick,
		Pet: true, Loyalty: loyalty, Base: [4]float64{1000, 1000, 1000, 1000}}
	f.Skills[0] = &data.Skill{ID: 1, Name: "攻击", Func: "PETSKILL_NormalAttack", Field: 1, Target: 6}
	return f
}

func foe(slot int) *Fighter {
	d := Derive(500, 100, 100, 100)
	return &Fighter{Slot: slot, Name: "e", Level: 1, HP: d.HP, MaxHP: d.HP, Atk: 1, Def: d.Def, Quick: d.Quick,
		Tactics: "gu:1", Base: [4]float64{500, 100, 100, 100}}
}

// 忠诚度 80 以上一定听话；不到 10 的宠物会打主人或逃走。
func TestPetLoyalCheck(t *testing.T) {
	b := New(rnd(1))
	b.Add(player(0))
	b.Add(pet(5, 100))
	b.Add(foe(15))
	for i := 0; i < 50; i++ {
		var ev []Event
		c, ok := b.loyalCheck(b.F[5], Command{Kind: Attack, Target: 15}, &ev)
		if !ok || len(ev) != 0 || c.Target != 15 {
			t.Fatalf("忠诚度 100 应听话：%+v %+v", c, ev)
		}
	}
	b.F[5].Loyalty = 0
	owner, leave := 0, 0
	for i := 0; i < 200; i++ {
		b.F[5].Escaped = false
		var ev []Event
		c, ok := b.loyalCheck(b.F[5], Command{Kind: Attack, Target: 15}, &ev)
		if len(ev) == 0 || ev[0].Kind != Disobey {
			t.Fatal("不听话时先送出 Disobey")
		}
		switch {
		case !ok:
			leave++
			if !b.F[5].Escaped || ev[len(ev)-1].Kind != Leave {
				t.Fatal("逃走的宠物离开战场")
			}
		case c.Kind == Attack && c.Target == 0:
			owner++
		default:
			t.Fatalf("忠诚度 0 只会打主人或逃走：%+v", c)
		}
	}
	// 60% 打主人、40% 逃走
	if owner < 90 || leave < 50 {
		t.Errorf("打主人 %d 次、逃走 %d 次", owner, leave)
	}
	// 没有技能的宠物不听话时什么也不做
	b.F[5].Escaped = false
	b.F[5].Skills = [7]*data.Skill{}
	b.F[5].Loyalty = 0
	var ev []Event
	if c, ok := b.loyalCheck(b.F[5], Command{Kind: Attack, Target: 15}, &ev); !ok || c.Kind != None {
		t.Errorf("没有技能的宠物不听话时不行动：%+v", c)
	}
}

// 主人逃走时宠物跟着离开；打自己的宠物忠诚度下降。
func TestPetEscapeWithOwner(t *testing.T) {
	for seed := uint64(1); seed < 50; seed++ {
		b := New(rnd(seed))
		p := player(0)
		p.Luck = 5 // 运气 5 的逃跑机率 95%
		b.Add(p)
		b.Add(pet(5, 100))
		b.Add(foe(15))
		b.Resolve(map[int]Command{0: {Kind: Escape}, 5: {Kind: Guard}})
		if p.Escaped {
			if b.F[5].Alive() {
				t.Fatal("主人逃走时宠物也要离开")
			}
			return
		}
	}
	t.Fatal("一直逃不掉")
}

func TestSekkan(t *testing.T) {
	b := New(rnd(3))
	b.Add(player(0))
	b.Add(pet(5, 100))
	b.Add(foe(15))
	b.attackOnce(b.F[0], b.F[5], attackOpts{}, false)
	if b.F[5].AIDelta != aiFixSekkan {
		t.Errorf("主人打自己的宠物，忠诚度变动 %d", b.F[5].AIDelta)
	}
}

// 捕获机率（BATTLE_CaptureCheck）：HP 越少越好抓，最多 99%。
func TestCaptureRate(t *testing.T) {
	a := player(0)
	a.Charm, a.Level, a.Luck = 60, 10, 1
	d := foe(15)
	d.Level, d.Seed = 5, &PetSeed{Capture: true, Get: 11}
	New(rnd(1)).Add(a)
	full := CaptureRate(a, d)
	d.HP = 1
	low := CaptureRate(a, d)
	if low <= full || low > 99 {
		t.Errorf("HP 越少越好抓：满血 %v、剩 1 %v", full, low)
	}
	// (10 − 1/MaxHP + 10/2 − 5/2 + 敏捷差/15 + 11 + 1) × 60 / 50
	want := (10 - 1.0/float64(d.MaxHP) + 5 - 2.5 + float64(a.FixQuick)/15 - float64(d.FixQuick)/15 + 12) * 60 / 50
	if low != want {
		t.Errorf("机率应为 %v，实际 %v", want, low)
	}
	d.Seed.Capture = false
	if CaptureRate(a, d) != 0 {
		t.Error("不能捕获的敌人机率为 0")
	}
}

func TestFivePetMetamo(t *testing.T) {
	b := fivePetBattle()
	b.F[9].Sprite = 101001
	var events []Event
	b.battleMetamo(b.F[0], Command{Target: 9}, &events, 60, true)
	if b.F[0].Sprite != 101001 || len(events) != 1 || !events[0].Consume || events[0].Target != 9 {
		t.Fatalf("could not transform to extra pet: %+v", events)
	}
	other := 4
	b.F[9].OwnerSlot = &other
	events = nil
	b.battleMetamo(b.F[0], Command{Target: 9}, &events, 60, true)
	if len(events) != 1 || events[0].Consume {
		t.Error("transformed into another owner's pet")
	}
}

func fivePetBattle() *Battle {
	b := New(rnd(19))
	b.PetLimit = 5
	p := player(0)
	p.HP, p.MaxHP, p.Atk, p.Quick = 10000, 10000, 1, 1000
	b.Add(p)
	for slot := 5; slot < 10; slot++ {
		f := pet(slot, 100)
		owner := 0
		f.OwnerSlot, f.PetSlot = &owner, slot-5
		f.HP, f.MaxHP, f.Quick = 10000, 10000, 10
		b.Add(f)
	}
	e := foe(15)
	e.HP, e.MaxHP, e.Def = 10000, 10000, 1000
	b.Add(e)
	return b
}

func TestExplicitPetOwnership(t *testing.T) {
	b := fivePetBattle()
	p := b.F[9]
	p.Loyalty = 0
	ownerHits := 0
	for i := 0; i < 50; i++ {
		p.Escaped = false
		var events []Event
		c, ok := b.loyalCheck(p, Command{Kind: Attack, Target: 15}, &events)
		if ok {
			if c.Target != 0 {
				t.Fatalf("disobey attacked geometry owner: %+v", c)
			}
			ownerHits++
		}
	}
	if ownerHits == 0 {
		t.Fatal("no owner attacks observed")
	}
	p.Escaped, p.Loyalty = false, 100
	b.attackOnce(b.F[0], p, attackOpts{}, false)
	if p.AIDelta != aiFixSekkan {
		t.Error("punishment missed additional pet")
	}
	b.Add(player(4))
	b.attackOnce(b.F[4], p, attackOpts{}, false)
	if p.AIDelta != aiFixSekkan {
		t.Error("geometrically paired stranger punished pet")
	}

	// 多只忠犬只由一个有效守护者挡伤；首只失效时选择下一只。
	s := &data.Skill{Func: "PETSKILL_Guardian", Option: "COM:防御"}
	b.setup(b.F[8], Command{Kind: Attack, Skill: s})
	b.setup(b.F[9], Command{Kind: Attack, Skill: s})
	b.F[8].HP = 0
	b.F[0].guard = true
	hp := b.F[5].HP
	ev, _ := b.attackOnce(b.F[15], b.F[0], attackOpts{}, false)
	if ev.Guardian != 9 || b.F[5].HP != hp {
		t.Errorf("guardian selection: %+v", ev)
	}

	b.guardian = map[int][]*Fighter{}
	b.F[0].guard, b.F[9].guard = true, true
	var events []Event
	b.regret(b.F[15], Command{Target: 9, Skill: &data.Skill{Func: "PETSKILL_Regret"}}, attackOpts{}, &events)
	if len(events) != 2 || events[1].Target != 0 {
		t.Fatalf("regret must hit actual owner: %+v", events)
	}
	// 没有显式归属的野怪仍按原版前后排配对。
	b.Add(foe(14))
	b.Add(foe(19))
	events = nil
	b.regret(b.F[0], Command{Target: 19, Skill: &data.Skill{Func: "PETSKILL_Regret"}}, attackOpts{}, &events)
	if len(events) != 2 || events[1].Target != 14 {
		t.Fatal("enemy row pairing changed")
	}
}

func TestFivePetOwnerDeparture(t *testing.T) {
	for _, mode := range []string{"escape", "flee", "fly", "death"} {
		t.Run(mode, func(t *testing.T) {
			b := fivePetBattle()
			var ev []Event
			switch mode {
			case "escape":
				b.PvP = true
				ev = b.Resolve(map[int]Command{0: {Kind: Escape}})
			case "flee":
				b.flee(b.F[0], &ev)
			case "fly":
				b.F[0].MaxHP, b.F[0].HP, b.F[0].guard = 10, 10, true
				b.F[15].Atk = 99999
				b.attackOnce(b.F[15], b.F[0], attackOpts{}, false)
				if !b.F[0].Flown {
					t.Fatal("owner was not flown")
				}
			case "death":
				b.F[0].HP = 0
				ev = b.Resolve(map[int]Command{9: {Kind: Guard}})
			}
			for slot := 5; slot < 10; slot++ {
				if b.F[slot].Escaped != (mode != "death") {
					t.Errorf("pet %d departure mismatch", slot)
				}
			}
			if mode == "death" {
				found := false
				for _, x := range ev {
					found = found || x.Actor == 9 && x.Kind == Guard
				}
				if !found {
					t.Error("living pet cannot act after ordinary owner death")
				}
			} else if over, win := b.Over(); !over || win != 1 {
				t.Error("owner departure failed to end battle")
			}
		})
	}
	b := fivePetBattle()
	var ev []Event
	b.flee(b.F[8], &ev)
	if !b.F[8].Escaped || b.F[0].Escaped || b.F[9].Escaped {
		t.Error("one pet flee affected siblings")
	}
}

func TestPetSwapRevalidation(t *testing.T) {
	for _, invalid := range []string{"duplicate", "dead", "other owner", "target", "callback"} {
		t.Run(invalid, func(t *testing.T) {
			b := fivePetBattle()
			old := b.F[9]
			next := pet(9, 100)
			owner := 0
			next.OwnerSlot, next.PetSlot = &owner, 4
			b.F[8] = nil
			c := Command{Kind: PetSwap, Target: 9, Swap: next}
			switch invalid {
			case "dead":
				next.PetSlot, next.HP = 3, 0
			case "other owner":
				owner = 1
			case "target":
				c.Target = 1
			case "callback":
				next.PetSlot = 3
				b.CanSwap = func(*Fighter, *Fighter) bool { return false }
			}
			var ev []Event
			b.petSwap(b.F[0], c, &ev)
			if b.F[9] != old || len(b.Recalled) != 0 || len(ev) != 0 {
				t.Error("invalid swap recalled old pet")
			}
		})
	}
	b := fivePetBattle()
	b.F[8] = nil
	next := pet(8, 100)
	owner := 0
	next.OwnerSlot, next.PetSlot = &owner, 3
	ev := b.Resolve(map[int]Command{0: {Kind: PetSwap, Target: 9, Swap: next}, 9: {Kind: Attack, Target: 15}})
	out := false
	for _, x := range ev {
		if x.Kind == PetOut {
			out = x.Target == 9 && x.OwnerSlot == 0 && x.PetSlot == 3
		}
		if x.Actor == 9 {
			t.Error("replacement acted in entry turn")
		}
	}
	if !out || b.F[9] != next {
		t.Error("valid swap did not emit mapping")
	}
	b = fivePetBattle()
	b.PetLimit = 1
	var events []Event
	b.petSwap(b.F[0], Command{Kind: PetSwap, Target: -1}, &events)
	if b.F[5] != nil || b.F[9] == nil {
		t.Error("normal default recall target changed")
	}
}

func TestPetPositions(t *testing.T) {
	b := New(rnd(1))
	if b.PetLimit != 1 {
		t.Fatalf("new battle pet limit = %d, want 1", b.PetLimit)
	}
	for _, tc := range []struct {
		name  string
		limit int
		pvp   bool
		want  map[int][]int
	}{
		{"solo", 5, false, map[int][]int{0: {5, 6, 7, 8, 9}}},
		{"pair", 4, false, map[int][]int{0: {5, 7, 9, 3}, 1: {6, 8, 2, 4}}},
		{"normal", 1, false, nil},
		{"pvp", 1, true, nil},
		{"pvp ignores multi-pet limit", 4, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.PetLimit, b.PvP = tc.limit, tc.pvp
			occupied := map[int]bool{}
			if tc.name == "pair" {
				occupied[0], occupied[1] = true, true
			}
			for owner := -1; owner <= Slots; owner++ {
				want := tc.want[owner]
				if tc.want == nil && owner >= 0 && owner < Slots && owner%SideOffset < 5 {
					want = []int{owner + 5}
				}
				got := b.PetPositions(owner)
				if !slices.Equal(got, want) {
					t.Errorf("owner %d positions = %v, want %v", owner, got, want)
				}
				if tc.name == "pair" {
					for _, slot := range got {
						if slot < 0 || slot >= SideOffset || occupied[slot] {
							t.Errorf("owner %d conflicts at slot %d", owner, slot)
						}
						occupied[slot] = true
					}
				}
			}
			if tc.name == "pair" {
				for slot := 0; slot < SideOffset; slot++ {
					if !occupied[slot] {
						t.Errorf("pair formation left slot %d unassigned", slot)
					}
				}
			}
		})
	}
}

func fourPetPairBattle() *Battle {
	b := New(rnd(19))
	b.PetLimit = 4
	for owner, positions := range [][]int{{5, 7, 9, 3}, {6, 8, 2, 4}} {
		p := player(owner)
		p.HP, p.MaxHP, p.Quick = 10000, 10000, 1000
		b.Add(p)
		for bag, slot := range positions {
			f := pet(slot, 100)
			id := owner
			f.OwnerSlot, f.PetSlot = &id, 20+bag
			f.HP, f.MaxHP, f.Quick = 10000, 10000, 10
			b.Add(f)
		}
	}
	e := foe(15)
	e.HP, e.MaxHP, e.Def = 10000, 10000, 1000
	b.Add(e)
	return b
}

func TestFourPetPairLowSlotSwap(t *testing.T) {
	for owner, slot := range []int{3, 2} {
		t.Run(fmt.Sprint(owner), func(t *testing.T) {
			b := fourPetPairBattle()
			old := b.F[slot]
			var events []Event
			b.petSwap(b.F[owner], Command{Kind: PetSwap, Target: slot}, &events)
			if b.F[slot] != nil || len(b.Recalled) != 1 || b.Recalled[0] != old || len(events) != 1 || events[0].Kind != PetIn || events[0].Target != slot {
				t.Fatalf("low-slot recall failed: %+v", events)
			}
			next := pet(slot, 100)
			next.OwnerSlot, next.PetSlot = &owner, 19
			events = b.Resolve(map[int]Command{
				owner: {Kind: PetSwap, Target: slot, Swap: next},
				slot:  {Kind: Guard},
			})
			out := false
			for _, ev := range events {
				if ev.Kind == PetOut {
					out = ev.Actor == owner && ev.Target == slot && ev.OwnerSlot == owner && ev.PetSlot == 19
				}
				if ev.Actor == slot {
					t.Error("new low-slot pet acted in entry turn")
				}
			}
			if !out || b.F[slot] != next || b.PetLimit != 4 {
				t.Fatalf("low-slot summon failed: %+v", events)
			}
			for _, teammateSlot := range b.PetPositions(1 - owner) {
				if !b.F[teammateSlot].OwnedBy(1 - owner) {
					t.Errorf("swap changed teammate slot %d", teammateSlot)
				}
			}
		})
	}
}

func TestFourPetPairSwapRejectsUnreservedSlots(t *testing.T) {
	for owner := 0; owner < 2; owner++ {
		for _, empty := range []bool{false, true} {
			t.Run(fmt.Sprintf("owner%d/empty%v", owner, empty), func(t *testing.T) {
				b := fourPetPairBattle()
				if empty {
					for _, slot := range b.PetPositions(1 - owner) {
						b.F[slot] = nil
					}
				}
				before := b.F
				next := pet(0, 100)
				next.OwnerSlot, next.PetSlot = &owner, 19 // 第五候补，未在场。
				for target := -1; target <= Slots; target++ {
					if slices.Contains(b.PetPositions(owner), target) {
						continue
					}
					for _, swap := range []*Fighter{nil, next} {
						var events []Event
						b.petSwap(b.F[owner], Command{Kind: PetSwap, Target: target, Swap: swap}, &events)
						if b.F != before || len(b.Recalled) != 0 || len(events) != 0 {
							t.Fatalf("owner %d used unreserved slot %d (empty=%v): %+v", owner, target, empty, events)
						}
					}
				}
				other := 1 - owner
				next.OwnerSlot = &other
				var events []Event
				b.petSwap(b.F[owner], Command{Kind: PetSwap, Target: b.PetPositions(owner)[0], Swap: next}, &events)
				if b.F != before || len(events) != 0 || len(b.Recalled) != 0 {
					t.Error("another owner's pet replaced own pet")
				}
			})
		}
	}
}

func TestFourPetPairOwnerDeparture(t *testing.T) {
	for owner := 0; owner < 2; owner++ {
		t.Run(fmt.Sprint(owner), func(t *testing.T) {
			b := fourPetPairBattle()
			var events []Event
			b.flee(b.F[owner], &events)
			for petOwner := 0; petOwner < 2; petOwner++ {
				for _, slot := range b.PetPositions(petOwner) {
					if b.F[slot].Escaped != (petOwner == owner) {
						t.Errorf("owner %d departure affected slot %d incorrectly", owner, slot)
					}
				}
			}
			if over, _ := b.Over(); over || b.PetLimit != 4 {
				t.Error("one departure ended or reconfigured pair battle")
			}
		})
	}
}

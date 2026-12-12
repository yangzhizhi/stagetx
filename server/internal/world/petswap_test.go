package world

import (
	"fmt"
	"testing"

	"sa/server/internal/data"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestPetSkillTargetOwnership(t *testing.T) {
	for _, side := range []int{0, 1} {
		for _, offset := range []int{5, 9} {
			owner := side * battle.SideOffset
			pet := &battle.Fighter{Slot: owner + offset, Pet: true, OwnerSlot: &owner, HP: 1}
			b := &battle.Battle{}
			b.F[owner] = &battle.Fighter{Slot: owner, Player: true, HP: 1}
			b.F[pet.Slot] = pet
			b.F[owner+1] = &battle.Fighter{Slot: owner + 1, Player: true, HP: 1}
			b.F[owner+6] = &battle.Fighter{Slot: owner + 6, Pet: true, OwnerSlot: &owner, HP: 1}
			foe := (1 - side) * battle.SideOffset
			b.F[foe] = &battle.Fighter{Slot: foe, Player: true, HP: 1}
			for _, tc := range []struct {
				kind, target int
				valid        bool
			}{
				{7, owner, false}, {7, pet.Slot, false}, {7, owner + 1, true}, {7, owner + 6, true}, {7, foe, true},
				{6, owner, true}, {6, pet.Slot, false}, {5, pet.Slot, true}, {5, owner, false},
				{2, 20 + side, true}, {2, owner, false}, {3, 21 - side, true}, {3, foe, false}, {4, 22, true},
			} {
				if got := petSkillTargetValid(b, pet, &data.Skill{Target: tc.kind}, tc.target); got != tc.valid {
					t.Errorf("owner=%d pet=%d kind=%d target=%d: got %v, want %v", owner, pet.Slot, tc.kind, tc.target, got, tc.valid)
				}
			}
		}
	}
}

// 战斗中换宠物（"S|n"，BATTLE_PetIn / PetOut）：收回在场的宠物、叫出另一只，新宠物下回合才行动；"S|-1" 只收回；倒下的叫不出来。
func TestPetSwap(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "swapper", 20, 100)
	id := int(c.ID)
	a := givePet(t, w, id, ene, 10)
	b := givePet(t, w, id, ene, 12)
	dead := givePet(t, w, id, ene, 5)
	w.PetState(id, a, "battle")
	w.Do(func() {
		e := w.players[id]
		for _, p := range e.pets.Pets {
			if p != nil {
				p.VariableAI = 100 * 100
			}
		}
		e.pets.Pets[dead].HP = 0
		en := enemyFighter(w, ene, 1, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, nil)
		e.fight.b.F[5].HP = 3 // 收回时 HP 要写回
	})
	cl.take()
	turn := func() *proto.BattleTurn {
		t.Helper()
		tu, ok := find[*proto.BattleTurn](cl.take())
		if !ok {
			t.Fatal("应结算")
		}
		return tu
	}
	w.BattleCommand(id, "pet", 5, b)
	w.BattlePetCommand(id, 5, -1, -1)
	tu := turn()
	var in, out *proto.BattleEvent
	for i, ev := range tu.Events {
		switch ev.Kind {
		case "petin":
			in = &tu.Events[i]
		case "petout":
			out = &tu.Events[i]
		case "none", "guard", "attack":
			if ev.Actor == 5 && out != nil {
				t.Error("新叫出的宠物这回合不应行动")
			}
		}
	}
	if in == nil || out == nil || out.Target != 5 || out.Level != 12 || out.Sprite == 0 || out.MaxHp <= 0 {
		t.Fatalf("应收回再叫出：%+v %+v", in, out)
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight.pets[5].bag != b || e.pets.Battle != a || e.fight.b.F[5].Level != 12 {
			t.Errorf("应换成第 %d 格且不改主战配置：%+v %d", b, e.fight.pets[5], e.pets.Battle)
		}
		if e.pets.Pets[a].HP != 3 {
			t.Errorf("收回的宠物 HP 应写回：%d", e.pets.Pets[a].HP)
		}
	})
	// 新宠物下回合要下指令才结算
	w.BattleCommand(id, "guard", -1, -1)
	if _, ok := find[*proto.BattleTurn](cl.take()); ok {
		t.Fatal("新宠物还没下指令，不应结算")
	}
	w.BattlePetCommand(id, 5, -1, -1)
	turn()
	// 无效替换不能先收回旧宠，也不占用人物指令。
	w.BattleCommand(id, "pet", 5, dead)
	w.Do(func() {
		e := w.players[id]
		if e.fight.cmd != nil || e.fight.b.F[5] == nil || e.fight.pets[5].bag != b {
			t.Error("无效换宠不应影响在场宠物")
		}
	})
	w.BattleCommand(id, "pet", 5, -1)
	w.BattlePetCommand(id, 5, -1, -1)
	tu = turn()
	for _, ev := range tu.Events {
		if ev.Kind == "petout" {
			t.Error("倒下的宠物不应叫出来")
		}
	}
	w.Do(func() {
		e := w.players[id]
		if len(e.fight.pets) != 0 || e.pets.Battle != a || e.fight.b.F[5] != nil {
			t.Errorf("应只收回且保留配置：%+v %d", e.fight.pets, e.pets.Battle)
		}
	})
	// 没有宠物时只等人的指令
	w.BattleCommand(id, "guard", -1, -1)
	turn()
}

func TestSoloPetEquipmentMetamoAndSpeed(t *testing.T) {
	w, id, cl := multiPetFixture(t, 5, 0, nil)
	w.Do(func() {
		e, ft := w.players[id], w.players[id].fight
		var claw *data.ItemDef
		for _, def := range w.game.Items {
			if def.Durability > 100 && data.PetEquipSlot(def.Type) == data.PetSlotClaw && (claw == nil || def.ID < claw.ID) {
				claw = def
			}
		}
		if claw == nil {
			t.Fatal("test requires pet claw equipment")
		}
		for _, p := range e.pets.Pets {
			if p == nil {
				continue
			}
			p.Items = make([]*Item, data.PetItemSlots)
			p.Items[data.PetSlotClaw] = &Item{ID: claw.ID, Dur: 100}
		}
		w.battleCrush(e, ft, ft.b.F[9], ft.b.F[15], 10)
		for bag, p := range e.pets.Pets {
			if p == nil {
				continue
			}
			want := 100
			if bag == 4 {
				want = 99
			}
			if p.item(data.PetSlotClaw).Dur != want {
				t.Errorf("equipment wear applied to wrong pet %d", bag)
			}
		}
		ft.b.F[9].Sprite = 101001
		ft.cmd = &battle.Command{Kind: battle.UseItem, Target: 9, ItemFunc: "ITEM_metamo", ItemArg: "60", ItemSlot: data.EquipSlots}
		w.resolveTurn(ft.room)
		if e.metamo == nil || e.metamo.sprite != 101001 {
			t.Errorf("extra pet transformation writeback: %+v", e.metamo)
		}
		w.Rules.BattleSpeed = 4
		w.sendBattleStart(e, ft.room.field, 0)
	})
	st, _ := find[*proto.BattleStart](cl.take())
	// fixture 的第一次开场仍是预设速度；再发送的开场必须沿用当前 4 倍规则。
	if st == nil {
		t.Fatal("missing initial start")
	}
	w.Do(func() { w.sendBattleStart(w.players[id], 0, 0) })
	st, _ = find[*proto.BattleStart](cl.take())
	if st == nil || st.Speed != 400 || st.PetLimit != 5 {
		t.Fatalf("battle speed contract: %+v", st)
	}
}

func TestSoloPetCannotCommandOtherOwner(t *testing.T) {
	w, id, _ := multiPetFixture(t, 5, 0, nil)
	c, _ := petOwner(t, w, w.db, "opponent", 60, 100)
	otherID := int(c.ID)
	w.Do(func() {
		a, other := w.players[id], w.players[otherID]
		w.endBattle(a.fight.room, 1)
		other.pets.Pets[0] = &Pet{Name: "other pet", HP: 100, Vital: 3000, Str: 3000, Tgh: 3000, Dex: 3000, Level: 20}
		other.pets.Battle = 0
		if !w.startDuel(a, other) {
			t.Fatal("duel start failed")
		}
	})
	w.BattlePetCommand(id, 15, -1, -1)
	w.BattlePetCommand(otherID, 5, -1, -1)
	w.BattleCommand(id, "pet", 15, 1)
	w.Do(func() {
		a, other := w.players[id], w.players[otherID]
		if a.fight.pets[5].cmd != nil || other.fight.pets[15].cmd != nil || a.fight.cmd != nil {
			t.Error("cross-owner command accepted")
		}
		w.endBattle(a.fight.room, 0)
	})
}

func multiPetFixture(t *testing.T, n, main int, configure func(*entity)) (*World, int, *fakeClient) {
	t.Helper()
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "fivepets", 60, 100)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		for i := 0; i < n; i++ {
			e.pets.Pets[i] = &Pet{Name: fmt.Sprintf("pet%d", i), Level: 20 + i, HP: 300, Vital: 3000, Str: 3000, Tgh: 3000, Dex: 3000,
				Slot: 7, Skills: [7]int{-1, -1, -1, -1, -1, -1, -1}}
			e.pets.Standby |= 1 << i
		}
		e.pets.Battle = main
		if configure != nil {
			configure(e)
		}
		en := &battle.Fighter{Slot: 15, Name: "target", Level: 20, HP: 20000, MaxHP: 20000, Def: 1000, Quick: 1, Tactics: "gu:1", Exp: 100}
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		for _, p := range e.fight.pets {
			p.fighter.Skills[0] = &data.Skill{Name: "攻击", Func: "PETSKILL_NormalAttack", Target: 6}
			p.fighter.Skills[1] = &data.Skill{Name: "防御", Func: "PETSKILL_NormalGuard", Target: 0}
			p.fighter.Skills[2] = &data.Skill{Name: "地图专用", Field: 2, Target: 0}
		}
	})
	t.Cleanup(func() {
		w.Do(func() {
			if e := w.players[id]; e != nil && e.fight != nil && e.fight.room.timer != nil {
				e.fight.room.timer.Stop()
			}
		})
	})
	return w, id, cl
}

func TestSoloPetEntry(t *testing.T) {
	for _, tc := range []struct{ n, main int }{{0, -1}, {1, 0}, {5, 2}, {5, -1}} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			w, id, cl := multiPetFixture(t, tc.n, tc.main, nil)
			st, ok := find[*proto.BattleStart](cl.take())
			if !ok || st.PetLimit != 5 || st.MySlot != 0 || len(st.Fighters) != tc.n+2 {
				t.Fatalf("entry: %+v", st)
			}
			w.Do(func() {
				e := w.players[id]
				if e.pets.Battle != tc.main || e.pets.Standby != (1<<tc.n)-1 {
					t.Error("entry mutated pet configuration")
				}
				seen := map[int]bool{}
				for _, f := range st.Fighters {
					if f.Slot == 0 || f.Slot >= 10 {
						if f.OwnerSlot != -1 || f.PetSlot != -1 {
							t.Errorf("non-pet mapping: %+v", f)
						}
						continue
					}
					if f.OwnerSlot != 0 || f.PetSlot < 0 || f.PetSlot >= tc.n || seen[f.PetSlot] || f.Level != 20+f.PetSlot || e.fight.room.member(f.Slot) != e {
						t.Errorf("pet mapping: %+v", f)
					}
					seen[f.PetSlot] = true
				}
				if tc.main >= 0 && e.fight.pets[5].bag != tc.main {
					t.Error("main pet must enter first")
				}
			})
		})
	}
	t.Run("filter", func(t *testing.T) {
		w, id, _ := multiPetFixture(t, 5, 0, func(e *entity) {
			e.pets.Pets[0].Away = true
			e.pets.Pets[1].HP = 0
			e.pets.Ride = 2
			e.pets.Standby &^= 1 << 3
		})
		w.Do(func() {
			ft := w.players[id].fight
			if len(ft.pets) != 1 || ft.pets[5].bag != 4 {
				t.Fatalf("must exclude away, dead, riding, resting: %+v", ft.pets)
			}
		})
	})
	t.Run("duplicate", func(t *testing.T) {
		w, id, _ := multiPetFixture(t, 5, 0, func(e *entity) { e.pets.Pets[1] = e.pets.Pets[0] })
		w.Do(func() {
			if len(w.players[id].fight.pets) != 4 {
				t.Error("same pet entered twice")
			}
		})
	})
}

func TestSoloPetCommandsAndTimeout(t *testing.T) {
	w, id, cl := multiPetFixture(t, 5, 2, nil)
	cl.take()
	for _, cmd := range [][3]int{{0, 0, 15}, {10, 0, 15}, {-1, 0, 15}, {20, 0, 15}, {5, 2, 5}, {5, 6, 15}, {5, 9, 15}, {5, 0, 1}, {5, 0, 22}, {5, 0, 5}} {
		w.BattlePetCommand(id, cmd[0], cmd[1], cmd[2])
	}
	w.BattlePetCommand(id+999, 5, 0, 15)
	w.Do(func() {
		for _, p := range w.players[id].fight.pets {
			if p.cmd != nil {
				t.Error("invalid command was accepted")
			}
		}
	})
	w.BattleCommand(id, "guard", -1, -1)
	for slot := 5; slot < 9; slot++ {
		w.BattlePetCommand(id, slot, 1, slot)
	}
	w.BattlePetCommand(id, 5, 0, 15)
	w.Do(func() {
		if p := w.players[id].fight.pets[5]; p.cmd.Skill.Func != "PETSKILL_NormalGuard" {
			t.Error("duplicate command replaced the original")
		}
	})
	if _, ok := find[*proto.BattleTurn](cl.take()); ok {
		t.Fatal("resolved before all six commands")
	}
	w.BattlePetCommand(id, 9, 0, 15)
	tu, ok := find[*proto.BattleTurn](cl.take())
	if !ok {
		t.Fatal("six commands did not resolve")
	}
	seen := map[int]bool{}
	for _, ev := range tu.Events {
		seen[ev.Actor] = true
	}
	for _, slot := range []int{0, 5, 6, 7, 8, 9} {
		if !seen[slot] {
			t.Errorf("unit %d did not act", slot)
		}
	}
	// 超时路径：只有人物指令，其余宠物都是 None，不自动普攻。
	w.BattleCommand(id, "guard", -1, -1)
	w.Do(func() { w.resolveTurn(w.players[id].fight.room) })
	tu, ok = find[*proto.BattleTurn](cl.take())
	if !ok {
		t.Fatal("timeout did not resolve")
	}
	nones := 0
	for _, ev := range tu.Events {
		if ev.Actor >= 5 && ev.Actor < 10 {
			if ev.Kind != "none" {
				t.Errorf("timeout pet acted: %+v", ev)
			}
			nones++
		}
	}
	if nones != 5 {
		t.Fatalf("timeout None count = %d", nones)
	}
	w.Do(func() { w.players[id].fight.b.F[0].HP = 0 })
	for slot := 5; slot <= 9; slot++ {
		w.BattlePetCommand(id, slot, 0, 15)
	}
	if tu, ok = find[*proto.BattleTurn](cl.take()); !ok {
		t.Error("dead owner must not block living pets")
	}
}

func TestSoloPetRecallAndExperience(t *testing.T) {
	for _, share := range []bool{false, true} {
		t.Run(fmt.Sprint(share), func(t *testing.T) {
			w, id, cl := multiPetFixture(t, 5, 2, nil)
			w.Rules.ShareExp = share
			cl.take()
			w.Do(func() {
				ft := w.players[id].fight
				ft.pets[7].fighter.HP = 71
				ft.pets[7].fighter.AIDelta = 17
				ft.b.Add(&battle.Fighter{Slot: 16, Level: 20, Exp: 100})
				ft.b.F[16].KilledBy = 7
			})
			// 在场重复宠、错误目标、越界和死亡背包宠都不能先收回。
			for _, cmd := range [][2]int{{7, 0}, {0, 0}, {15, 0}, {999, 0}, {7, 99}, {-1, -1}, {-1, 0}} {
				w.BattleCommand(id, "pet", cmd[0], cmd[1])
			}
			w.Do(func() {
				if w.players[id].fight.cmd != nil {
					t.Error("invalid swap consumed command")
				}
			})
			w.BattleCommand(id, "pet", 7, -1)
			for slot := 5; slot < 10; slot++ {
				w.BattlePetCommand(id, slot, -1, -1)
			}
			w.Do(func() {
				e := w.players[id]
				if e.fight.pets[7] != nil || e.fight.b.F[7] != nil || len(e.fight.pets) != 4 || e.pets.Pets[1].HP != 71 || e.pets.Pets[1].VariableAI != 17 {
					t.Error("recall did not settle exactly one pet")
				}
				want := -1
				if share {
					want = 0
				}
				if e.fight.b.F[16].KilledBy != want {
					t.Error("recall kill credit was not detached")
				}
			})
			cl.take()
			w.BattleCommand(id, "pet", -1, 1)
			for _, slot := range []int{5, 6, 8, 9} {
				w.BattlePetCommand(id, slot, -1, -1)
			}
			tu, ok := find[*proto.BattleTurn](cl.take())
			if !ok {
				t.Fatal("re-entry did not resolve")
			}
			out := false
			for _, ev := range tu.Events {
				if ev.Actor == 7 {
					t.Error("new pet acted in entry turn")
				}
				if ev.Kind == "petout" {
					out = ev.Target == 7 && ev.OwnerSlot == 0 && ev.PetSlot == 1
				}
			}
			if !out {
				t.Error("missing explicit entry mapping")
			}
			w.Do(func() {
				e, ft := w.players[id], w.players[id].fight
				if len(ft.pets) != 5 || e.pets.Battle != 2 || e.pets.Standby != 31 {
					t.Error("entry mutated configuration")
				}
				if len(petKills(ft, 7)) != 0 {
					t.Error("new entry inherited kills")
				}
				charExp, exps, _ := w.battleExp(e, ft)
				if share && (charExp <= 0 || exps[7] != charExp) {
					t.Error("recalled kills must join shared pool")
				}
				if !share && (charExp != 0 || exps[7] != 0) {
					t.Error("independent kills inherited")
				}
				w.endBattle(ft.room, 0)
				if e.pets.Pets[1].VariableAI != 17 {
					t.Error("recalled loyalty settled twice")
				}
			})
		})
	}
}

func TestSoloPetSettlement(t *testing.T) {
	for _, share := range []bool{false, true} {
		t.Run(fmt.Sprint(share), func(t *testing.T) {
			w, id, cl := multiPetFixture(t, 5, -1, nil)
			w.Rules.ShareExp = share
			w.Rules.PetDeathLoss = 1
			cl.take()
			want := map[int]int{}
			w.Do(func() {
				e, ft := w.players[id], w.players[id].fight
				e.char.Level, ft.b.F[0].Level, ft.b.F[0].HP = 1, 1, 0
				for slot := 5; slot < 10; slot++ {
					ft.b.F[slot].HP = 70 + slot
					ft.b.F[slot].AIDelta = 11
					ft.b.F[slot].Mag.AtkExp[0] = 123
					ft.b.Add(&battle.Fighter{Slot: slot + 10, Level: 25, Exp: 100})
					ft.b.F[slot+10].KilledBy = slot
				}
				ft.b.F[5].HP = 0
				// 人物与最低等级宠物都倒下，共享按存活的 21 级宠物算。
				for slot := 6; slot < 10; slot++ {
					if share {
						want[slot] = e.addExp.boost(w.Rules.scaleExp(5 * battle.KillExp(100, 21, 25)))
					} else {
						want[slot] = e.addExp.boost(w.Rules.scaleExp(battle.KillExp(100, slot+15, 25)))
					}
				}
				w.endBattle(ft.room, 0)
				for bag, p := range e.pets.Pets {
					if bag == 0 {
						if p.HP != 1 || p.Vital >= 3000 || p.Exp != 0 {
							t.Errorf("dead pet settlement: %+v", p)
						}
					} else if p.HP != 75+bag || p.Exp != want[5+bag] || p.Vital != 3000 {
						t.Errorf("pet %d HP/experience: %+v, want %d", bag, p, want[5+bag])
					}
					if p.Mag.AtkExp[0] != 123 {
						t.Error("pet magic proficiency not retained")
					}
					delta := 11 + battle.AIFixPetGoldWin + battle.AIFixPlayerDead/2
					if bag == 0 {
						delta += battle.AIFixPetDead / 2
					}
					if p.VariableAI != delta {
						t.Errorf("pet %d loyalty = %d, want %d", bag, p.VariableAI, delta)
					}
				}
			})
			end, ok := find[*proto.BattleEnd](cl.take())
			if !ok || len(end.Pets) != 4 || end.Exp != 0 {
				t.Fatalf("settlement result: %+v", end)
			}
		})
	}
}

func TestSoloPetDepartures(t *testing.T) {
	for _, kind := range []string{"leave", "flee", "fly", "escape", "disconnect", "timeout"} {
		t.Run(kind, func(t *testing.T) {
			w, id, cl := multiPetFixture(t, 5, 0, nil)
			cl.take()
			w.Do(func() {
				e, ft := w.players[id], w.players[id].fight
				for _, p := range ft.pets {
					p.fighter.HP = 42
					p.fighter.AIDelta = 13
				}
				switch kind {
				case "leave", "flee", "fly":
					pf := ft.b.F[8]
					pf.Escaped = true
					ev := battle.Event{Actor: 8, Kind: battle.Kind(kind), Target: -1, Guardian: -1}
					if kind == "fly" {
						pf.HP, pf.Flown = 0, true
						ev = battle.Event{Actor: 15, Kind: battle.Attack, Target: 8, Guardian: -1, Fly: 2}
					}
					w.afterMemberTurn(e, []battle.Event{ev})
					if len(ft.pets) != 4 || ft.b.F[8] != nil {
						t.Error("individual departure removed wrong pets")
					}
					w.resolveTurn(ft.room)
					if len(ft.pets) != 4 {
						t.Error("departed pet was automatically replaced")
					}
					w.endBattle(ft.room, 1)
				case "escape":
					ft.b.F[0].Escaped = true
					if over, win := ft.b.Over(); !over || win != 1 {
						t.Error("owner escape must retract every pet before victory")
					}
					w.endBattle(ft.room, 1)
				case "disconnect":
					w.abandonBattle(e)
				case "timeout":
					w.battleTimeout(ft.room)
				}
				if e.fight != nil {
					t.Error("battle not ended")
				}
				for bag, p := range e.pets.Pets {
					hp, delta := 42, 13
					if kind == "fly" && bag == 3 {
						hp, delta = 1, 13+battle.AIFixPetUltimate
					}
					if p.HP != hp || p.VariableAI != delta {
						t.Errorf("pet %d settled incorrectly: hp %d loyalty %d", bag, p.HP, p.VariableAI)
					}
				}
				if e.pets.Battle != 0 || e.pets.Standby != 31 {
					t.Error("departure changed solo configuration")
				}
			})
		})
	}
}

var pairPetPositions = [2][4]int{{5, 7, 9, 3}, {6, 8, 2, 4}}
var pairPetBags = [5]int{23, 1, 7, 19, 22}

// 主战在高位 23，四只待命按背包升序入场，最后一只 22 留作候补。
func fourPetPairFixture(t *testing.T, configure func(int, *entity)) (*World, [2]int, [2]*fakeClient) {
	t.Helper()
	w, id, cl := multiPetFixture(t, 0, -1, nil)
	c, otherClient := petOwner(t, w, w.db, "fourpetfriend", 60, 100)
	ids, clients := [2]int{id, int(c.ID)}, [2]*fakeClient{cl, otherClient}
	var room *battleRoom
	w.Do(func() {
		w.endBattle(w.players[id].fight.room, 1)
		p := &party{}
		before := [2]string{}
		for owner, charID := range ids {
			e := w.players[charID]
			p.slots[owner], e.party = e, p
			e.pets.Battle, e.pets.Standby, e.pets.Ride = pairPetBags[0], 0, -1
			for i, bag := range pairPetBags {
				e.pets.Pets[bag] = &Pet{Name: fmt.Sprintf("owner%d-bag%d", owner, bag), Level: 20 + 10*owner + i,
					HP: 300, Vital: 3000, Str: 3000, Tgh: 3000, Dex: 3000, VariableAI: 10000, Mag: &battle.MagicSkill{},
					Slot: 7, Skills: [7]int{-1, -1, -1, -1, -1, -1, -1}}
				if i > 0 {
					e.pets.Standby |= 1 << bag
				}
			}
			if configure != nil {
				configure(owner, e)
			}
			before[owner] = e.pets.String()
		}
		for _, client := range clients {
			client.take()
		}
		en := &battle.Fighter{Slot: 15, Name: "pair target", Level: 35, HP: 20000, MaxHP: 20000, Def: 1000, Quick: 1, Tactics: "gu:1", Exp: 100}
		w.startBattleWith(w.players[id], []*battle.Fighter{en}, nil, func(string, []*entity) {})
		room = w.players[id].fight.room
		for owner, charID := range ids {
			e := w.players[charID]
			if e.pets.String() != before[owner] {
				t.Errorf("owner %d entry truncated or changed pet configuration", owner)
			}
			for _, p := range e.fight.pets {
				p.fighter.Skills[0] = &data.Skill{Name: "攻击", Func: "PETSKILL_NormalAttack", Target: 6}
				p.fighter.Skills[1] = &data.Skill{Name: "防御", Func: "PETSKILL_NormalGuard", Target: 0}
			}
		}
	})
	t.Cleanup(func() {
		w.Do(func() {
			if room.timer != nil {
				room.timer.Stop()
			}
		})
	})
	return w, ids, clients
}

func TestFourPetPairEntry(t *testing.T) {
	w, ids, clients := fourPetPairFixture(t, nil)
	for owner, client := range clients {
		st, ok := find[*proto.BattleStart](client.take())
		if !ok || st.PetLimit != 4 || st.MySlot != owner || len(st.Fighters) != 11 {
			t.Fatalf("owner %d start: %+v", owner, st)
		}
		seen := map[int]bool{}
		for _, f := range st.Fighters {
			if seen[f.Slot] {
				t.Errorf("duplicate battle position %d", f.Slot)
			}
			seen[f.Slot] = true
		}
		for slot := 0; slot < 10; slot++ {
			if !seen[slot] {
				t.Errorf("missing player-side position %d", slot)
			}
		}
		w.Do(func() {
			room := w.players[ids[owner]].fight.room
			if room.b.PetLimit != 4 || len(room.members) != 2 {
				t.Error("pair did not select four-pet mode")
			}
			for petOwner, positions := range pairPetPositions {
				e := w.players[ids[petOwner]]
				if len(e.fight.pets) != 4 || e.pets.Battle != 23 || e.pets.Standby != (1<<1|1<<7|1<<19|1<<22) {
					t.Errorf("owner %d pet count/configuration changed", petOwner)
				}
				for i, slot := range positions {
					entry := e.fight.petAt(slot)
					if entry == nil || entry.bag != pairPetBags[i] || room.member(slot) != e || !room.b.F[slot].OwnedBy(petOwner) {
						t.Errorf("owner %d position %d mapping: %+v", petOwner, slot, entry)
						continue
					}
					for _, f := range st.Fighters {
						if f.Slot == slot && (f.OwnerSlot != petOwner || f.PetSlot != entry.bag || f.Name != e.pets.Pets[entry.bag].Name || f.Level != 20+10*petOwner+i) {
							t.Errorf("incorrect high-bag/owner protocol mapping: %+v", f)
						}
					}
				}
				for _, entry := range e.fight.pets {
					if entry.bag == 22 {
						t.Error("fifth standby entered")
					}
				}
				if p := e.pets.Pets[22]; p == nil || p.HP != 300 || p.Exp != 0 {
					t.Errorf("reserve pet changed: %+v", p)
				}
			}
		})
	}
}

func TestFourPetPairFiltersDoNotLendSlots(t *testing.T) {
	for unavailable := 0; unavailable < 2; unavailable++ {
		for _, mode := range []string{"empty", "dead", "away", "ride", "mixed"} {
			t.Run(fmt.Sprintf("owner%d/%s", unavailable, mode), func(t *testing.T) {
				w, ids, _ := fourPetPairFixture(t, func(owner int, e *entity) {
					if owner != unavailable {
						return
					}
					for _, bag := range pairPetBags {
						switch mode {
						case "empty":
							e.pets.Pets[bag] = nil
						case "dead":
							e.pets.Pets[bag].HP = 0
						case "away":
							e.pets.Pets[bag].Away = true
						}
					}
					if mode == "ride" {
						e.pets.Ride, e.pets.Standby = 23, 0
					}
					if mode == "mixed" {
						e.pets.Pets[23].Away = true
						e.pets.Pets[1].HP = 0
						e.pets.Ride = 7
					}
				})
				fullOwner := 1 - unavailable
				w.BattleCommand(ids[fullOwner], "pet", -1, 22)
				for _, slot := range pairPetPositions[unavailable] {
					w.BattleCommand(ids[fullOwner], "pet", slot, 22)
				}
				w.Do(func() {
					missing, full := w.players[ids[unavailable]], w.players[ids[fullOwner]]
					want := 0
					if mode == "mixed" {
						want = 2
						for i, bag := range []int{19, 22} {
							p := missing.fight.pets[pairPetPositions[unavailable][i]]
							if p == nil || p.bag != bag {
								t.Errorf("filtered standby order = %+v, want bag %d", p, bag)
							}
						}
					}
					if len(missing.fight.pets) != want || len(full.fight.pets) != 4 || full.fight.cmd != nil || full.fight.b.PetLimit != 4 {
						t.Errorf("filtered owner has %d pets, full owner has %d; spare slots must never become fifth allowance", len(missing.fight.pets), len(full.fight.pets))
					}
					for _, slot := range pairPetPositions[fullOwner] {
						if !full.fight.b.F[slot].OwnedBy(fullOwner) {
							t.Errorf("full owner's slot %d moved", slot)
						}
					}
				})
			})
		}
	}
}

func TestFourPetPairCommandsWaitForEveryPet(t *testing.T) {
	w, ids, clients := fourPetPairFixture(t, nil)
	for _, client := range clients {
		client.take()
	}
	noTurn := func() {
		t.Helper()
		for owner, client := range clients {
			if _, ok := find[*proto.BattleTurn](client.take()); ok {
				t.Fatalf("owner %d received turn before all ten commands", owner)
			}
		}
	}
	for _, id := range ids {
		w.BattleCommand(id, "guard", -1, -1)
	}
	for owner, positions := range pairPetPositions {
		for _, slot := range positions[:3] {
			w.BattlePetCommand(ids[owner], slot, 1, slot)
			noTurn()
		}
	}
	w.BattlePetCommand(ids[0], 3, 1, 3)
	noTurn()                             // 队长四宠到齐，仍须等待另一人的第四宠。
	w.BattlePetCommand(ids[0], 5, 0, 15) // 重复指令不能覆盖第一次防御。
	w.BattlePetCommand(ids[1], 4, 1, 4)
	for owner, client := range clients {
		tu, ok := find[*proto.BattleTurn](client.take())
		if !ok {
			t.Fatalf("owner %d did not receive completed turn", owner)
		}
		guards := map[int]int{}
		for _, ev := range tu.Events {
			if ev.Actor >= 0 && ev.Actor < 10 {
				if ev.Kind != "guard" {
					t.Errorf("unit did not independently guard: %+v", ev)
				}
				guards[ev.Actor]++
			}
		}
		for slot := 0; slot < 10; slot++ {
			if guards[slot] != 1 {
				t.Errorf("unit %d guard events = %d, want 1", slot, guards[slot])
			}
		}
	}
}

func TestFourPetPairOwnershipAndLowSlotSwap(t *testing.T) {
	w, ids, clients := fourPetPairFixture(t, nil)
	lowSlots, recalledBags := [2]int{3, 2}, [2]int{19, 7}
	for _, client := range clients {
		client.take()
	}
	for owner, id := range ids {
		for _, slot := range pairPetPositions[1-owner] {
			w.BattlePetCommand(id, slot, 1, slot)
			w.BattleCommand(id, "pet", slot, -1)
			w.BattleCommand(id, "pet", slot, 22)
		}
		w.BattleCommand(id, "pet", -1, 22) // 自己四格已满，不能叫第五只。
	}
	w.Do(func() {
		for owner, id := range ids {
			ft := w.players[id].fight
			if ft.cmd != nil || len(ft.pets) != 4 {
				t.Error("invalid swap consumed player command or changed pets")
			}
			for _, p := range ft.pets {
				if p.cmd != nil {
					t.Error("teammate controlled pet command")
				}
			}
			ft.pets[lowSlots[owner]].fighter.HP = 70 + owner
			ft.pets[lowSlots[owner]].fighter.AIDelta = -13 - owner
		}
	})
	finishPets := func() {
		t.Helper()
		var slots [2][]int
		w.Do(func() {
			for owner, id := range ids {
				for slot := range w.players[id].fight.pets {
					slots[owner] = append(slots[owner], slot)
				}
			}
		})
		for owner, positions := range slots {
			for _, slot := range positions {
				w.BattlePetCommand(ids[owner], slot, -1, -1)
			}
		}
	}
	for owner, id := range ids {
		w.BattleCommand(id, "pet", lowSlots[owner], -1)
	}
	finishPets()
	for _, client := range clients {
		if _, ok := find[*proto.BattleTurn](client.take()); !ok {
			t.Fatal("low-slot recall did not resolve")
		}
	}
	w.Do(func() {
		for owner, id := range ids {
			e := w.players[id]
			ft := e.fight
			p := e.pets.Pets[recalledBags[owner]]
			if len(ft.pets) != 3 || ft.pets[lowSlots[owner]] != nil || ft.b.F[lowSlots[owner]] != nil || p.HP != 70+owner || p.VariableAI != 9987-owner {
				t.Errorf("owner %d low-slot recall settled wrong bag: %+v", owner, p)
			}
			if ft.room.member(lowSlots[owner]) != e {
				t.Error("empty reserved slot lost owner mapping")
			}
		}
	})
	// 两人都留下了空的低位，但不能抢占对方的空位，也不能对其收回。
	for owner, id := range ids {
		w.BattleCommand(id, "pet", lowSlots[1-owner], 22)
		w.BattleCommand(id, "pet", lowSlots[1-owner], -1)
	}
	w.Do(func() {
		for _, id := range ids {
			if w.players[id].fight.cmd != nil {
				t.Error("accepted teammate's empty reserved slot")
			}
		}
	})
	w.BattleCommand(ids[0], "pet", -1, 22) // 自动选自己的空位 3，不能选更小的对方空位 2。
	w.BattleCommand(ids[1], "pet", 2, 22)
	finishPets()
	for _, client := range clients {
		tu, ok := find[*proto.BattleTurn](client.take())
		if !ok {
			t.Fatal("low-slot reserve summon did not resolve")
		}
		outs := map[int]bool{}
		for _, ev := range tu.Events {
			if ev.Kind == "petout" {
				if ev.OwnerSlot < 0 || ev.OwnerSlot > 1 || ev.Actor != ev.OwnerSlot || ev.PetSlot != 22 || ev.Target != lowSlots[ev.OwnerSlot] {
					t.Errorf("reserve summon mapping: %+v", ev)
				} else {
					outs[ev.OwnerSlot] = true
				}
			}
			if ev.Actor == 2 || ev.Actor == 3 {
				t.Errorf("newly summoned low-slot pet acted: %+v", ev)
			}
		}
		if len(outs) != 2 {
			t.Errorf("summon events for %d owners, want 2", len(outs))
		}
	}
	for owner, id := range ids {
		w.BattleCommand(id, "pet", -1, recalledBags[owner])
	}
	w.Do(func() {
		for owner, id := range ids {
			e, ft := w.players[id], w.players[id].fight
			p := ft.petAt(lowSlots[owner])
			if len(ft.pets) != 4 || p == nil || p.bag != 22 || ft.cmd != nil || ft.b.PetLimit != 4 {
				t.Errorf("owner %d reserve replacement/fifth-pet limit failed: %+v", owner, p)
			}
			if e.pets.Battle != 23 || e.pets.Standby != (1<<1|1<<7|1<<19|1<<22) {
				t.Error("multi-pet recall/summon mutated persistent configuration")
			}
		}
	})
}

func TestFourPetPairExperienceOwnership(t *testing.T) {
	for _, share := range []bool{false, true} {
		t.Run(fmt.Sprint(share), func(t *testing.T) {
			w, ids, clients := fourPetPairFixture(t, nil)
			wantPets := [2]map[int]int{{}, {}}
			wantChar := [2]int{}
			for _, client := range clients {
				client.take()
			}
			w.Do(func() {
				w.Rules.ShareExp = share
				room := w.players[ids[0]].fight.room
				for slot := battle.SideOffset; slot < battle.Slots; slot++ {
					room.b.F[slot] = nil
				}
				// 每人四宠各击杀一只，双方奖励基数不同；共享也只能汇总自己名下的击杀。
				for owner, positions := range pairPetPositions {
					for i, slot := range positions {
						enemySlot := 10 + owner*4 + i
						room.b.Add(&battle.Fighter{Slot: enemySlot, Level: 35, Exp: 100 * (owner + 1)})
						room.b.F[enemySlot].KilledBy = slot
					}
				}
				for owner, id := range ids {
					e, ft := w.players[id], w.players[id].fight
					shared := e.addExp.boost(w.Rules.scaleExp(4 * battle.KillExp(100*(owner+1), 20+owner*10, 35)))
					if share {
						wantChar[owner] = shared
					}
					charExp, petExp, _ := w.battleExp(e, ft)
					if charExp != wantChar[owner] || len(petExp) != 4 {
						t.Errorf("owner %d character/pet experience = %d/%v", owner, charExp, petExp)
					}
					for i, slot := range pairPetPositions[owner] {
						want := e.addExp.boost(w.Rules.scaleExp(battle.KillExp(100*(owner+1), 20+owner*10+i, 35)))
						if share {
							want = shared
						}
						wantPets[owner][pairPetBags[i]] = want
						if want <= 0 || petExp[slot] != want {
							t.Errorf("owner %d slot %d experience = %d, want %d", owner, slot, petExp[slot], want)
						}
					}
				}
				w.endBattle(room, 0)
				for owner, id := range ids {
					e := w.players[id]
					for _, bag := range pairPetBags {
						if p := e.pets.Pets[bag]; p.Exp != wantPets[owner][bag] {
							t.Errorf("owner %d bag %d settled experience = %d, want %d", owner, bag, p.Exp, wantPets[owner][bag])
						}
					}
					if p := e.pets.Pets[22]; p.HP != 300 || p.VariableAI != 10000 {
						t.Error("non-participating reserve was settled")
					}
				}
			})
			for owner, client := range clients {
				end, ok := find[*proto.BattleEnd](client.take())
				if !ok || end.Result != "win" || end.Exp != wantChar[owner] || len(end.Pets) != 4 {
					t.Fatalf("owner %d settlement protocol: %+v", owner, end)
				}
				seen := map[int]bool{}
				for _, p := range end.Pets {
					want, active := wantPets[owner][p.Slot]
					if !active || seen[p.Slot] || p.Exp != want || p.Name != fmt.Sprintf("owner%d-bag%d", owner, p.Slot) {
						t.Errorf("owner %d received wrong pet result: %+v", owner, p)
					}
					seen[p.Slot] = true
				}
			}
		})
	}
}

func TestFourPetPairDeparturesKeepFormation(t *testing.T) {
	for departing := 0; departing < 2; departing++ {
		for _, mode := range []string{"escape", "disconnect", "leave party"} {
			t.Run(fmt.Sprintf("owner%d/%s", departing, mode), func(t *testing.T) {
				w, ids, clients := fourPetPairFixture(t, nil)
				survivor := 1 - departing
				w.Do(func() {
					e, other := w.players[ids[departing]], w.players[ids[survivor]]
					room := e.fight.room
					before := room.b.F
					for _, entry := range e.fight.pets {
						entry.fighter.HP, entry.fighter.AIDelta = 42, -13
					}
					switch mode {
					case "escape":
						room.b.F[departing].Escaped = true // 已成功逃跑，走真实回合离场/结算路径。
						w.resolveTurn(room)
					case "disconnect":
						w.abandonBattle(e)
					case "leave party":
						w.leaveParty(e, false)
					}
					members := 1
					if mode == "leave party" {
						members = 2 // 地图队伍变化不能改变已经开场的战斗归属。
					} else {
						if e.fight != nil {
							t.Error("departed owner retained fight")
						}
						for i, slot := range pairPetPositions[departing] {
							if room.b.F[slot].Alive() {
								t.Errorf("departed owner's pet %d remained active", slot)
							}
							if p := e.pets.Pets[pairPetBags[i]]; p.HP != 42 || p.VariableAI != 9987 {
								t.Errorf("departed owner settlement: %+v", p)
							}
						}
					}
					if len(room.members) != members || room.b.PetLimit != 4 || other.fight == nil || len(other.fight.pets) != 4 {
						t.Error("departure ended or resized surviving owner's battle")
						return
					}
					for _, slot := range pairPetPositions[survivor] {
						p := room.b.F[slot]
						if p != before[slot] || !p.Alive() || !p.OwnedBy(survivor) || room.member(slot) != other || other.fight.petAt(slot) == nil {
							t.Errorf("surviving pet %d was removed, moved or reassigned", slot)
						}
					}
					if _, ok := w.petSwapCommand(other, -1, 22); ok {
						t.Error("departure unlocked a fifth pet")
					}
					for _, slot := range pairPetPositions[departing] {
						if _, ok := w.petSwapCommand(other, slot, 22); ok {
							t.Errorf("departure released reserved slot %d to teammate", slot)
						}
					}
					clients[survivor].take()
					w.sendBattleStart(other, room.field, 0)
				})
				st, ok := find[*proto.BattleStart](clients[survivor].take())
				if !ok || st.PetLimit != 4 || st.MySlot != survivor {
					t.Fatalf("surviving owner protocol changed mode: %+v", st)
				}
				if mode != "leave party" {
					w.BattleCommand(ids[survivor], "guard", -1, -1)
					for _, slot := range pairPetPositions[survivor] {
						w.BattlePetCommand(ids[survivor], slot, 1, slot)
					}
					if _, ok := find[*proto.BattleTurn](clients[survivor].take()); !ok {
						t.Error("survivor's original four pets could not finish next turn")
					}
				}
			})
		}
	}
}

func TestFourPetPairRescueAndWatch(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprintf("empty%v", empty), func(t *testing.T) {
			w, ids, _ := fourPetPairFixture(t, func(owner int, e *entity) {
				if empty && owner == 1 {
					for _, bag := range pairPetBags {
						e.pets.Pets[bag] = nil
					}
				}
			})
			c, client := petOwner(t, w, w.db, "pairwatcher", 60, 100)
			for _, id := range ids {
				w.BattleHelp(id, true)
			}
			w.Do(func() {
				a, watcher := w.players[ids[0]], w.players[int(c.ID)]
				room := a.fight.room
				if room.help {
					t.Error("pair enabled rescue")
				}
				before := room.b.F
				room.help = true // 旧求救标记也不能绕过 PetLimit 限制。
				w.rescueEntry(watcher, a)
				if watcher.fight != nil || len(room.members) != 2 || room.b.F != before {
					t.Error("rescue inserted into pair formation")
				}
				w.watchEntry(watcher, a)
				if watcher.watch != room || watcher.fight != nil || len(room.members) != 2 || room.b.F != before {
					t.Error("watch rejected or changed active pair formation")
				}
			})
			st, ok := find[*proto.BattleStart](client.take())
			want := 11
			if empty {
				want = 7
			}
			if !ok || !st.Watch || st.PetLimit != 4 || st.MySlot != -1 || len(st.Fighters) != want {
				t.Fatalf("pair watch protocol: %+v", st)
			}
			for _, f := range st.Fighters {
				if f.Slot == 3 && (f.OwnerSlot != 0 || f.PetSlot != 19) || f.Slot == 2 && (f.OwnerSlot != 1 || f.PetSlot != 7) {
					t.Errorf("watch low-slot mapping: %+v", f)
				}
			}
		})
	}
}

func TestThreeToFivePlayerPetLimits(t *testing.T) {
	for count := 3; count <= 5; count++ {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			w, pairIDs, pairClients := fourPetPairFixture(t, nil)
			ids := []int{pairIDs[0], pairIDs[1]}
			clients := []*fakeClient{pairClients[0], pairClients[1]}
			for i := 2; i < count; i++ {
				c, client := petOwner(t, w, w.db, fmt.Sprintf("party%d", i), 60, 100)
				ids, clients = append(ids, int(c.ID)), append(clients, client)
			}
			rescuer, rescueClient := petOwner(t, w, w.db, "normalrescuer", 60, 100)
			var room *battleRoom
			w.Do(func() {
				a := w.players[ids[0]]
				w.endBattle(a.fight.room, 1)
				for owner, id := range ids {
					e := w.players[id]
					a.party.slots[owner], e.party = e, a.party
					if owner >= 2 {
						e.pets.Battle, e.pets.Standby = a.pets.Battle, a.pets.Standby
						for _, bag := range pairPetBags {
							p := *a.pets.Pets[bag]
							e.pets.Pets[bag] = &p
						}
					}
					clients[owner].take()
				}
				en := &battle.Fighter{Slot: 15, HP: 9999, MaxHP: 9999, Tactics: "gu:1"}
				w.startBattleWith(a, []*battle.Fighter{en}, nil, func(string, []*entity) {})
				room = a.fight.room
				for owner, id := range ids {
					e := w.players[id]
					p := e.fight.petAt(owner + 5)
					if room.b.PetLimit != 1 || len(e.fight.pets) != 1 || p == nil || p.bag != 23 || !p.fighter.OwnedBy(owner) {
						t.Errorf("%d-person party owner %d no longer uses one primary pet", count, owner)
					}
					if e.pets.Standby != (1<<1 | 1<<7 | 1<<19 | 1<<22) {
						t.Error("ordinary party truncated standby configuration")
					}
				}
			})
			t.Cleanup(func() { w.Do(func() { room.timer.Stop() }) })
			for owner, client := range clients {
				st, ok := find[*proto.BattleStart](client.take())
				if !ok || st.PetLimit != 1 || st.MySlot != owner || len(st.Fighters) != count*2+1 {
					t.Fatalf("ordinary party protocol: %+v", st)
				}
			}
			w.BattleHelp(ids[0], true)
			w.Do(func() {
				if !room.help {
					t.Error("ordinary party cannot request rescue")
				}
				r := w.players[int(rescuer.ID)]
				w.rescueEntry(r, w.players[ids[0]])
				if count < 5 {
					if r.fight == nil || r.fight.slot != count || len(room.members) != count+1 || room.b.PetLimit != 1 {
						t.Error("ordinary party rescue rejected or changed pet limit")
					}
				} else if r.fight != nil || len(room.members) != 5 {
					t.Error("full ordinary party accepted sixth character")
				}
			})
			if count < 5 {
				st, ok := find[*proto.BattleStart](rescueClient.take())
				if !ok || st.PetLimit != 1 || st.MySlot != count {
					t.Errorf("rescuer protocol: %+v", st)
				}
			}
			w.Do(func() { w.endBattle(room, 1) })
		})
	}
}

func TestPairPetsRemainSingleInPvP(t *testing.T) {
	w, ids, clients := fourPetPairFixture(t, nil)
	w.Do(func() {
		a, b := w.players[ids[0]], w.players[ids[1]]
		w.endBattle(a.fight.room, 1)
		w.leaveParty(b, false)
		for _, client := range clients {
			client.take()
		}
		if !w.startDuel(a, b) {
			t.Error("duel did not start")
			return
		}
		room := a.fight.room
		for side, id := range ids {
			e := w.players[id]
			p := e.fight.petAt(side*10 + 5)
			if !room.pvp || !room.b.PvP || room.b.PetLimit != 1 || len(e.fight.pets) != 1 || p == nil || p.bag != 23 || !p.fighter.OwnedBy(side*10) {
				t.Errorf("PvP side %d did not keep single primary pet", side)
			}
			if e.pets.Standby != (1<<1 | 1<<7 | 1<<19 | 1<<22) {
				t.Error("PvP changed standby configuration")
			}
		}
	})
	for side, client := range clients {
		st, ok := find[*proto.BattleStart](client.take())
		if !ok || !st.Pvp || st.PetLimit != 1 || st.MySlot != side*10 || len(st.Fighters) != 4 {
			t.Errorf("PvP start: %+v", st)
		}
	}
	w.Do(func() {
		if ft := w.players[ids[0]].fight; ft != nil {
			w.endBattle(ft.room, 0)
		}
	})
}

func TestSoloPetRideAndModeBoundaries(t *testing.T) {
	t.Run("ride", func(t *testing.T) {
		w, id, cl := multiPetFixture(t, 5, 0, func(e *entity) { e.pets.Ride = 4 })
		w.Rules.ShareExp = false
		cl.take()
		w.Do(func() {
			e, ft := w.players[id], w.players[id].fight
			if len(ft.pets) != 4 {
				t.Error("riding pet entered twice")
			}
			ft.b.F[0].Ride = &battle.Mount{HP: 123, MaxHP: 300, Level: 24}
			ft.b.F[15].HP, ft.b.F[15].KilledBy, ft.b.F[15].KilledRide = 0, 0, true
			want := w.Rules.scaleExp(int(float64(battle.KillExp(100, 24, 20)) * 0.6))
			w.endBattle(ft.room, 0)
			if e.pets.Pets[4].HP != 123 || e.pets.Pets[4].Exp != want {
				t.Error("riding pet settlement must occur once")
			}
		})
		end, _ := find[*proto.BattleEnd](cl.take())
		if end == nil || len(end.Pets) != 5 {
			t.Fatalf("ride results: %+v", end)
		}
		seen := map[int]bool{}
		for _, p := range end.Pets {
			if seen[p.Slot] {
				t.Error("duplicate pet result")
			}
			seen[p.Slot] = true
		}
	})
	t.Run("solo rescue and watch", func(t *testing.T) {
		w, id, _ := multiPetFixture(t, 5, 0, nil)
		c, cl := petOwner(t, w, w.db, "watcher", 60, 100)
		w.BattleHelp(id, true)
		w.Do(func() {
			e, other := w.players[id], w.players[int(c.ID)]
			room := e.fight.room
			if room.help {
				t.Error("solo room enabled rescue")
			}
			room.help = true // entry must reject even a stale flag
			w.rescueEntry(other, e)
			if other.fight != nil || len(room.members) != 1 {
				t.Error("rescue overwrote solo pets")
			}
			w.watchEntry(other, e)
			if other.watch != room {
				t.Error("solo watch rejected")
			}
		})
		st, _ := find[*proto.BattleStart](cl.take())
		if st == nil || !st.Watch || st.PetLimit != 5 || len(st.Fighters) != 7 {
			t.Fatalf("watch start: %+v", st)
		}
	})
	t.Run("party rescue and pvp", func(t *testing.T) {
		w, id, _ := multiPetFixture(t, 5, 2, nil)
		cb, _ := petOwner(t, w, w.db, "partyfriend", 60, 100)
		cc, _ := petOwner(t, w, w.db, "rescuer", 60, 100)
		cd, _ := petOwner(t, w, w.db, "thirdfriend", 60, 100)
		w.Do(func() {
			a, b, c, d := w.players[id], w.players[int(cb.ID)], w.players[int(cc.ID)], w.players[int(cd.ID)]
			w.endBattle(a.fight.room, 1)
			p := &party{}
			p.slots[0], p.slots[1], p.slots[2] = a, b, d
			a.party, b.party, d.party = p, p, p
			en := &battle.Fighter{Slot: 15, HP: 9999, MaxHP: 9999, Tactics: "gu:1"}
			w.startBattleWith(a, []*battle.Fighter{en}, nil, func(string, []*entity) {})
			room := a.fight.room
			if room.b.PetLimit != 1 || len(a.fight.pets) != 1 || a.fight.pets[5].bag != 2 || len(room.members) != 3 {
				t.Error("party activated multi-pet mode")
			}
			room.help = true
			w.rescueEntry(c, a)
			if c.fight == nil || c.fight.slot != 3 || len(room.members) != 4 {
				t.Error("normal rescue rejected")
			}
			// 普通模式仍接受 target=-1 的默认位置，并保留主战切换语义。
			cmd, ok := w.petSwapCommand(a, -1, 0)
			if !ok || cmd.Target != 5 {
				t.Error("normal default swap target changed")
			}
			a.fight.cmd = &cmd
			w.resolveTurn(room)
			if a.pets.Battle != 0 || a.fight.pets[5].bag != 0 {
				t.Error("normal swap did not update primary pet")
			}
			w.abandonBattle(b)
			w.abandonBattle(c)
			w.abandonBattle(d)
			if room.b.PetLimit != 1 || len(a.fight.pets) != 1 {
				t.Error("room mode changed with member count")
			}
			w.endBattle(room, 1)
			a.party, b.party, d.party = nil, nil, nil
			if !w.startDuel(a, b) {
				t.Fatal("duel start failed")
			}
			room = a.fight.room
			if room.b.PetLimit != 1 || !room.pvp || len(a.fight.pets) != 1 || room.b.F[6] != nil {
				t.Error("PVP activated solo pets")
			}
			w.endBattle(room, 0)
		})
	})
}

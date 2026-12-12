package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestAutoCommandFourPetPair(t *testing.T) {
	w, ids, clients := fourPetPairFixture(t, nil)
	for _, client := range clients {
		client.take()
	}
	w.Do(func() {
		room := w.players[ids[0]].fight.room
		for owner, id := range ids {
			e := w.players[id]
			w.autoCommand(e)
			if e.fight.cmd == nil {
				t.Errorf("owner %d has no automatic command", owner)
			}
			for _, slot := range pairPetPositions[owner] {
				if p := e.fight.petAt(slot); p == nil || p.cmd == nil {
					t.Errorf("owner %d pet %d has no automatic command", owner, slot)
				}
			}
		}
		w.tryResolve(room)
	})
	for owner, client := range clients {
		if _, ok := find[*proto.BattleTurn](client.take()); !ok {
			t.Errorf("owner %d did not receive automatic ten-unit turn", owner)
		}
	}
}

func TestSmartHealUsesIdentityNotRow(t *testing.T) {
	for _, petSlot := range []int{2, 3, 4, 5, 9} {
		c := aiContext{me: 0, noEscape: true, inv: []aiItem{{slot: 9, name: "肉", memo: "回复耐久力100"}}}
		c.fighters[0] = &aiFighter{slot: 0, hp: 1000, maxHp: 1000, player: true}
		c.fighters[1] = &aiFighter{slot: 1, hp: 25, maxHp: 100, player: true}
		c.fighters[petSlot] = &aiFighter{slot: petSlot, hp: 20, maxHp: 100}
		c.fighters[15] = &aiFighter{slot: 15, hp: 100, maxHp: 100}
		cmd := smartChoose(c)
		if cmd.kind != "item" || cmd.target != 1 {
			t.Errorf("pet at %d incorrectly outranked player: %+v", petSlot, cmd)
		}
	}
}

// 服务端代打：客户端没下指令时由 autoCommand 替人物与宠物下，打完照常给经验。
func TestAutoCommandWins(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "autofighter", 80, 60)
	id := int(c.ID)
	slot := givePet(t, w, id, ene, 60)
	w.Do(func() {
		e := w.players[id]
		e.auto = true
		e.pets.Battle = slot
		w.startBattleWith(e, []*battle.Fighter{enemyFighter(w, ene, 1, battle.EnemySlot(0))}, nil, nil)
	})
	cl.take()
	before := 0
	w.Do(func() {
		e := w.players[id]
		before = e.char.Exp
		for i := 0; i < 60 && e.fight != nil; i++ {
			w.autoCommand(e)
			if e.fight == nil {
				break
			}
			w.tryResolve(e.fight.room)
		}
	})
	end, ok := find[*proto.BattleEnd](cl.take())
	if !ok || end.Result != "win" {
		t.Fatalf("服务端代打应打赢：%+v", end)
	}
	after := 0
	w.Do(func() { after = w.players[id].char.Exp })
	if after <= before {
		t.Errorf("打赢应拿到经验：%d → %d", before, after)
	}
}

// 五只宠物同时出战（单人模式）：服务端代打要给每只都下指令，不能卡住整场战斗。
func TestAutoCommandFivePets(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "fivepets", 80, 60)
	id := int(c.ID)
	for i := 0; i < 5; i++ {
		givePet(t, w, id, ene, 60)
	}
	w.Do(func() {
		e := w.players[id]
		e.auto = true
		e.pets.Battle = 0
		e.pets.Standby = 0b11110 // 另外四只待命，单人模式下一起上场
		w.startBattleWith(e, []*battle.Fighter{enemyFighter(w, ene, 30, battle.EnemySlot(0))}, nil, nil)
	})
	cl.take()
	w.Do(func() {
		e := w.players[id]
		for i := 0; i < 60 && e.fight != nil; i++ {
			w.autoCommand(e)
			if e.fight == nil {
				break
			}
			w.tryResolve(e.fight.room)
		}
		if e.fight != nil {
			t.Error("每只宠物都该下到指令，战斗不该卡住")
		}
	})
	if end, ok := find[*proto.BattleEnd](cl.take()); !ok || end.Result != "win" {
		t.Fatalf("服务端代打应打赢：%+v", end)
	}
}

// 画面停着（锁屏、关显示器、标签页在后台）：战斗的动画事件先不送，回来时 BattleResync 报账。
func TestStalledResync(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "sleeper", 80, 60)
	id := int(c.ID)
	w.ClientBeat(id, 1)
	w.Do(func() { w.players[id].beatAt = w.now().Add(-time.Minute) })
	w.Do(func() {
		e := w.players[id]
		e.auto = true
		w.startBattleWith(e, []*battle.Fighter{enemyFighter(w, ene, 1, battle.EnemySlot(0))}, nil, nil)
	})
	if _, ok := find[*proto.BattleStart](cl.take()); ok {
		t.Error("画面停着时不该送 BattleStart")
	}
	w.Do(func() {
		e := w.players[id]
		for i := 0; i < 60 && e.fight != nil; i++ {
			w.autoCommand(e)
			if e.fight == nil {
				break
			}
			w.tryResolve(e.fight.room)
		}
	})
	if _, ok := find[*proto.BattleTurn](cl.take()); ok {
		t.Error("画面停着时不该送 BattleTurn")
	}
	if _, ok := find[*proto.BattleEnd](cl.take()); ok {
		t.Error("画面停着时不该送 BattleEnd")
	}
	w.ClientBeat(id, 2) // 画面回来了
	back := cl.take()
	res, ok := find[*proto.BattleResync](back)
	if !ok || res.Battles != 1 || res.Exp <= 0 {
		t.Fatalf("回来时应报账：%+v", res)
	}
	if _, ok := find[*proto.Inventory](back); !ok {
		t.Error("回来时应重送道具栏")
	}
	if _, ok := find[*proto.Status](back); !ok {
		t.Error("回来时应重送状态")
	}
}

// 画面停着时又开了一场：回来时把它当逃走收掉，不留半截战斗。
func TestStalledResyncMidBattle(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "sleeper2", 80, 60)
	id := int(c.ID)
	w.ClientBeat(id, 1)
	w.Do(func() { w.players[id].beatAt = w.now().Add(-time.Minute) })
	w.Do(func() {
		e := w.players[id]
		e.auto = true
		w.startBattleWith(e, []*battle.Fighter{enemyFighter(w, ene, 60, battle.EnemySlot(0))}, nil, nil)
	})
	cl.take()
	w.ClientBeat(id, 2)
	end, ok := find[*proto.BattleEnd](cl.take())
	if !ok || end.Result != "escape" {
		t.Fatalf("回来时没打完的这场应当逃走收掉：%+v", end)
	}
	w.Do(func() {
		if w.players[id].fight != nil {
			t.Error("回来后不该还留在战斗里")
		}
	})
}

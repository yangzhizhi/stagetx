package world

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 所有角色和存档均来自 setup 的临时 SQLite；入口位置从实际注册的 NPC 读取。
// 不改共享 gamedata、规则或生产数据库，也不依赖尚待核验的敌人图号。
type demonFixture struct {
	w       *World
	db      store.Store
	npc     *entity
	chars   []store.Character
	clients []*fakeClient
}

func newDemonFixture(t *testing.T, players int) *demonFixture {
	t.Helper()
	w, db, _ := setup(t)
	f := &demonFixture{w: w, db: db}
	w.Do(func() {
		w.now = func() time.Time { return time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC) }
		for _, floor := range w.floors {
			for _, n := range floor {
				if n.npc != nil && n.npc.Function == "DemonChallenge" {
					f.npc = n
				}
			}
		}
	})
	if f.npc == nil {
		t.Fatal("世界未注册 DemonChallenge NPC")
	}
	t.Cleanup(func() {
		w.Do(func() {
			for _, e := range w.players {
				if e.fight != nil && e.fight.room.timer != nil {
					e.fight.room.timer.Stop()
				}
			}
		})
		flushSaves(w)
	})
	for i := 0; i < players; i++ {
		c := newChar(t, db, fmt.Sprintf("demon%d", i), f.npc.floor, f.npc.x+1, f.npc.y)
		c.Level, c.Vital, c.Str, c.Tgh, c.Dex, c.Charm, c.HP = demonMinLevel, 1000, 20, 20, 20, 100, -1
		if err := db.SaveProgress(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		cl := &fakeClient{}
		w.Enter(c, cl)
		w.Do(func() { w.placeOnFloor(w.players[int(c.ID)], f.npc.floor, f.npc.x+1, f.npc.y, 2) })
		cl.take()
		f.chars, f.clients = append(f.chars, c), append(f.clients, cl)
	}
	if players > 1 {
		w.Do(func() {
			p := &party{}
			for i := range f.chars {
				e := f.player(i)
				p.slots[i], e.party = e, p
			}
		})
	}
	flushSaves(w)
	return f
}

// player 只在 world.Do 回调中使用。
func (f *demonFixture) player(i int) *entity { return f.w.players[int(f.chars[i].ID)] }

func (f *demonFixture) menu(t *testing.T, i int) *proto.NpcWindow {
	t.Helper()
	f.clients[i].take()
	f.w.Talk(int(f.chars[i].ID), f.npc.id)
	win, ok := find[*proto.NpcWindow](f.clients[i].take())
	if !ok || win.Seq != 1 || win.Kind != "select" {
		t.Fatalf("魔王入口应打开选择窗口：%+v", win)
	}
	return win
}

func (f *demonFixture) selectMode(t *testing.T, i, mode int) *proto.NpcWindow {
	t.Helper()
	win := f.menu(t, i)
	f.w.NpcWindowReply(int(f.chars[i].ID), f.npc.id, win.Seq, 0, strconv.Itoa(mode))
	confirm, ok := find[*proto.NpcWindow](f.clients[i].take())
	if !ok || confirm.Seq != mode+1 || confirm.Buttons != BtnYesNo {
		t.Fatalf("选择难度 %d 应询问确认：%+v", mode, confirm)
	}
	return confirm
}

func (f *demonFixture) start(t *testing.T, mode int) *battleRoom {
	t.Helper()
	win := f.selectMode(t, 0, mode)
	for _, cl := range f.clients {
		cl.take()
	}
	f.w.NpcWindowReply(int(f.chars[0].ID), f.npc.id, win.Seq, BtnYes, "")
	st, ok := find[*proto.BattleStart](f.clients[0].take())
	if !ok || !st.Event || st.Surprise != 0 {
		t.Fatalf("确认应开始无偷袭的 NPC 战斗：%+v", st)
	}
	var room *battleRoom
	f.w.Do(func() {
		if ft := f.player(0).fight; ft != nil {
			room = ft.room
			if room.timer != nil {
				room.timer.Stop()
			}
		}
	})
	if room == nil || room.demon == nil {
		t.Fatal("NPC 战斗没有魔王上下文")
	}
	return room
}

// 经过 resolveTurn -> endBattle -> endMember，不直接调用 demonAward 伪造胜利。
func (f *demonFixture) win(t *testing.T, room *battleRoom) []proto.Message {
	t.Helper()
	for _, cl := range f.clients {
		cl.take()
	}
	f.w.Do(func() {
		for _, enemy := range room.b.F {
			if enemy != nil && enemy.Enemy() {
				enemy.HP, enemy.KilledBy = 0, 0
			}
		}
		f.w.resolveTurn(room)
	})
	msgs := f.clients[0].take()
	end, ok := find[*proto.BattleEnd](msgs)
	if !ok || end.Result != "win" {
		t.Fatalf("实际结算应打赢：%+v", end)
	}
	return msgs
}

func (f *demonFixture) saved(t *testing.T, i int) (store.Character, demonState, map[int]int) {
	t.Helper()
	flushSaves(f.w)
	c, err := f.db.GetCharacter(context.Background(), f.chars[i].AccountID, f.chars[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	var state demonState
	if c.DemonChallenge != "" {
		if err := json.Unmarshal([]byte(c.DemonChallenge), &state); err != nil {
			t.Fatalf("DB 奖励记录不是有效 JSON：%q：%v", c.DemonChallenge, err)
		}
	}
	var items []*Item
	if c.Items != "" {
		if err := json.Unmarshal([]byte(c.Items), &items); err != nil {
			t.Fatalf("DB 背包不是有效 JSON：%v", err)
		}
	}
	boxes := map[int]int{}
	for _, it := range items {
		if it != nil && (slices.Contains(demonNormalBoxes, it.ID) || slices.Contains(demonRareBoxes, it.ID)) {
			boxes[it.ID] += it.count()
		}
	}
	return c, state, boxes
}

func demonBoxCount(boxes map[int]int) int {
	n := 0
	for _, count := range boxes {
		n += count
	}
	return n
}

func (f *demonFixture) claim(t *testing.T, i int) []proto.Message {
	t.Helper()
	win := f.menu(t, i)
	f.w.NpcWindowReply(int(f.chars[i].ID), f.npc.id, win.Seq, 0, "3")
	return f.clients[i].take()
}

func (f *demonFixture) relog(t *testing.T, i int) {
	t.Helper()
	f.w.Leave(int(f.chars[i].ID), f.clients[i])
	c, _, _ := f.saved(t, i)
	f.clients[i] = &fakeClient{}
	f.w.Enter(c, f.clients[i])
	f.w.Do(func() { f.w.placeOnFloor(f.player(i), f.npc.floor, f.npc.x+1, f.npc.y, 2) })
	f.clients[i].take()
}

func (f *demonFixture) fillBag(t *testing.T, i int) {
	t.Helper()
	// 选实际数据中不会在下线时消失的非奖励物，不写入或修改道具定义。
	id := 0
	for n, d := range f.w.game.Items {
		if n > 0 && !d.DropAtLogout && !slices.Contains(demonNormalBoxes, n) && !slices.Contains(demonRareBoxes, n) && (id == 0 || n < id) {
			id = n
		}
	}
	if id == 0 {
		t.Fatal("没有可填包的普通物品")
	}
	f.w.Do(func() {
		e := f.player(i)
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			e.inv[slot] = &Item{ID: id, Pile: 1}
		}
		e.char.Items = e.inv.String()
		f.w.saveProgress(e)
	})
	flushSaves(f.w)
}

func TestDemonEntranceRejectsInvalidMembers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		players int
		actor   int
		change  func(*demonFixture)
		want    string
	}{
		{"solo_below_min_level", 1, 0, func(f *demonFixture) { f.player(0).char.Level = demonMinLevel - 1 }, "120"},
		{"leader_below_min_level", 2, 0, func(f *demonFixture) { f.player(0).char.Level = demonMinLevel - 1 }, "120"},
		{"member_below_min_level", 2, 0, func(f *demonFixture) { f.player(1).char.Level = demonMinLevel - 1 }, "120"},
		{"three_players", 3, 0, nil, "单人或双人"},
		{"follower", 2, 1, nil, "队长"},
		{"member_busy", 2, 0, func(f *demonFixture) { f.player(1).watch = &battleRoom{} }, "忙碌"},
		{"other_floor", 2, 0, func(f *demonFixture) { f.player(1).floor++ }, "附近"},
		{"too_far", 2, 0, func(f *demonFixture) { f.player(1).x = f.player(0).x + 4 }, "附近"},
		{"member_at_daily_limit", 2, 0, func(f *demonFixture) { f.player(1).char.DemonChallenge = `{"day":"20261208","wins":3}` }, "3"},
		{"solo_at_daily_limit", 1, 0, func(f *demonFixture) { f.player(0).char.DemonChallenge = `{"day":"20261208","wins":3}` }, "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDemonFixture(t, tc.players)
			if tc.change != nil {
				f.w.Do(func() { tc.change(f) })
			}
			win := f.menu(t, tc.actor)
			f.w.NpcWindowReply(int(f.chars[tc.actor].ID), f.npc.id, win.Seq, 0, "1")
			msgs := f.clients[tc.actor].take()
			reply, ok := find[*proto.NpcWindow](msgs)
			if !ok || reply.Buttons != BtnOK || !strings.Contains(reply.Text, tc.want) {
				t.Errorf("应拒绝并说明 %q：%+v", tc.want, reply)
			}
			if _, ok := find[*proto.BattleStart](msgs); ok {
				t.Error("拒绝入口仍发了 BattleStart")
			}
			f.w.Do(func() {
				for i := range f.chars {
					if f.player(i).fight != nil {
						t.Error("不合法队伍进入了战斗")
					}
				}
			})
		})
	}
}

func TestDemonConfirmationRevalidates(t *testing.T) {
	for _, change := range []string{"remove", "replace", "busy", "daily_limit", "leader_busy"} {
		t.Run(change, func(t *testing.T) {
			f := newDemonFixture(t, 3)
			f.w.Do(func() { f.player(0).party.slots[2], f.player(2).party = nil, nil })
			win := f.selectMode(t, 0, 1)
			want := "队伍已改变"
			f.w.Do(func() {
				a, b := f.player(0), f.player(1)
				switch change {
				case "remove":
					a.party, b.party = nil, nil
				case "replace":
					c := f.player(2)
					a.party.slots[1], c.party, b.party = c, a.party, nil
				case "busy":
					b.watch, want = &battleRoom{}, "忙碌"
				case "daily_limit":
					b.char.DemonChallenge, want = `{"day":"20261208","wins":3}`, "3"
				case "leader_busy":
					a.watch, want = &battleRoom{}, ""
				}
			})
			f.w.NpcWindowReply(int(f.chars[0].ID), f.npc.id, win.Seq, BtnYes, "")
			msgs := f.clients[0].take()
			if want != "" {
				m, ok := find[*proto.NpcWindow](msgs)
				if !ok || !strings.Contains(m.Text, want) {
					t.Errorf("确认时应重新校验 %q：%+v", want, m)
				}
			}
			f.w.Do(func() {
				for i := range f.chars {
					if f.player(i).fight != nil {
						t.Error("确认后队伍/状态改变仍然开战")
					}
				}
			})
		})
	}
}

func TestDemonModesScalingAndPetLimits(t *testing.T) {
	for _, mode := range []int{1, 2} {
		for _, players := range []int{1, 2} {
			t.Run(fmt.Sprintf("mode%d_players%d", mode, players), func(t *testing.T) {
				f := newDemonFixture(t, players)
				f.w.Do(func() {
					for i := range f.chars {
						e := f.player(i)
						for bag := 0; bag < 5; bag++ {
							e.pets.Pets[bag] = &Pet{Name: fmt.Sprintf("pet%d", bag), Owner: e.char.ID, Level: 80, HP: 500, Vital: 10000, Str: 10000, Tgh: 10000, Dex: 10000}
						}
						e.pets.Battle, e.pets.Standby = 0, 0b11110
					}
				})
				room := f.start(t, mode) // 两个难度都允许 120 级进入；140 级是建议而非硬门槛。
				f.w.Do(func() {
					wantPets := 5
					if players == 2 {
						wantPets = 4
					}
					if len(room.members) != players || room.b.PetLimit != wantPets {
						t.Errorf("人数/宠物上限错误：%d/%d", len(room.members), room.b.PetLimit)
					}
					for i := range f.chars {
						ft := f.player(i).fight
						if ft == nil || len(ft.pets) != wantPets {
							t.Errorf("玩家 %d 未保留 %d 宠出战：%+v", i, wantPets, ft)
							continue
						}
						for slot, p := range ft.pets {
							if room.b.F[slot] != p.fighter || !p.fighter.OwnedBy(ft.slot) {
								t.Errorf("宠物 %d 串了归属", slot)
							}
						}
					}
					level, hp, atk, ghp, gatk := 130, 7200, 450, 2100, 300
					if mode == 2 {
						level, hp, atk, ghp, gatk = 150, 10640, 588, 3080, 392
					}
					if players == 2 {
						hp, ghp, atk, gatk = hp*17/10, ghp*17/10, atk*115/100, gatk*115/100
					}
					enemies := 0
					for _, e := range room.b.F {
						if e == nil || !e.Enemy() {
							continue
						}
						enemies++
						wantHP, wantAtk := ghp, gatk
						if e == room.demon.boss {
							wantHP, wantAtk = hp, atk
						}
						if e.Level != level || e.HP != wantHP || e.MaxHP != wantHP || e.Atk != wantAtk {
							t.Errorf("敌人等级/血量/攻击错误：%s lv=%d HP=%d/%d atk=%d，想要 %d %d %d", e.Name, e.Level, e.HP, e.MaxHP, e.Atk, level, wantHP, wantAtk)
						}
					}
					if enemies != 3 {
						t.Errorf("应为魔王和两护卫，实际 %d", enemies)
					}
				})
				f.win(t, room)
				for i := range f.chars {
					_, s, boxes := f.saved(t, i)
					if s.Wins != 1 || len(s.Pending) != 0 || demonBoxCount(boxes) != 1 {
						t.Errorf("每名胜者必须且只能获一盒：玩家 %d state=%+v boxes=%v", i, s, boxes)
					}
				}
			})
		}
	}
}

func TestDemonRageFiresWhenHalfHpIsCrossedAndPersistsOnce(t *testing.T) {
	f := newDemonFixture(t, 1)
	room := f.start(t, 1)
	boss := room.demon.boss
	baseAtk, baseQuick := boss.FixAtk, boss.FixQuick
	f.w.Do(func() {
		boss.HP = boss.MaxHP/2 + 1
		for _, e := range room.b.F {
			if e != nil && e.Enemy() {
				e.Tactics = "at:100;1;1"
			}
		}
		p := room.b.F[0]
		p.FixAtk, p.FixQuick = 150, 1000
	})
	rageCount, rageAfterTurn := 0, true
	scan := func() {
		sawTurn := false
		for _, m := range f.clients[0].take() {
			switch x := m.(type) {
			case *proto.BattleTurn:
				sawTurn = true
			case *proto.ChatMsg:
				if strings.Contains(x.Text, "魔王陷入狂暴") {
					rageCount++
					if !sawTurn {
						rageAfterTurn = false
					}
				}
			}
		}
	}
	// 打到半血的那一回合就要狂暴（回合中途触发，当回合剩下的行动立刻按狂暴后的数值计算），
	// 提示语排在这一回合的演出之后，不能先于造成伤害的那一下出现。
	crossed := false
	for turn := 0; turn < 20 && !crossed; turn++ {
		f.w.Do(func() {
			f.player(0).fight.cmd = &battle.Command{Kind: battle.Attack, Target: boss.Slot}
			f.w.resolveTurn(room)
			room.timer.Stop()
			crossed = boss.HP <= boss.MaxHP/2 && boss.HP > 0
			if !crossed {
				if room.demon.enraged || boss.FixAtk != baseAtk || boss.FixQuick != baseQuick {
					t.Error("未到半血不应狂暴")
				}
				return
			}
			if !room.demon.enraged || boss.FixAtk != baseAtk*150/100 || boss.FixQuick != baseQuick*120/100 || room.demon.announce {
				t.Errorf("掉到半血的那一回合就要狂暴并已提示：enraged=%v announce=%v atk=%d quick=%d", room.demon.enraged, room.demon.announce, boss.FixAtk, boss.FixQuick)
			}
		})
		scan()
	}
	if !crossed {
		t.Fatal("测试攻击未使存活魔王跨过半血线")
	}
	// 精确半血也必须触发；回复到满血、再次跌至半血都不应撤销或叠加。
	for _, hp := range []int{boss.MaxHP / 2, boss.MaxHP, boss.MaxHP / 4} {
		f.w.Do(func() {
			boss.HP = hp
			f.player(0).fight.cmd = &battle.Command{Kind: battle.Guard}
			f.w.resolveTurn(room)
			room.timer.Stop()
			// Atk 可被当回合的攻击/反击临时改变，跨回合永久属性应检查 Fix 值。
			if !room.demon.enraged || boss.FixAtk != baseAtk*150/100 || boss.FixQuick != baseQuick*120/100 {
				t.Errorf("狂暴必须跨回合永久保留且只乘一次：atk=%d/%d quick=%d/%d", boss.Atk, boss.FixAtk, boss.Quick, boss.FixQuick)
			}
		})
		scan()
	}
	if rageCount != 1 {
		t.Errorf("狂暴通知应只有一次，实际 %d", rageCount)
	}
	if !rageAfterTurn {
		t.Error("狂暴提示必须排在这一回合的演出之后")
	}
}

func TestDemonCannotCaptureOrReceiveReinforcements(t *testing.T) {
	for _, players := range []int{1, 2} {
		t.Run(fmt.Sprintf("players%d", players), func(t *testing.T) {
			f := newDemonFixture(t, players+1)
			f.w.Do(func() {
				if players == 1 {
					f.player(0).party = nil
				} else {
					f.player(0).party.slots[players] = nil
				}
				f.player(players).party = nil
			})
			room := f.start(t, 1)
			f.w.Do(func() {
				a, visitor := f.player(0), f.player(players)
				visitor.x, visitor.y, visitor.dir = a.x+1, a.y, moveDir(-1, 0)
				for _, e := range room.b.F {
					if e != nil && e.Enemy() {
						e.Tactics = "at:100;1;1"
						if room.b.CanCapture(room.b.F[0], e) {
							t.Errorf("魔王或护卫可捕获：%s", e.Name)
						}
					}
				}
				f.player(0).fight.cmd = &battle.Command{Kind: battle.Capture, Target: room.demon.boss.Slot}
				f.w.resolveTurn(room)
				room.timer.Stop()
			})
			turn, ok := find[*proto.BattleTurn](f.clients[0].take())
			capture := false
			if ok {
				for _, ev := range turn.Events {
					if ev.Kind == string(battle.Capture) {
						capture = true
						if ev.OK {
							t.Error("实际捕获指令成功了")
						}
					}
				}
			}
			if !capture {
				t.Error("未真正执行捕获指令")
			}
			f.w.BattleHelp(int(f.chars[0].ID), true)
			f.w.Do(func() {
				if room.help {
					t.Error("魔王战允许求救")
				}
				// 即使已有求救标志，参战入口也必须拒绝第三人。
				room.help = true
			})
			f.w.JoinBattle(int(f.chars[players].ID))
			f.w.Do(func() {
				if f.player(players).fight != nil || len(room.members) != players {
					t.Error("外人加入了魔王战")
				}
				if room.demon.boss.Captured {
					t.Error("魔王已被捕获")
				}
				room.help = false
			})
		})
	}
}

func TestDemonBoxThirtyPercentBoundary(t *testing.T) {
	// 为每个 0..99 的抽签值找固定 PCG 种子：不使用统计容差，不会偶发失败。
	common := []int{25816, 25820, 25821, 25824, 25825, 25827}
	rare := []int{25801, 25802, 25804, 25814, 25815, 26041}
	for roll := 0; roll < 100; roll++ {
		seed := uint64(0)
		for ; seed < 100000; seed++ {
			if rand.New(rand.NewPCG(seed, 7)).IntN(100) == roll {
				break
			}
		}
		if seed == 100000 {
			t.Fatalf("未找到 roll=%d 的测试种子", roll)
		}
		oracle := rand.New(rand.NewPCG(seed, 7))
		oracle.IntN(100)
		pool := common
		if roll < 30 {
			pool = rare
		}
		want := pool[oracle.IntN(len(pool))]
		w := &World{rnd: rand.New(rand.NewPCG(seed, 7))}
		if got := w.demonBox(); got != want {
			t.Errorf("roll=%d 应为 %d，实际 %d（只有 0..29 属于稀有池）", roll, want, got)
		}
	}
}

func TestDemonIndependentRewardsAndDailyCap(t *testing.T) {
	for _, mode := range []int{1, 2} {
		t.Run(fmt.Sprintf("mode%d", mode), func(t *testing.T) {
			f := newDemonFixture(t, 2)
			want := [2]map[int]int{{}, {}}
			mixed := false
			for win := 1; win <= demonDailyLimit; win++ {
				room := f.start(t, mode)
				seed := uint64(win)
				oracle := rand.New(rand.NewPCG(seed, 20))
				ids := [2]int{}
				for i := range ids {
					// 战斗礼盒的掉落先判（同一个随机源）：先稀有、再普通，没中稀有才判普通。
					if oracle.IntN(boxRareRate) != 0 {
						oracle.IntN(boxNormalRate)
					}
					pool := []int{25816, 25820, 25821, 25824, 25825, 25827}
					if oracle.IntN(100) < 30 {
						pool = []int{25801, 25802, 25804, 25814, 25815, 26041}
					}
					ids[i] = pool[oracle.IntN(len(pool))]
					want[i][ids[i]]++
					// newItem 的随机属性也消耗同一随机源；不改共享物品定义。
					for _, r := range f.w.game.Items[ids[i]].Mods {
						if r[1] > r[0] {
							oracle.IntN(r[1] - r[0] + 1)
						}
					}
				}
				mixed = mixed || slices.Contains(demonRareBoxes, ids[0]) != slices.Contains(demonRareBoxes, ids[1])
				f.w.Do(func() {
					for _, e := range room.b.F {
						if e != nil && e.Enemy() {
							e.HP, e.KilledBy = 0, 0
						}
					}
					// 在真正 endBattle/endMember 前替换种子，避免回合 AI 消耗奖励抽签。
					old := f.w.rnd
					f.w.rnd = rand.New(rand.NewPCG(seed, 20))
					f.w.endBattle(room, 0)
					f.w.rnd = old
				})
				for i := range f.chars {
					_, s, boxes := f.saved(t, i)
					if s.Wins != win || len(s.Pending) != 0 || !reflect.DeepEqual(boxes, want[i]) || demonBoxCount(boxes) != win {
						t.Fatalf("第 %d 胜玩家 %d 必须独立抽且仅一盒：state=%+v boxes=%v want=%v", win, i, s, boxes, want[i])
					}
				}
			}
			if !mixed {
				t.Fatal("测试种子没有覆盖同场一普通一稀有")
			}
			win := f.menu(t, 0)
			f.w.NpcWindowReply(int(f.chars[0].ID), f.npc.id, win.Seq, 0, strconv.Itoa(mode))
			reply, ok := find[*proto.NpcWindow](f.clients[0].take())
			if !ok || reply.Buttons != BtnOK || !strings.Contains(reply.Text, "3") {
				t.Fatalf("三胜后应拒绝第四场：%+v", reply)
			}
			f.w.Do(func() {
				if f.player(0).fight != nil || f.player(1).fight != nil {
					t.Error("十胜上限被绕过")
				}
			})
		})
	}
}

func TestDemonFailureEscapeDisconnectAndFlownDoNotReward(t *testing.T) {
	for _, outcome := range []string{"lose", "escape_before_end", "escape_at_end", "disconnect", "flown_before_end", "flown_at_end"} {
		t.Run(outcome, func(t *testing.T) {
			f := newDemonFixture(t, 2)
			room := f.start(t, 1)
			f.w.Do(func() {
				for _, e := range room.b.F {
					if e != nil && e.Enemy() {
						e.Tactics = "at:100;1;1"
					}
				}
			})
			if outcome == "disconnect" {
				f.w.Leave(int(f.chars[1].ID), f.clients[1])
			} else {
				f.w.Do(func() {
					p := room.b.F[1]
					switch outcome {
					case "lose":
						room.b.F[0].HP, p.HP = 0, 0
					case "escape_before_end", "escape_at_end":
						p.Escaped = true
					case "flown_before_end", "flown_at_end":
						p.HP, p.Flown = 0, true
					}
					if outcome == "lose" || strings.HasSuffix(outcome, "before_end") {
						f.w.resolveTurn(room) // 中途离场走 endMember，而不是等全场结束。
						if room.timer != nil {
							room.timer.Stop()
						}
					}
				})
			}
			if outcome != "lose" {
				f.win(t, room) // 留场队友胜利也不得给逃跑/离线/击飞者补奖。
			}
			_, s, boxes := f.saved(t, 1)
			if s.Wins != 0 || len(s.Pending) != 0 || demonBoxCount(boxes) != 0 {
				t.Errorf("%s 者不应获奖或扣次：%+v %v", outcome, s, boxes)
			}
			_, leader, leaderBoxes := f.saved(t, 0)
			want := 1
			if outcome == "lose" {
				want = 0
			}
			if leader.Wins != want || demonBoxCount(leaderBoxes) != want {
				t.Errorf("留场队友结算错误：%+v %v", leader, leaderBoxes)
			}
		})
	}
}

func TestDemonFullBagPendingSurvivesRelogAndBeijingMidnight(t *testing.T) {
	f := newDemonFixture(t, 1)
	f.fillBag(t, 0)
	f.w.Do(func() {
		f.w.now = func() time.Time { return time.Date(2026, 12, 8, 15, 59, 59, 0, time.UTC) }
		f.player(0).char.DemonChallenge = `{"day":"20261208","wins":2}`
	})
	f.win(t, f.start(t, 1))
	_, s, boxes := f.saved(t, 0)
	if s.Day != "20261208" || s.Wins != 3 || len(s.Pending) != 1 || demonBoxCount(boxes) != 0 {
		t.Fatalf("满包的第三胜必须落库存待领：%+v %v", s, boxes)
	}
	box := s.Pending[0]
	f.relog(t, 0)
	f.claim(t, 0) // 仍满包，重复领取不能清掉待领。
	_, s, boxes = f.saved(t, 0)
	if s.Wins != 3 || !slices.Equal(s.Pending, []int{box}) || demonBoxCount(boxes) != 0 {
		t.Fatalf("重登或满包领取丢失待领：%+v %v", s, boxes)
	}
	f.w.Do(func() {
		f.w.now = func() time.Time { return time.Date(2026, 12, 8, 16, 0, 0, 0, time.UTC) }
	})
	f.claim(t, 0) // UTC 日期没变，但北京时间已经跨日；持久化刷新，不删除旧 pending。
	_, s, boxes = f.saved(t, 0)
	if s.Day != "20261209" || s.Wins != 0 || !slices.Equal(s.Pending, []int{box}) || demonBoxCount(boxes) != 0 {
		t.Fatalf("北京时间零点只重置次数：%+v %v", s, boxes)
	}
	f.w.Do(func() {
		e := f.player(0)
		e.inv[data.EquipSlots] = nil
		e.char.Items = e.inv.String()
		f.w.saveProgress(e)
	})
	f.claim(t, 0)
	f.claim(t, 0)
	f.relog(t, 0)
	f.claim(t, 0)
	_, s, boxes = f.saved(t, 0)
	if s.Wins != 0 || len(s.Pending) != 0 || boxes[box] != 1 || demonBoxCount(boxes) != 1 {
		t.Errorf("跨日旧奖励领取只能一次，不能占用新日胜场：%+v %v", s, boxes)
	}
	f.win(t, f.start(t, 2))
	_, s, boxes = f.saved(t, 0)
	if s.Wins != 1 || demonBoxCount(boxes)+len(s.Pending) != 2 {
		t.Errorf("次日应能再次挑战并得到第二盒：%+v %v", s, boxes)
	}
}

// 只对 setup 的临时存储注入一次故障，后续后台 saveProgress 仍可保存待领。
type demonFailStore struct {
	store.Store
	failNext atomic.Bool
	failures atomic.Int64
}

func (s *demonFailStore) SaveProgress(ctx context.Context, c store.Character) error {
	if s.failNext.Swap(false) {
		s.failures.Add(1)
		return errors.New("injected demon SaveProgress failure")
	}
	return s.Store.SaveProgress(ctx, c)
}

func (f *demonFixture) failNextSave() *demonFailStore {
	flushSaves(f.w)
	s := &demonFailStore{Store: f.db}
	s.failNext.Store(true)
	f.w.Do(func() { f.w.db = s })
	return s
}

func TestDemonSaveProgressFailureDoesNotDeliverOrLosePending(t *testing.T) {
	for _, when := range []string{"victory", "claim"} {
		t.Run(when, func(t *testing.T) {
			f := newDemonFixture(t, 1)
			var failing *demonFailStore
			var before store.Character
			var msgs []proto.Message
			if when == "victory" {
				room := f.start(t, 1)
				failing = f.failNextSave()
				msgs = f.win(t, room)
			} else {
				f.fillBag(t, 0)
				f.win(t, f.start(t, 1))
				f.w.Do(func() {
					e := f.player(0)
					e.inv[data.EquipSlots] = nil
					e.char.Items = e.inv.String()
					f.w.saveProgress(e)
				})
				before, _, _ = f.saved(t, 0)
				failing = f.failNextSave()
				msgs = f.claim(t, 0)
			}
			if _, ok := find[*proto.Inventory](msgs); ok {
				t.Error("SaveProgress 失败前已向客户端交付道具")
			}
			c, s, boxes := f.saved(t, 0)
			if failing.failures.Load() != 1 {
				t.Fatal("未真正注入 SaveProgress 故障")
			}
			if s.Wins != 1 || len(s.Pending) != 1 || demonBoxCount(boxes) != 0 {
				t.Fatalf("保存失败必须保留一份待领且未交付：%+v %v", s, boxes)
			}
			if when == "claim" && (c.Items != before.Items || c.DemonChallenge != before.DemonChallenge) {
				t.Error("失败的领取改变了 DB 中的背包或待领记录")
			}
			f.w.Do(func() {
				e := f.player(0)
				if e.char.DemonChallenge != c.DemonChallenge || e.inv.String() != c.Items {
					t.Error("保存失败后内存先交付了奖励，或待领与 DB 不一致")
				}
			})
			box := s.Pending[0]
			f.relog(t, 0)
			f.claim(t, 0)
			f.claim(t, 0)
			_, s, boxes = f.saved(t, 0)
			if s.Wins != 1 || len(s.Pending) != 0 || boxes[box] != 1 || demonBoxCount(boxes) != 1 {
				t.Errorf("故障恢复重登后只能领取原来的一盒：%+v %v", s, boxes)
			}
		})
	}
}

func TestDemonOrdinaryBattleDoesNotAwardBoxes(t *testing.T) {
	f := newDemonFixture(t, 1)
	var room *battleRoom
	f.w.Do(func() {
		f.w.startBattleWith(f.player(0), []*battle.Fighter{{Slot: 15, Name: "普通敌人", HP: 1, MaxHP: 1, Atk: 1, Quick: 1, Level: 1, Weapon: -1}}, nil, nil)
		room = f.player(0).fight.room
		room.timer.Stop()
	})
	f.win(t, room)
	c, s, boxes := f.saved(t, 0)
	if c.DemonChallenge != "" || s.Wins != 0 || len(s.Pending) != 0 || demonBoxCount(boxes) != 0 {
		t.Errorf("普通战斗不应创建魔王奖励记录或盒子：%+v %v", s, boxes)
	}
}

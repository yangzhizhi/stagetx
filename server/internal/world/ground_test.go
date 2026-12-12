package world

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// groundPair 建两个在同一处的角色：a 面向一格能走的地方，b 站在那一格的旁边。
func groundPair(t *testing.T) (*World, *data.Game, int, int, *fakeClient, *fakeClient, [2]int) {
	t.Helper()
	w, db, g := setup(t)
	ca, cla := petOwner(t, w, db, "dropper", 30, 60)
	cb, clb := petOwner(t, w, db, "picker", 30, 60)
	a, b := int(ca.ID), int(cb.ID)
	var tile [2]int
	w.Do(func() {
		e := w.players[a]
		f := w.game.Floors[e.floor]
		for d, m := range MOVE {
			x, y := e.x+m[0], e.y+m[1]
			if w.game.Tiles.Walkable(f, x, y) {
				e.dir, tile = d, [2]int{x, y}
				break
			}
		}
		// b 站在 a 的脚下，面向那一格
		pb := w.players[b]
		pb.x, pb.y, pb.dir = e.x, e.y, e.dir
		w.refreshView(pb)
		w.refreshView(e)
	})
	cla.take()
	clb.take()
	return w, g, a, b, cla, clb, tile
}

// 丢道具（CHAR_DropItem）：放在面前那格，附近的人看得到；别人能捡（ITEMUP=1），捡到说"拾获"；20 秒后没人捡就消失。
func TestGroundItem(t *testing.T) {
	w, _, a, b, _, clb, tile := groundPair(t)
	giveItem(w, a, 13088)
	slot := -1
	w.Do(func() {
		for i, it := range w.players[a].inv {
			if it != nil && it.ID == 13088 {
				slot = i
			}
		}
	})
	w.ItemDrop(a, slot)
	app, ok := find[*proto.ObjAppear](clb.take())
	if !ok || app.Objs[0].Kind != "item" || app.Objs[0].X != tile[0] || app.Objs[0].Y != tile[1] {
		t.Fatalf("道具应放在面前那格：%+v %v", app, tile)
	}
	w.Do(func() {
		if w.players[a].inv[slot] != nil {
			t.Error("丢了的道具应离开道具栏")
		}
	})
	var dir int
	w.Do(func() { dir = w.players[b].dir })
	w.PickUp(b, dir)
	if !strings.Contains(fmtMsgs(clb.take()), "拾获 ") {
		t.Fatal("别人也能捡")
	}
	w.Do(func() {
		got := false
		for _, it := range w.players[b].inv {
			got = got || it != nil && it.ID == 13088
		}
		if !got {
			t.Error("捡到的道具应进道具栏")
		}
	})
	// 放太久就消失
	giveItem(w, a, 13088)
	w.ItemDrop(a, slot)
	clb.take()
	w.Do(func() {
		start := time.Now()
		w.now = func() time.Time { return start.Add(itemDeleteTime + time.Second) }
		w.sweepGround()
	})
	if _, ok := find[*proto.ObjDisappear](clb.take()); !ok {
		t.Error("放了 20 秒的道具应消失")
	}
}

// 丢石币（CHAR_DropMoney）：同一格合起来；捡起来加到身上。
func TestGroundGold(t *testing.T) {
	w, _, a, b, _, clb, _ := groundPair(t)
	w.Do(func() { w.players[a].char.Gold = 1000 })
	w.GoldDrop(a, 300)
	w.GoldDrop(a, 200)
	w.GoldDrop(a, 5000) // 不够就不丢
	n := 0
	w.Do(func() {
		for _, o := range w.floors[w.players[a].floor] {
			if o.kind == "gold" {
				n++
				if o.ground.gold != 500 || o.name != "500 Stone" {
					t.Errorf("同一格的石币应合起来：%+v", o.ground)
				}
			}
		}
		if w.players[a].char.Gold != 500 {
			t.Errorf("身上应剩 500：%d", w.players[a].char.Gold)
		}
	})
	if n != 1 {
		t.Fatalf("应只有一堆石币：%d", n)
	}
	clb.take()
	var dir int
	w.Do(func() { dir = w.players[b].dir })
	w.PickUp(b, dir)
	if !strings.Contains(fmtMsgs(clb.take()), "拾获 500 Stone") {
		t.Error("应捡到 500 Stone")
	}
}

// 丢宠物（_PET_dropPet）：放在地上，只有丢的人能捡回来（PETUP=0）。
func TestGroundPet(t *testing.T) {
	w, g, a, b, cla, clb, _ := groundPair(t)
	slot := givePet(t, w, a, petEnemy(t, g, 1), 5)
	w.PetDrop(a, slot)
	app, ok := find[*proto.ObjAppear](clb.take())
	if !ok || app.Objs[0].Kind != "pet" || app.Objs[0].Level != 5 {
		t.Fatalf("宠物应放在地上：%+v", app)
	}
	var dir int
	w.Do(func() { dir = w.players[b].dir })
	w.PickUp(b, dir)
	if !strings.Contains(fmtMsgs(clb.take()), "无法拾获该宠物。") {
		t.Error("别人的宠物捡不起来")
	}
	cla.take()
	w.Do(func() { dir = w.players[a].dir })
	w.PickUp(a, dir)
	if !strings.Contains(fmtMsgs(cla.take()), "拾获 ") {
		t.Fatal("丢的人能捡回来")
	}
	w.Do(func() {
		if w.players[a].pets.Pets[0] == nil {
			t.Error("宠物应回到宠物栏")
		}
	})
}

const pageDropItemID = 990001

// 只包装 groundPair 创建的临时测试库，用来核对预览不存档、整页丢弃只存一次。
type pageDropStore struct {
	store.Store
	progress atomic.Int64
}

func (s *pageDropStore) SaveProgress(ctx context.Context, c store.Character) error {
	s.progress.Add(1)
	return s.Store.SaveProgress(ctx, c)
}

func pageDropPair(t *testing.T) (*World, int, int, *fakeClient, *fakeClient, *pageDropStore) {
	t.Helper()
	w, _, a, b, ca, cb, _ := groundPair(t)
	flushSaves(w)
	var db *pageDropStore
	w.Do(func() {
		// 不改 setup 共享的原版道具定义。
		g := *w.game
		g.Items = maps.Clone(g.Items)
		g.Items[pageDropItemID] = &data.ItemDef{ID: pageDropItemID, Name: "普通道具", Image: 24050, CanPetMail: true, MaxPile: 99}
		w.game = &g
		db = &pageDropStore{Store: w.db}
		w.db = db
		now := time.Now()
		w.now = func() time.Time { return now }
		for _, id := range []int{a, b} {
			e := w.players[id]
			e.inv = &inventory{}
			e.char.Items = e.inv.String()
		}
	})
	return w, a, b, ca, cb, db
}

func pageDropPreview(t *testing.T, w *World, id, page int, cl *fakeClient) *proto.ItemDropPagePreview {
	t.Helper()
	cl.take()
	w.ItemDropPagePreview(id, page)
	msgs := cl.take()
	p, ok := find[*proto.ItemDropPagePreview](msgs)
	if !ok || len(msgs) != 1 || p.Page != page || p.Token == "" {
		t.Fatalf("预览应只发指定页的清单和 token：%+v", msgs)
	}
	return p
}

func pageDropInventoryCount(msgs []proto.Message) int {
	n := 0
	for _, m := range msgs {
		if _, ok := m.(*proto.Inventory); ok {
			n++
		}
	}
	return n
}

func TestItemDropPagePreviewNoSideEffects(t *testing.T) {
	w, a, _, ca, cb, db := pageDropPair(t)
	var before inventory
	var values, saved string
	var seq int
	w.Do(func() {
		e := w.players[a]
		e.inv[9] = &Item{ID: pageDropItemID, Pile: 6, Name: "加工物", Magic: &[2]int{1, 2}}
		e.inv[10] = &Item{ID: pageDropItemID, Name: "*绑定物"}
		before, values, saved, seq = *e.inv, e.inv.String(), e.char.Items, w.groundSeq
	})
	p := pageDropPreview(t, w, a, 0, ca)
	if len(p.Items) != 1 || p.Items[0].Slot != 9 || p.Items[0].Name != "加工物" || p.Items[0].Pile != 6 || p.Skipped != 1 {
		t.Fatalf("清单只包含可丢物：%+v", p)
	}
	// 取消就是不提交确认；再次预览不能执行旧计划，也不能改变物品。
	p2 := pageDropPreview(t, w, a, 1, ca)
	if p.Token == p2.Token || len(p2.Items) != 0 || p2.Items == nil || p2.Skipped != 0 {
		t.Fatalf("新预览应替换计划并返回空清单：%+v", p2)
	}
	w.Do(func() {
		e := w.players[a]
		if *e.inv != before || e.inv.String() != values || e.char.Items != saved || w.groundSeq != seq {
			t.Error("预览/取消不得改动背包、角色存档或地面")
		}
	})
	flushSaves(w)
	if db.progress.Load() != 0 || len(cb.take()) != 0 {
		t.Error("预览不得存档或向附近玩家生成地面物品")
	}
}

func TestItemDropPageRanges(t *testing.T) {
	for page := 0; page < 3; page++ {
		t.Run(fmt.Sprint(page), func(t *testing.T) {
			w, a, _, ca, _, db := pageDropPair(t)
			start, end := 9+page*15, 23+page*15
			var before inventory
			w.Do(func() {
				e := w.players[a]
				for slot := range e.inv {
					if slot <= start || slot >= end {
						e.inv[slot] = &Item{ID: pageDropItemID, Pile: 2}
					}
				}
				before = *e.inv
			})
			p := pageDropPreview(t, w, a, page, ca)
			if len(p.Items) != 2 || p.Items[0].Slot != start || p.Items[1].Slot != end {
				t.Fatalf("第 %d 页的边界清单不符：%+v", page, p.Items)
			}
			w.ItemDropPage(a, p.Token)
			msgs := ca.take()
			if pageDropInventoryCount(msgs) != 1 || !strings.Contains(fmtMsgs(msgs), "丢弃 2 格 / 4 件，保护 0 格，地面不足保留 0 格") {
				t.Fatalf("整页应仅刷新一次并给摘要：%s", fmtMsgs(msgs))
			}
			w.Do(func() {
				e := w.players[a]
				for slot, it := range e.inv {
					want := before[slot]
					if slot == start || slot == end {
						want = nil
					}
					if it != want {
						t.Errorf("第 %d 页操作不应错误改变格位 %d", page, slot)
					}
				}
			})
			flushSaves(w)
			if db.progress.Load() != 1 {
				t.Errorf("整页应仅存档一次：%d", db.progress.Load())
			}
		})
	}
}

func TestItemDropPageStackAndPickup(t *testing.T) {
	w, a, b, ca, cb, _ := pageDropPair(t)
	it := &Item{ID: pageDropItemID, Pile: 17, Mods: [data.ModCount]int{7, 8, 9}, Arg: "warp", Uses: 3, Used: 2,
		Dur: 2345, Crush: 1, Merged: true, Name: "实例名", Inlay: "ABC", Memo: "实例说明", Magic: &[2]int{99, 11}}
	want := *it
	wantMagic := *it.Magic
	w.Do(func() { w.players[a].inv[9] = it })
	p := pageDropPreview(t, w, a, 0, ca)
	w.ItemDropPage(a, p.Token)
	var dir int
	w.Do(func() {
		e := w.players[a]
		dir = e.dir
		m := MOVE[dir]
		objects := w.groundAt(e.floor, e.x+m[0], e.y+m[1])
		if len(objects) != 1 || objects[0].ground.item != it || objects[0].ground.owner != e.char.ID {
			t.Errorf("一整叠应作为一个原实例落地：%+v", objects)
		}
		if e.inv[9] != nil || !reflect.DeepEqual(*it, want) || *it.Magic != wantMagic {
			t.Error("整叠落地应保留全部实例属性")
		}
	})
	cb.take()
	w.PickUp(b, dir)
	if !strings.Contains(fmtMsgs(cb.take()), "拾获") {
		t.Error("其他玩家应能捡回整叠")
	}
	w.Do(func() {
		got := w.players[b].inv[9]
		if got != it || !reflect.DeepEqual(*got, want) || *got.Magic != wantMagic {
			t.Error("捡回后应保留整叠、指针及全部实例属性")
		}
	})
}

func TestItemDropPageProtection(t *testing.T) {
	w, a, _, ca, _, db := pageDropPair(t)
	w.Do(func() {
		e := w.players[a]
		for i := 0; i < 6; i++ {
			id := pageDropItemID + i + 1
			d := *w.game.Items[pageDropItemID]
			d.ID = id
			switch i {
			case 0:
				d.CanPetMail = false
			case 1:
				d.DropAtLogout = true
			case 2:
				d.VanishDrop = true
			case 3:
				d.Name = "*特殊物品"
			}
			if i != 5 { // 未知定义也受保护
				w.game.Items[id] = &d
			}
			e.inv[9+i] = &Item{ID: id, Pile: 3}
			if i == 4 {
				e.inv[9+i].Name = "*实例绑定名"
			}
		}
	})
	p := pageDropPreview(t, w, a, 0, ca)
	if len(p.Items) != 0 || p.Skipped != 6 {
		t.Fatalf("六种保护规则应全部跳过，空格不计数：%+v", p)
	}
	w.ItemDropPage(a, p.Token)
	msgs := ca.take()
	if pageDropInventoryCount(msgs) != 0 || !strings.Contains(fmtMsgs(msgs), "丢弃 0 格 / 0 件，保护 6 格，地面不足保留 0 格") {
		t.Fatalf("全保护应给零丢弃摘要，不刷新背包：%s", fmtMsgs(msgs))
	}
	w.Do(func() {
		for i := 9; i < 15; i++ {
			if it := w.players[a].inv[i]; it == nil || it.Pile != 3 {
				t.Errorf("受保护的第 %d 格不得销毁", i)
			}
		}
		if w.groundSeq != 0 {
			t.Error("全保护时不得生成地面物")
		}
	})
	flushSaves(w)
	if db.progress.Load() != 0 {
		t.Error("全保护时不应存档")
	}
}

func TestItemDropPageRechecksProtection(t *testing.T) {
	w, a, _, ca, _, _ := pageDropPair(t)
	w.Do(func() {
		protected := *w.game.Items[pageDropItemID]
		protected.ID, protected.CanPetMail = pageDropItemID+1, false
		w.game.Items[protected.ID] = &protected
		w.players[a].inv[9] = &Item{ID: pageDropItemID}
		w.players[a].inv[10] = &Item{ID: protected.ID}
	})
	p := pageDropPreview(t, w, a, 0, ca)
	w.Do(func() {
		w.game.Items[pageDropItemID].VanishDrop = true
		w.game.Items[pageDropItemID+1].CanPetMail = true
	})
	w.ItemDropPage(a, p.Token)
	if !strings.Contains(fmtMsgs(ca.take()), "丢弃 0 格 / 0 件，保护 2 格") {
		t.Error("执行前重新核验保护；未列入预览的物品也不能追加丢弃")
	}
	w.Do(func() {
		if w.players[a].inv[9] == nil || w.players[a].inv[10] == nil || w.groundSeq != 0 {
			t.Error("定义改变后应保留两件物品")
		}
	})
}

func TestItemDropPageInvalidConfirmation(t *testing.T) {
	w, a, b, ca, cb, db := pageDropPair(t)
	w.Do(func() {
		w.players[a].inv[9] = &Item{ID: pageDropItemID}
		w.players[b].inv[9] = &Item{ID: pageDropItemID}
	})
	for _, page := range []int{-1, 3, 999999} {
		w.ItemDropPagePreview(a, page)
		msgs := ca.take()
		errMsg, failed := find[*proto.Error](msgs)
		if _, ok := find[*proto.ItemDropPagePreview](msgs); ok || !failed || errMsg.Code != "item_drop_page" || !strings.Contains(errMsg.Message, "页码无效") {
			t.Errorf("非法页 %d 应提示且不返回清单", page)
		}
	}
	p := pageDropPreview(t, w, a, 0, ca)
	pb := pageDropPreview(t, w, b, 0, cb)
	if p.Token == pb.Token {
		t.Fatal("不同玩家不可共用 token")
	}
	for _, token := range []string{"", "forged-token", pb.Token} {
		w.ItemDropPage(a, token)
		if !strings.Contains(fmtMsgs(ca.take()), "重新确认") {
			t.Error("非法/他人 token 应提示重新确认")
		}
	}
	w.ItemDropPage(b, p.Token)
	if !strings.Contains(fmtMsgs(cb.take()), "重新确认") {
		t.Error("另一玩家提交该 token 也不能执行")
	}
	// 取消旧清单，再打开新清单，旧 token 立即失效。
	p2 := pageDropPreview(t, w, a, 0, ca)
	w.ItemDropPage(a, p.Token)
	if !strings.Contains(fmtMsgs(ca.take()), "重新确认") {
		t.Error("被新预览替换的 token 不得使用")
	}
	w.Do(func() {
		if w.players[a].inv[9] == nil || w.players[b].inv[9] == nil || w.groundSeq != 0 {
			t.Error("所有非法确认不得改物品")
		}
	})
	flushSaves(w)
	if db.progress.Load() != 0 {
		t.Error("非法确认不得存档")
	}
	w.ItemDropPage(a, p2.Token)
	if !strings.Contains(fmtMsgs(ca.take()), "丢弃 1 格 / 1 件") {
		t.Fatal("当前玩家的有效 token 应能执行")
	}
	// 新物品放回原格也不能通过重放 token 丢弃。
	var seq int
	w.Do(func() {
		w.players[a].inv[9] = &Item{ID: pageDropItemID}
		seq = w.groundSeq
	})
	w.ItemDropPage(a, p2.Token)
	if !strings.Contains(fmtMsgs(ca.take()), "重新确认") {
		t.Error("重复确认应提示重新预览")
	}
	w.Do(func() {
		if w.players[a].inv[9] == nil || w.groundSeq != seq || w.players[a].pendingItemDropPage != nil {
			t.Error("一次性 token 不得重放")
		}
	})
}

func TestItemDropPageExpired(t *testing.T) {
	w, a, _, ca, _, db := pageDropPair(t)
	w.Do(func() { w.players[a].inv[9] = &Item{ID: pageDropItemID} })
	p := pageDropPreview(t, w, a, 0, ca)
	w.Do(func() {
		expires := w.players[a].pendingItemDropPage.expiresAt
		w.now = func() time.Time { return expires }
	})
	w.ItemDropPage(a, p.Token)
	if !strings.Contains(fmtMsgs(ca.take()), "已过期") {
		t.Error("过期 token 应提示重新确认")
	}
	w.Do(func() {
		if w.players[a].inv[9] == nil || w.groundSeq != 0 || w.players[a].pendingItemDropPage != nil {
			t.Error("过期计划不得执行且应消费")
		}
	})
	flushSaves(w)
	if db.progress.Load() != 0 {
		t.Error("过期计划不应存档")
	}
}

func TestItemDropPageRejectsAnyPageChange(t *testing.T) {
	cases := []struct {
		name   string
		change func(*inventory)
	}{
		{"same_ID_new_instance", func(inv *inventory) { copy := *inv[10]; inv[10] = &copy }},
		{"Mods", func(inv *inventory) { inv[10].Mods[data.ModAtk]++ }},
		{"Magic_value", func(inv *inventory) { inv[10].Magic[1]++ }},
		{"Magic_added", func(inv *inventory) { inv[9].Magic = &[2]int{1, 2} }},
		{"quantity", func(inv *inventory) { inv[10].Pile++ }},
		{"empty_slot_filled", func(inv *inventory) { inv[23] = &Item{ID: pageDropItemID} }},
		{"item_removed", func(inv *inventory) { inv[10] = nil }},
		{"protected_item_changed", func(inv *inventory) { inv[11].Used++ }},
		{"instance_name", func(inv *inventory) { inv[10].Name = "另一个名字" }},
		{"uses", func(inv *inventory) { inv[10].Uses++ }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, a, _, ca, _, db := pageDropPair(t)
			w.Do(func() {
				e := w.players[a]
				e.inv[9] = &Item{ID: pageDropItemID}
				e.inv[10] = &Item{ID: pageDropItemID, Pile: 5, Magic: &[2]int{3, 4}}
				e.inv[11] = &Item{ID: pageDropItemID, Name: "*保护物"}
			})
			p := pageDropPreview(t, w, a, 0, ca)
			var before inventory
			var values, saved string
			w.Do(func() {
				e := w.players[a]
				tc.change(e.inv)
				before, values, saved = *e.inv, e.inv.String(), e.char.Items
			})
			w.ItemDropPage(a, p.Token)
			msgs := ca.take()
			if pageDropInventoryCount(msgs) != 0 || !strings.Contains(fmtMsgs(msgs), "本次未丢弃任何物品，请重新确认") {
				t.Errorf("整页改变应整单取消：%s", fmtMsgs(msgs))
			}
			w.Do(func() {
				e := w.players[a]
				if *e.inv != before || e.inv.String() != values || e.char.Items != saved || w.groundSeq != 0 || e.pendingItemDropPage != nil {
					t.Error("须先整页验证，不能丢掉前面的未变物品，也不能丢掉替换品")
				}
			})
			w.ItemDropPage(a, p.Token)
			if !strings.Contains(fmtMsgs(ca.take()), "无效或已过期") {
				t.Error("失败的确认也必须消费 token")
			}
			flushSaves(w)
			if db.progress.Load() != 0 {
				t.Error("取消整单不应存档")
			}
		})
	}
}

func TestItemDropPageOtherPageChangesAllowed(t *testing.T) {
	w, a, _, ca, _, _ := pageDropPair(t)
	w.Do(func() { w.players[a].inv[9] = &Item{ID: pageDropItemID} })
	p := pageDropPreview(t, w, a, 0, ca)
	other := &Item{ID: pageDropItemID, Pile: 8}
	w.Do(func() { w.players[a].inv[24] = other })
	w.ItemDropPage(a, p.Token)
	w.Do(func() {
		if w.players[a].inv[9] != nil || w.players[a].inv[24] != other {
			t.Error("只复核并处理当前页，不影响其他页")
		}
	})
}

func TestItemDropPageBusy(t *testing.T) {
	cases := []struct {
		name string
		set  func(*entity, bool)
	}{
		{"fight", func(e *entity, on bool) {
			e.fight = nil
			if on {
				e.fight = &fight{}
			}
		}},
		{"watch", func(e *entity, on bool) {
			e.watch = nil
			if on {
				e.watch = &battleRoom{}
			}
		}},
		{"trade", func(e *entity, on bool) {
			e.trade = nil
			if on {
				e.trade = &trade{}
			}
		}},
		{"stall", func(e *entity, on bool) {
			e.stall = nil
			if on {
				e.stall = &vendorStall{}
			}
		}},
		{"buying", func(e *entity, on bool) {
			e.buying = nil
			if on {
				e.buying = &entity{}
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, a, _, ca, _, db := pageDropPair(t)
			w.Do(func() {
				e := w.players[a]
				e.inv[9] = &Item{ID: pageDropItemID}
				tc.set(e, true)
			})
			w.ItemDropPagePreview(a, 0)
			msgs := ca.take()
			errMsg, failed := find[*proto.Error](msgs)
			if _, ok := find[*proto.ItemDropPagePreview](msgs); ok || !failed || errMsg.Code != "item_drop_page" || !strings.Contains(errMsg.Message, "不能丢弃当前页") {
				t.Error("忙碌时应拒绝预览并结束客户端等待")
			}
			w.Do(func() {
				if w.players[a].pendingItemDropPage != nil {
					t.Error("忙碌时不能创建计划")
				}
				tc.set(w.players[a], false)
			})
			p := pageDropPreview(t, w, a, 0, ca)
			w.Do(func() { tc.set(w.players[a], true) })
			w.ItemDropPage(a, p.Token)
			if !strings.Contains(fmtMsgs(ca.take()), "不能丢弃当前页") {
				t.Error("预览后忙碌也必须拒绝确认")
			}
			w.Do(func() {
				e := w.players[a]
				if e.inv[9] == nil || w.groundSeq != 0 || e.pendingItemDropPage != nil {
					t.Error("忙碌不得丢弃且计划必须失效")
				}
				tc.set(e, false)
			})
			w.ItemDropPage(a, p.Token)
			if !strings.Contains(fmtMsgs(ca.take()), "重新确认") {
				t.Error("解除忙碌后必须重新预览")
			}
			flushSaves(w)
			if db.progress.Load() != 0 {
				t.Error("忙碌拒绝不得存档")
			}
		})
	}
}

func TestItemDropPageGroundCapacity(t *testing.T) {
	for _, capacity := range []int{0, 2, 8} {
		t.Run(fmt.Sprint(capacity), func(t *testing.T) {
			w, a, _, ca, _, db := pageDropPair(t)
			var before inventory
			var existing []*entity
			var seq, available int
			w.Do(func() {
				e := w.players[a]
				for slot := 9; slot < 24; slot++ {
					e.inv[slot] = &Item{ID: pageDropItemID, Pile: 3}
				}
				e.inv[23].Name = "*保护物"
				before = *e.inv
				for k := 0; k < 8; k++ {
					m := MOVE[(e.dir+k)%8]
					x, y := e.x+m[0], e.y+m[1]
					if !w.tileFree(e.floor, x, y, "item", "gold") {
						continue
					}
					if available < capacity {
						available++
						continue
					}
					// 道具和石币都占格，已有物不能被覆盖或合并。
					if k%2 == 0 {
						existing = append(existing, w.putGround(e.floor, x, y, "gold", "1 Stone", goldSmall, &ground{gold: 1}))
					} else {
						existing = append(existing, w.putGround(e.floor, x, y, "item", "已有物", 24050, &ground{item: &Item{ID: pageDropItemID}}))
					}
				}
				seq = w.groundSeq
			})
			if capacity == 2 && available != 2 {
				t.Fatal("测试地点需有至少两个可落地格")
			}
			p := pageDropPreview(t, w, a, 0, ca)
			w.ItemDropPage(a, p.Token)
			msgs := ca.take()
			want := fmt.Sprintf("丢弃 %d 格 / %d 件，保护 1 格，地面不足保留 %d 格", available, available*3, 14-available)
			if !strings.Contains(fmtMsgs(msgs), want) {
				t.Errorf("容量不足摘要应为 %s，实际 %s", want, fmtMsgs(msgs))
			}
			refreshes := 0
			if available > 0 {
				refreshes = 1
			}
			if pageDropInventoryCount(msgs) != refreshes {
				t.Error("只在物品有改变时一次刷新")
			}
			w.Do(func() {
				e := w.players[a]
				for slot := 9; slot < 24; slot++ {
					want := before[slot]
					if slot < 9+available {
						want = nil
					}
					if e.inv[slot] != want {
						t.Errorf("必须按格位顺序丢，剩余留在原格 %d", slot)
					}
				}
				if w.groundSeq-seq != available || len(w.groundAt(e.floor, e.x, e.y)) != 0 {
					t.Error("不可强占脚下或扩大落地容量")
				}
				for _, o := range existing {
					if w.floors[e.floor][o.id] != o || o.kind == "gold" && o.ground.gold != 1 {
						t.Error("不得覆盖已有地面物")
					}
				}
				for _, o := range w.floors[e.floor] {
					if o.id <= groundIDBase+seq || o.ground == nil {
						continue
					}
					if abs(o.x-e.x) > 1 || abs(o.y-e.y) > 1 {
						t.Error("只能使用周围八格")
					}
					index := o.id - groundIDBase - seq - 1
					if o.ground.item != before[9+index] || o.ground.item.Pile != 3 {
						t.Error("每格应按顺序整叠落地")
					}
				}
			})
			flushSaves(w)
			if db.progress.Load() != int64(refreshes) {
				t.Error("只有实际丢弃才存档一次")
			}
		})
	}
}

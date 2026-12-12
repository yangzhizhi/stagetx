package world

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 新人使者：四个村长家各一个；礼包只发一次（免气枪、50 万石币、这个人物能骑的老虎、5 个人龙礼盒）；
// 背包或宠物栏满了就整个不发；礼盒开出来的只会是五只普通人龙。
func newbieNPCs(t *testing.T, w *World) map[int]*entity {
	t.Helper()
	out := map[int]*entity{}
	w.Do(func() {
		for floor, es := range w.floors {
			for _, n := range es {
				if n.npc != nil && n.npc.Function == "NewGuest" {
					out[floor] = n
				}
			}
		}
	})
	return out
}

// newbieChar 在使者旁边建一个角色（形象 sprite）。
func newbieChar(t *testing.T, w *World, db store.Store, name string, sprite int, n *entity) (store.Character, *fakeClient) {
	t.Helper()
	acc, err := db.CreateAccount(context.Background(), name, "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateCharacter(context.Background(), store.Character{AccountID: acc.ID, Name: name, Sprite: sprite, Level: 1,
		Floor: n.floor, X: n.x + 1, Y: n.y, Vital: 20, Str: 20, Tgh: 10, Dex: 10, Earth: 10, Charm: data.InitialCharm})
	if err != nil {
		t.Fatal(err)
	}
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() { w.placeOnFloor(w.players[int(c.ID)], n.floor, n.x+1, n.y, 2) })
	cl.take()
	return c, cl
}

// strictTigerSprite 找一个只能骑一种颜色老虎的人物形象（各颜色的人物只能骑对应颜色的那只）。
func strictTigerSprite(g *data.Game) int {
	r := g.Ride
	for _, row := range r.PlayerColor {
		for i, base := range row {
			if base <= 0 || i >= len(r.CommonPets) || r.Sprite(base, base, r.CommonPets[i], 0) == 0 {
				continue
			}
			strict := true
			for j, pet := range r.CommonPets {
				if j != i && r.Sprite(base, base, pet, 0) != 0 {
					strict = false
				}
			}
			if strict {
				return base
			}
		}
	}
	return 0
}

func countGifts(inv []*Item) (gun, boxes int) {
	for _, it := range inv {
		if it == nil {
			continue
		}
		switch it.ID {
		case newbieGun:
			gun += it.count()
		case newbieBox:
			boxes += it.count()
		}
	}
	return
}

func TestNewbieGift(t *testing.T) {
	w, db, g := setup(t)
	npcs := newbieNPCs(t, w)
	if len(npcs) != len(data.Hometowns) {
		t.Fatalf("四个村长家都该有一个新人使者，实际 %d 个", len(npcs))
	}
	for _, h := range data.Hometowns {
		n := npcs[h.Floor]
		if n == nil {
			t.Fatalf("楼层 %d 没有新人使者", h.Floor)
		}
		if d := max(abs(n.x-h.X), abs(n.y-h.Y)); d > 2 {
			t.Errorf("楼层 %d 的使者离出生点 %d 格，太远", h.Floor, d)
		}
		if !g.Tiles.Walkable(g.Floors[h.Floor], n.x, n.y) {
			t.Errorf("楼层 %d 的使者站在不可走的格子上", h.Floor)
		}
	}
	n := npcs[data.Hometowns[0].Floor]
	sprite := strictTigerSprite(g)
	if sprite == 0 {
		t.Skip("没有只对应一种颜色老虎的人物形象")
	}
	c, cl := newbieChar(t, w, db, "newbie", sprite, n)
	id := int(c.ID)

	w.Talk(id, n.id)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || win.Seq != 2 || win.Buttons != BtnYesNo {
		t.Fatalf("使者应先询问是否领取：%+v", win)
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")

	var pet *Pet
	var gun, boxes, gold, ride, loyalty int
	w.Do(func() {
		e := w.players[id]
		gold = e.char.Gold
		gun, boxes = countGifts(e.inv[:])
		for _, p := range e.pets.Pets {
			if p != nil {
				pet = p
			}
		}
		if pet != nil {
			ride, loyalty = w.mountSprite(e, pet.Sprite), w.petLoyalty(e, pet)
			if info := w.rideInfo(e, pet); info != "ok" {
				t.Errorf("发的老虎应该拿到就能骑：%s", info)
			}
		}
		if !e.eventDone(newbieFlag) {
			t.Error("领过之后应记下旗标")
		}
		// 只发这个人物对应的那只：四色老虎里只有一只能骑。
		matched, mine := 0, 0
		for _, tid := range newbieTigers {
			img := g.Battle.Temps[g.Battle.Enemies[tid].TempNo].Image
			if w.mountSprite(e, img) != 0 {
				matched++
				mine = img
			}
		}
		if matched != 1 {
			t.Errorf("这个形象应只对应一只老虎，实际 %d 只", matched)
		} else if pet != nil && pet.Sprite != mine {
			t.Errorf("发的老虎形象 %d 不是这个人物对应的那只 %d", pet.Sprite, mine)
		}
	})
	if gold != newbieGold {
		t.Errorf("应发 %d 石币，实际 %d", newbieGold, gold)
	}
	if gun != 1 || boxes != newbieBoxN {
		t.Errorf("应有 1 把免气枪与 %d 个人龙礼盒，实际 %d / %d", newbieBoxN, gun, boxes)
	}
	if pet == nil {
		t.Fatal("应发一只老虎")
	}
	if ride == 0 || loyalty < 100 {
		t.Errorf("老虎应可骑且忠诚 100：可骑形象 %d，忠诚 %d", ride, loyalty)
	}
	if !strings.Contains(pet.Name, "新手") || pet.TempNo < 161 || pet.TempNo > 164 {
		t.Errorf("发的应是新手老虎：%s（模板 %d）", pet.Name, pet.TempNo)
	}

	// 存档里也要有。
	flushSaves(w)
	saved, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var items []*Item
	if err := json.Unmarshal([]byte(saved.Items), &items); err != nil {
		t.Fatal(err)
	}
	if sgun, sboxes := countGifts(items); saved.Gold != newbieGold || sgun != 1 || sboxes != newbieBoxN {
		t.Errorf("礼包没有存进档：gold=%d gun=%d boxes=%d", saved.Gold, sgun, sboxes)
	}
	if bag := parsePets(saved.Pets); bag.Pets[0] == nil || bag.Pets[0].TempNo < 161 || bag.Pets[0].TempNo > 164 {
		t.Errorf("老虎没有存进档：%s", saved.Pets)
	}

	// 只能领一次。
	cl.take()
	w.Talk(id, n.id)
	again, ok := find[*proto.NpcWindow](cl.take())
	if !ok || again.Seq != 1 || again.Buttons != BtnOK || !strings.Contains(again.Text, "已经领过") {
		t.Errorf("再领应被拒绝：%+v", again)
	}
	w.Do(func() {
		e := w.players[id]
		n := 0
		for _, p := range e.pets.Pets {
			if p != nil {
				n++
			}
		}
		if e.char.Gold != newbieGold || n != 1 {
			t.Errorf("重复领取又发了东西：gold=%d pets=%d", e.char.Gold, n)
		}
	})
}

func TestNewbieGiftRefusedWhenNoRoom(t *testing.T) {
	w, db, g := setup(t)
	n := newbieNPCs(t, w)[data.Hometowns[0].Floor]
	if n == nil {
		t.Fatal("没有新人使者")
	}
	sprite := strictTigerSprite(g)
	if sprite == 0 {
		sprite = 100000
	}
	filler := 0
	for id, d := range g.Items {
		if id > 0 && !d.DropAtLogout && id != newbieGun && id != newbieBox && (filler == 0 || id < filler) {
			filler = id
		}
	}
	if filler == 0 {
		t.Fatal("没有可填包的普通物品")
	}
	for _, tc := range []struct {
		name string
		fill func(*entity)
		want string
	}{
		{"fullbag", func(e *entity) {
			for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
				e.inv[slot] = &Item{ID: filler, Pile: 1}
			}
		}, "背包空间不足"},
		{"fullpets", func(e *entity) {
			for i := range e.pets.Pets {
				e.pets.Pets[i] = &Pet{Name: "占位", Level: 1, HP: 1, Vital: 1000, Str: 1000, Tgh: 1000, Dex: 1000}
			}
		}, "宠物栏已经满了"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, cl := newbieChar(t, w, db, tc.name, sprite, n)
			id := int(c.ID)
			w.Do(func() { tc.fill(w.players[id]) })
			w.Talk(id, n.id)
			win, ok := find[*proto.NpcWindow](cl.take())
			if !ok || win.Seq != 2 {
				t.Fatalf("应先询问：%+v", win)
			}
			w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
			reply, ok := find[*proto.NpcWindow](cl.take())
			if !ok || reply.Buttons != BtnOK || !strings.Contains(reply.Text, tc.want) {
				t.Fatalf("应拒绝并说明 %q：%+v", tc.want, reply)
			}
			w.Do(func() {
				e := w.players[id]
				if e.char.Gold != 0 || e.eventDone(newbieFlag) {
					t.Error("放不下时不能发钱也不能记旗标")
				}
				for _, it := range e.inv {
					if it != nil && (it.ID == newbieGun || it.ID == newbieBox) {
						t.Error("放不下时仍发了道具")
					}
				}
			})
		})
	}
}

func TestNewbieBoxGivesHumanDragon(t *testing.T) {
	w, db, g := setup(t)
	n := newbieNPCs(t, w)[data.Hometowns[0].Floor]
	if n == nil {
		t.Fatal("没有新人使者")
	}
	box := g.Items[newbieBox]
	if box == nil || box.UseFunc != "ITEM_MysteriousGift" {
		t.Fatalf("礼盒定义不对：%+v", box)
	}
	if box.Argument != "5|57|55|54|56|481" {
		t.Errorf("礼盒应在这五只人龙里随机：%q", box.Argument)
	}
	if box.MaxPile < newbieBoxN {
		t.Errorf("5 个礼盒应能叠在一格：MaxPile=%d", box.MaxPile)
	}
	for name, eid := range map[string]int{"利则诺顿": 54, "扬奇洛斯": 55, "邦浦洛斯": 56, "邦奇诺": 57, "布鲁顿": 481} {
		en := g.Battle.Enemies[eid]
		if en == nil || en.Name != name {
			t.Fatalf("敌人 %d 应是 %s：%+v", eid, name, en)
		}
		if en.LvMin != 1 || en.LvMax != 1 {
			t.Errorf("%s 应是 1 级：%d-%d", name, en.LvMin, en.LvMax)
		}
	}
	c, cl := newbieChar(t, w, db, "boxer", 100000, n)
	id := int(c.ID)
	w.Talk(id, n.id)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || win.Seq != 2 {
		t.Fatalf("应先询问：%+v", win)
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	cl.take()
	for i := 0; i < newbieBoxN; i++ {
		slot := -1
		w.Do(func() {
			for s, it := range w.players[id].inv {
				if it != nil && it.ID == newbieBox {
					slot = s
				}
			}
		})
		if slot < 0 {
			t.Fatalf("第 %d 个礼盒不见了", i+1)
		}
		w.ItemUse(id, slot, 0)
		cl.take()
	}
	w.Do(func() {
		e := w.players[id]
		pets, dragons := 0, 0
		for _, p := range e.pets.Pets {
			if p == nil {
				continue
			}
			pets++
			if p.TempNo >= 161 && p.TempNo <= 164 { // 礼包的老虎
				continue
			}
			dragons++
			if !strings.Contains("利则诺顿扬奇洛斯邦浦洛斯邦奇诺布鲁顿", p.Name) {
				t.Errorf("礼盒开出了不该有的宠物：%s（模板 %d）", p.Name, p.TempNo)
			}
			if p.TempNo < 91 || p.TempNo > 95 {
				t.Errorf("开出的宠物模板不对：%s（模板 %d）", p.Name, p.TempNo)
			}
		}
		if pets != newbieBoxN+1 || dragons != newbieBoxN {
			t.Errorf("5 个礼盒应开出 5 只人龙，加一只老虎共 %d 只，实际 %d 只 / 人龙 %d 只", newbieBoxN+1, pets, dragons)
		}
	})
}

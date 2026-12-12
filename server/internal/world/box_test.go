package world

import (
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 礼盒表：每组的权重合计 100，表里的道具都存在，礼盒本体与 79 级 MM 的敌人也在。
func TestBoxTables(t *testing.T) {
	_, _, g := setup(t)
	for _, tt := range []struct {
		name   string
		id     int
		groups []boxGroup
	}{{"普通", boxNormal, normalBox}, {"稀有", boxRare, rareBox}} {
		n := 0
		for _, grp := range tt.groups {
			n += grp.weight
			for _, id := range grp.items {
				if g.Items[id] == nil {
					t.Errorf("%s盒里的 %d 不存在", tt.name, id)
				}
			}
		}
		if n != 100 {
			t.Errorf("%s盒的权重合计 %d，应为 100", tt.name, n)
		}
		if d := g.Items[tt.id]; d == nil || d.UseFunc != "ITEM_useBattleBox" || d.Type != data.ItemOther {
			t.Errorf("%s盒 %d 的定义不对：%+v", tt.name, tt.id, d)
		}
	}
	en := g.Battle.Enemies[33001]
	if en == nil || en.TempNo != 401 || en.LvMin != 79 || en.LvMax != 79 {
		t.Fatalf("33001 应是 79 级的玛蕾菲雅（模板 401）：%+v", en)
	}
	if d := g.Items[30009]; d == nil || d.UseFunc != "ITEM_MysteriousGift" || d.Argument != "1|33001" {
		t.Fatalf("30009 应指向 33001：%+v", d)
	}
}

// 抽盒：每组抽到的次数应接近权重。
func TestBoxRoll(t *testing.T) {
	w, _, _ := setup(t)
	const n = 200000
	for _, tt := range []struct {
		name   string
		groups []boxGroup
	}{{"普通", normalBox}, {"稀有", rareBox}} {
		group := map[int]int{}
		for i, grp := range tt.groups {
			for _, id := range grp.items {
				group[id] = i
			}
		}
		got := make([]int, len(tt.groups))
		for i := 0; i < n; i++ {
			got[group[w.rollBox(tt.groups)]]++
		}
		for i, grp := range tt.groups {
			want := n * grp.weight / 100
			if got[i] < want*9/10 || got[i] > want*11/10 {
				t.Errorf("%s盒第 %d 组抽到 %d 次，应接近 %d", tt.name, i, got[i], want)
			}
		}
	}
}

// 开盒：礼盒一盒一格（不叠），开一次少一格、多一件表里的道具；道具栏满了打不开、礼盒留着。
func TestBoxOpen(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "opener", 1000, 47, 82)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	bag := func() map[int]*Item {
		m := map[int]*Item{}
		w.Do(func() {
			for i, it := range w.players[id].inv {
				if it != nil {
					m[i] = it
				}
			}
		})
		return m
	}
	inBox := map[int]bool{}
	for _, grp := range normalBox {
		for _, x := range grp.items {
			inBox[x] = true
		}
	}
	w.Do(func() {
		e := w.players[id]
		for i := 0; i < 12; i++ {
			w.addItem(e.inv, w.newItem(g.Items[boxNormal]))
		}
	})
	if b := bag(); len(b) != 12 {
		t.Fatalf("12 个礼盒应各占一格：%+v", b)
	}
	for s, it := range bag() {
		if it.ID != boxNormal || it.count() != 1 {
			t.Fatalf("礼盒不该叠在一起：格 %d %+v", s, it)
		}
	}
	cl.take()
	w.ItemUse(id, data.EquipSlots, 0)
	b := bag()
	if b[data.EquipSlots] != nil {
		t.Fatalf("开一次那一格应空掉：%+v", b[data.EquipSlots])
	}
	if len(b) != 12 || b[data.EquipSlots+12] == nil || !inBox[b[data.EquipSlots+12].ID] {
		t.Fatalf("应多出一件普通盒里的道具：%+v", b)
	}
	if !strings.Contains(fmtMsgs(cl.take()), "打开普通战斗礼盒") {
		t.Fatal("应说出打开了礼盒、得到什么")
	}
	// 道具栏满了：打不开，礼盒留着
	w.Do(func() {
		e := w.players[id]
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] == nil {
				e.inv[i] = w.newItem(g.Items[20296])
			}
		}
	})
	cl.take()
	w.ItemUse(id, data.EquipSlots+1, 0)
	if it := bag()[data.EquipSlots+1]; it == nil || it.ID != boxNormal {
		t.Fatal("道具栏满了礼盒不该被用掉")
	}
	if !strings.Contains(fmtMsgs(cl.take()), "道具栏已满") {
		t.Fatal("应提示道具栏已满")
	}
}

// 掉落：两万场里普通盒约 100 个、稀有盒约 4 个，稀有盒掉落时有全服公告。
func TestBoxDrop(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "winner", 1000, 47, 82)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	normal, rare, announced := 0, 0, false
	w.Do(func() {
		e := w.players[id]
		for i := 0; i < 20000; i++ {
			switch w.dropBox(e) {
			case g.Items[boxNormal].Name:
				normal++
			case g.Items[boxRare].Name:
				rare++
			}
			for s := range e.inv {
				e.inv[s] = nil
			}
			for _, m := range cl.take() {
				if cm, ok := m.(*proto.ChatMsg); ok && cm.Channel == "world" && strings.Contains(cm.Text, g.Items[boxRare].Name) {
					announced = true
				}
			}
		}
	})
	if normal < 60 || normal > 160 {
		t.Errorf("两万场掉了 %d 个普通盒，应在 100 上下", normal)
	}
	if rare < 1 || rare > 12 {
		t.Errorf("两万场掉了 %d 个稀有盒，应在 4 上下", rare)
	}
	if rare > 0 && !announced {
		t.Error("稀有盒掉落应有全服公告")
	}
}

// 79 级满灵石 MM 宠物包（30009）：开出来的是 79 级、模板 401 的玛蕾菲雅。
func TestBoxMarefia79(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "reborner", 1000, 47, 82)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	slot := bagSlot(w, id, g.Items[30009])
	cl.take()
	w.ItemUse(id, slot, 0)
	var pet *Pet
	w.Do(func() {
		for _, p := range w.players[id].pets.Pets {
			if p != nil {
				pet = p
			}
		}
	})
	if pet == nil || pet.TempNo != 401 || pet.Level != 79 || pet.Owner != c.ID {
		t.Fatalf("应是自己的 79 级玛蕾菲雅（模板 401）：%+v", pet)
	}
	if !strings.Contains(fmtMsgs(cl.take()), "拿到") {
		t.Fatal("应说拿到宠物")
	}
}

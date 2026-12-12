package world

import (
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 战斗掉落礼盒：每场胜利给每个还活着的玩家各判一次（先判稀有、再判普通）；
// 打开时按组别的权重抽一组，组里每样等概率。
const (
	boxNormal     = 30004 // 普通战斗礼盒
	boxRare       = 30005 // 稀有战斗礼盒
	boxNormalRate = 200   // 普通盒：每 200 场胜利掉 1 个
	boxRareRate   = 5000  // 稀有盒：每 5000 场胜利掉 1 个
)

// boxGroup 是盒子里的一组：weight 是这一组占整个盒子的百分比，items 里每样等概率。
type boxGroup struct {
	weight int
	items  []int
}

var (
	// 普通盒：石币、声望、经验道具各 30%，装备与 1 级 MM 宠物包共 10%（17 样平分）。
	normalBox = []boxGroup{
		{30, []int{20807, 30006, 24141}},
		{30, []int{30007, 26095, 30008}},
		{30, []int{24145, 20580, 1508, 20594, 2789}},
		{10, []int{14031, 14091, 14331, 14391, 14631, 14691, 15231, 15291, 16431, 16491, 16731, 16791, 17051, 17151, 17551, 17651, 30003}},
	}
	// 稀有盒：骑乘书 80%（20 本平分）、79 级满灵石 MM 宠物包 5%、宠物盒 15%（13 个平分）。
	rareBox = []boxGroup{
		{80, []int{26000, 26001, 26002, 26003, 26004, 26005, 26006, 26007, 26008, 26009, 26010, 26011, 26012, 26013, 26014, 26015, 26017, 26019, 26020, 20296}},
		{5, []int{30009}},
		{15, []int{25803, 25805, 25806, 25807, 25808, 25828, 25836, 25844, 25812, 25823, 25826, 25829, 25820}},
	}
)

// rollBox 按权重抽一组，再在组里等概率抽一样，回传道具编号。
func (w *World) rollBox(groups []boxGroup) int {
	n := 0
	for _, g := range groups {
		n += g.weight
	}
	r := w.rnd.IntN(n)
	for _, g := range groups {
		if r < g.weight {
			return g.items[w.rnd.IntN(len(g.items))]
		}
		r -= g.weight
	}
	return 0
}

// dropBox 是战斗胜利后的礼盒掉落：先判稀有、再判普通。拿到时回传礼盒的名字，没拿到回空字串。
func (w *World) dropBox(e *entity) string {
	id := 0
	switch {
	case w.rnd.IntN(boxRareRate) == 0:
		id = boxRare
	case w.rnd.IntN(boxNormalRate) == 0:
		id = boxNormal
	}
	def := w.game.Items[id]
	if id == 0 || def == nil {
		return ""
	}
	if w.addItem(e.inv, w.newItem(def)) < 0 {
		w.itemMsg(e, "道具栏已满，没拿到"+def.Name+"。")
		return ""
	}
	e.char.Items = e.inv.String()
	w.sendInventory(e)
	w.sysMsg(e, "战斗胜利，掉落了"+def.Name+"！", colorYellow)
	if id == boxRare {
		cm := &proto.ChatMsg{Channel: "world", Text: "【公告】" + e.char.Name + "在战斗中获得了" + def.Name + "！", Color: 4}
		for _, p := range w.players {
			p.client.Send(cm)
		}
	}
	return def.Name
}

// useBattleBox 是 ITEM_useBattleBox：打开战斗礼盒给一件道具；道具栏满了礼盒原样留着。
func (w *World) useBattleBox(e *entity, slot int, def *data.ItemDef) {
	var groups []boxGroup
	switch def.ID {
	case boxNormal:
		groups = normalBox
	case boxRare:
		groups = rareBox
	default:
		return
	}
	item := w.game.Items[w.rollBox(groups)]
	if item == nil {
		w.sysMsg(e, "礼盒里的道具不见了。", colorWhite)
		return
	}
	if w.addItem(e.inv, w.newItem(item)) < 0 {
		w.sysMsg(e, "道具栏已满，礼盒打不开。", colorYellow)
		return
	}
	w.useUp(e, slot)
	w.sysMsg(e, "打开"+def.Name+"，得到"+item.Name+"！", colorYellow)
	w.itemsChanged(e)
}

package world

import (
	"fmt"
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// 新人使者：四个村长家各站一个（出生点左边一格，面朝出生点），每个角色只能领一次新人礼包：
// 恩惠lv2之枪(免气)、50 万石币、一只这个人物能骑的老虎、5 个人龙礼盒。

const (
	newbieFlag = 315    // 事件旗标：礼包领过了（256 以上，转生不会清掉）
	newbieGun  = 24137  // 恩惠lv2之枪(免气)
	newbieBox  = 30002  // 人龙礼盒（开出一只随机普通人龙）
	newbieGold = 500000
	newbieBoxN = 5
)

// newbieTigers 是四色新手老虎：给新手的贝鲁卡、贝鲁伊卡、格鲁西斯、金格萨贝鲁。
var newbieTigers = []int{2481, 2482, 2483, 2484}

// newbieSpots：楼层、x、y、方向（客户端方向 5 朝右，对着出生点）。
var newbieSpots = [][4]int{{1006, 14, 22, 5}, {2006, 19, 16, 5}, {3006, 20, 16, 5}, {4006, 13, 20, 5}}

func (w *World) addNewbieNPCs(id int) {
	for _, s := range newbieSpots {
		if w.game.Floors[s[0]] == nil {
			continue
		}
		n := &data.NPC{Floor: s[0], X: s[1], Y: s[2], Dir: s[3], Sprite: 100461, Name: "新人使者", Function: "NewGuest"}
		w.addToFloor(&entity{id: id, kind: "npc", name: n.Name, sprite: n.Sprite, floor: n.Floor, x: n.X, y: n.Y, dir: n.Dir, npc: n})
		id++
	}
}

func (w *World) newbieMessage(p, n *entity, text string) {
	w.sendWindow(p, n, "message", BtnOK, 1, text)
}

func (w *World) newbieOpen(p, n *entity) {
	if p.eventDone(newbieFlag) {
		w.newbieMessage(p, n, "　　新人礼包每个角色只能领一次，\n　　你已经领过了。")
		return
	}
	w.sendWindow(p, n, "message", BtnYesNo, 2, "　　欢迎来到石器时代！\n\n"+
		"　　这是给你的新人礼包：\n"+
		"　　· 恩惠lv2之枪(免气) ×1\n"+
		"　　· 石币 500000\n"+
		"　　· 一只你可以骑乘的老虎\n"+
		"　　· 人龙礼盒 ×5\n\n"+
		"　　每个角色只能领取一次，现在就领吗？")
}

func (w *World) newbieReply(p, n *entity, win *npcWindow, button int, arg string) {
	if p.busy() || win.seq != 2 || button != BtnYes {
		return
	}
	if p.eventDone(newbieFlag) {
		w.newbieOpen(p, n)
		return
	}
	if !w.newbieReady() {
		w.newbieMessage(p, n, "新人礼包资料尚未就绪，请稍后再试。")
		return
	}
	if p.pets.free() < 0 {
		w.newbieMessage(p, n, "宠物栏已经满了，先腾出一格再来领礼包。")
		return
	}
	pet := w.newbieTiger(p)
	if pet == nil {
		w.newbieMessage(p, n, "你的角色形象没有对应的可骑老虎，\n礼包暂时无法发放，请联系管理员。")
		return
	}
	// 先在副本上试放，全部放得下才交付。
	inv := parseInventory(p.inv.String())
	copy(inv[:data.EquipSlots], p.inv[:data.EquipSlots])
	items := []*Item{w.newItem(w.game.Items[newbieGun])}
	for i := 0; i < newbieBoxN; i++ {
		items = append(items, w.newItem(w.game.Items[newbieBox]))
	}
	for _, it := range items {
		if w.addItem(inv, it) < 0 {
			w.newbieMessage(p, n, "背包空间不足，先腾出空位再来领礼包。")
			return
		}
	}
	p.inv = inv
	gold := min(maxGold(p.char.Trans), p.char.Gold+newbieGold) - p.char.Gold
	p.char.Gold += gold
	w.addPet(p, pet)
	p.setEventDone(newbieFlag)
	w.itemsChanged(p)
	w.petsChanged(p)
	w.sysMsg(p, fmt.Sprintf("获得新人礼包：%s、石币%d、%s、人龙礼盒×%d。", w.game.Items[newbieGun].Name, gold, pet.displayName(), newbieBoxN), colorYellow)
	w.newbieMessage(p, n, "　　新人礼包已经放到你身上了！\n\n"+
		"　　老虎在宠物窗口点骑乘钮就能骑，\n　　人龙礼盒打开后随机得到一只人龙。\n\n"+
		"　　祝你玩得愉快！")
}

// newbieReady：枪与礼盒都在，礼盒的参数与能开出的人龙都对得上，四只新手老虎也都在。
func (w *World) newbieReady() bool {
	if w.game.Battle == nil || w.game.Ride == nil {
		return false
	}
	if w.game.Items[newbieGun] == nil {
		return false
	}
	box := w.game.Items[newbieBox]
	if box == nil || box.UseFunc != "ITEM_MysteriousGift" {
		return false
	}
	parts := strings.Split(box.Argument, "|")
	if len(parts) < 2 || data.Atoi(parts[0]) != len(parts)-1 {
		return false
	}
	for _, s := range parts[1:] {
		e := w.game.Battle.Enemies[data.Atoi(s)]
		if e == nil || w.game.Battle.Temps[e.TempNo] == nil {
			return false
		}
	}
	for _, id := range newbieTigers {
		e := w.game.Battle.Enemies[id]
		if e == nil || w.game.Battle.Temps[e.TempNo] == nil {
			return false
		}
	}
	return true
}

// newbieTiger 挑一只这个人物现在就能骑的老虎：四色老虎各颜色的人物只能骑对应颜色的那只，
// 忠诚度直接拉满（CHAR_VARIABLEAI 拉到底），拿到就能骑。挑不到回 nil。
func (w *World) newbieTiger(p *entity) *Pet {
	for _, id := range newbieTigers {
		en := w.game.Battle.Enemies[id]
		if w.mountSprite(p, w.game.Battle.Temps[en.TempNo].Image) == 0 {
			continue
		}
		pet := w.petFromEnemy(en)
		pet.VariableAI = battle.MaxVariableAI
		if w.rideInfo(p, pet) == "ok" {
			return pet
		}
	}
	return nil
}

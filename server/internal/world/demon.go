package world

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const (
	demonMinLevel   = 120 // 参战门槛，也是普通难度的建议等级
	demonDailyLimit = 3
)

var demonZone = time.FixedZone("北京时间", 8*60*60)
var demonNormalBoxes = []int{25816, 25820, 25821, 25824, 25825, 25827}
var demonRareBoxes = []int{25801, 25802, 25804, 25814, 25815, 26041}

type demonState struct {
	Day     string `json:"day"`
	Wins    int    `json:"wins"`
	Pending []int  `json:"pending,omitempty"`
}

type demonBattle struct {
	boss     *battle.Fighter
	enraged  bool
	announce bool // 回合中途触发时，等这一回合的演出发出去再提示
	eligible map[int64]bool
}

func (s demonState) String() string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (w *World) demonState(p *entity) (demonState, error) {
	var s demonState
	if p.char.DemonChallenge != "" {
		if err := json.Unmarshal([]byte(p.char.DemonChallenge), &s); err != nil {
			return s, err
		}
	}
	today := w.now().In(demonZone).Format("20060102")
	if s.Day != today {
		s.Day, s.Wins = today, 0
	}
	return s, nil
}

func (w *World) addDemonNPC(id int) {
	if w.game.Floors[2000] == nil {
		return
	}
	// 渔村医院门口：(73,92) 是进 2005 渔村医院的传送点，站它左边两格，不挡门
	n := &data.NPC{Floor: 2000, X: 71, Y: 92, Dir: 4, Sprite: 100407, Name: "魔王挑战使者", Function: "DemonChallenge"}
	w.addToFloor(&entity{id: id, kind: "npc", name: n.Name, sprite: n.Sprite, floor: n.Floor, x: n.X, y: n.Y, dir: n.Dir, npc: n})
}

func (w *World) demonOpen(p, n *entity) {
	s, err := w.demonState(p)
	if err != nil {
		w.demonMessage(p, n, "奖励记录暂时无法读取，请稍后再试。")
		return
	}
	w.sendWindow(p, n, "select", BtnCancel, 1, fmt.Sprintf("5\n魔王挑战 · 北京时间0点重置\n%d级起 · 单人/双人，队长发起\n今日获奖 %d/%d · 待领 %d 盒\n每胜1盒 · 两档均有30%%稀有\n半血狂暴，失败不扣次数/经验\n普通挑战（建议%d级）\n困难挑战（建议140级）\n领取待领盒子", demonMinLevel, s.Wins, demonDailyLimit, len(s.Pending), demonMinLevel))
}

func (w *World) demonMessage(p, n *entity, text string) {
	w.sendWindow(p, n, "message", BtnOK, 4, text)
}

func (w *World) demonMembers(p *entity) ([]*entity, string) {
	if p.isFollower() {
		return nil, "请由队长发起魔王挑战。"
	}
	members := []*entity{p}
	if p.party != nil {
		members = nil
		for _, m := range p.party.slots {
			if m != nil {
				members = append(members, m)
			}
		}
	}
	if len(members) > 2 {
		return nil, "魔王挑战只支持单人或双人。"
	}
	for _, m := range members {
		if m.busy() || m.floor != p.floor || chebyshev(m, p) > 3 {
			return nil, "请让全部队员在附近，且不在忙碌中。"
		}
		if m.char.Level < demonMinLevel {
			return nil, fmt.Sprintf("全部参战角色必须达到%d级。", demonMinLevel)
		}
		s, err := w.demonState(m)
		if err != nil {
			return nil, "队员奖励记录暂时无法读取。"
		}
		if s.Wins >= demonDailyLimit {
			return nil, fmt.Sprintf("有队员今日已获奖%d次，明天再来。", demonDailyLimit)
		}
	}
	return members, ""
}

func (w *World) demonReply(p, n *entity, win *npcWindow, button int, arg string) {
	if p.busy() {
		return
	}
	if win.seq == 1 {
		if button != 0 {
			return
		}
		choice, err := strconv.Atoi(arg)
		if err != nil || choice < 1 || choice > 3 {
			return
		}
		if choice == 3 {
			w.demonClaim(p)
			w.demonOpen(p, n)
			return
		}
		members, msg := w.demonMembers(p)
		if msg != "" {
			w.demonMessage(p, n, msg)
			return
		}
		mode := "普通"
		if choice == 2 {
			mode = "困难"
		}
		w.sendWindow(p, n, "message", BtnYesNo, choice+1, fmt.Sprintf("%s魔王 · %d人挑战\n魔王+两护卫，半血后狂暴\n狂暴：攻击+50%%，敏捷+20%%\n每胜1盒，稀有概率30%%\n每天最多%d次，失败不扣次\n逃跑/离线/击飞者无奖励\n满包保留，可找使者领取\n是否开始？", mode, len(members), demonDailyLimit))
		for _, m := range members {
			p.window.ids = append(p.window.ids, int(m.char.ID))
		}
		return
	}
	if (win.seq != 2 && win.seq != 3) || button != BtnYes {
		return
	}
	members, msg := w.demonMembers(p)
	if msg != "" {
		w.demonMessage(p, n, msg)
		return
	}
	ids := make([]int, len(members))
	for i, m := range members {
		ids[i] = int(m.char.ID)
	}
	if !slices.Equal(ids, win.ids) {
		w.demonMessage(p, n, "队伍已改变，请重新选择挑战。")
		return
	}
	w.startDemon(p, n, members, win.seq == 3)
}

func (w *World) demonDataReady() bool {
	if w.game.Battle == nil {
		return false
	}
	for _, pool := range [][]int{demonNormalBoxes, demonRareBoxes} {
		for _, id := range pool {
			d := w.game.Items[id]
			if d == nil || d.UseFunc != "ITEM_MysteriousGift" {
				return false
			}
			parts := strings.Split(d.Argument, "|")
			if len(parts) < 2 || data.Atoi(parts[0]) != len(parts)-1 {
				return false
			}
			for _, s := range parts[1:] {
				e := w.game.Battle.Enemies[data.Atoi(s)]
				if e == nil || w.game.Battle.Temps[e.TempNo] == nil {
					return false
				}
			}
		}
	}
	return true
}

func (w *World) startDemon(p, n *entity, members []*entity, hard bool) {
	if !w.demonDataReady() {
		w.demonMessage(p, n, "挑战资料尚未就绪，请稍后再试。")
		return
	}
	enemies := w.demonEnemies(hard, len(members))
	for _, m := range members {
		m.stay, m.stayUI, m.window = false, false, nil
	}
	w.startBattleWith(p, enemies, n, func(string, []*entity) {})
	room := p.fight.room
	room.demon = &demonBattle{boss: enemies[0], eligible: map[int64]bool{}}
	for _, m := range members {
		room.demon.eligible[m.char.ID] = true
	}
	room.b.CanCapture = func(*battle.Fighter, *battle.Fighter) bool { return false }
	room.b.AfterAct = func(*battle.Fighter) { w.demonRage(room, true) }
}

func (w *World) demonEnemies(hard bool, players int) []*battle.Fighter {
	// 门槛从 80 提到 120 后按角色属性成长等比放大（每级 3 点）：普通 ×1.5（80→120 级），困难 ×1.4（100→140 级）
	level, hp, atk, def, quick := 130, 7200, 450, 210, 225
	guardHP, guardAtk, guardDef, guardQuick := 2100, 300, 180, 180
	exp, name := 2400, "深渊魔王"
	if hard {
		level, hp, atk, def, quick = 150, 10640, 588, 280, 280
		guardHP, guardAtk, guardDef, guardQuick = 3080, 392, 224, 224
		exp, name = 6000, "深渊魔王·困难"
	}
	makeEnemy := func(slot int, name string, sprite, hp, atk, def, quick, exp int) *battle.Fighter {
		if players == 2 {
			hp, atk = hp*17/10, atk*115/100
		}
		f := &battle.Fighter{Slot: slot, Name: name, Sprite: sprite, Level: level,
			HP: hp, MaxHP: hp, Atk: atk, Def: def, Quick: quick, Exp: exp, Weapon: -1,
			Tactics: "at:100;1;1", Base: [4]float64{30000, 20000, 18000, 15000}}
		for i := battle.StPoison; i <= battle.StConfusion; i++ {
			f.Resist[i] = 40
		}
		return f
	}
	boss := makeEnemy(15, name, 101444, hp, atk, def, quick, exp)
	guard := makeEnemy(16, "魔王近卫", 102039, guardHP, guardAtk, guardDef, guardQuick, exp/4)
	vanguard := makeEnemy(17, "魔王先锋", 102040, guardHP, guardAtk, guardDef, guardQuick, exp/4)
	boss.Tactics = "at:65;1;1|wa:20;15"
	boss.Skills[0], boss.Skills[1] = w.game.Battle.Skills[605], w.game.Battle.Skills[505]
	guard.Tactics = "at:80;1;1|wa:20"
	guard.Skills[0] = w.game.Battle.Skills[90]
	return []*battle.Fighter{boss, guard, vanguard}
}

// demonRage 在回合开始时（mid 为 false）与每次行动之后（mid 为 true）检查：魔王第一次掉到半血以下就进入狂暴，
// 攻击 +50%、敏捷 +20%，整场只触发一次。回合中途触发时当回合剩下的行动立刻按狂暴后的数值计算，
// 提示语等这一回合的演出发出去之后再说（demonAnnounce），免得先于造成伤害的那一下出现。
func (w *World) demonRage(room *battleRoom, mid bool) {
	d := room.demon
	if d == nil || d.enraged || !d.boss.Alive() || d.boss.HP*2 > d.boss.MaxHP {
		return
	}
	d.enraged = true
	d.boss.FixAtk, d.boss.FixQuick = d.boss.FixAtk*150/100, d.boss.FixQuick*120/100
	d.boss.Atk, d.boss.Quick = d.boss.Atk*150/100, d.boss.Quick*120/100
	if mid {
		d.announce = true
		return
	}
	w.demonAnnounce(room)
}

func (w *World) demonAnnounce(room *battleRoom) {
	for _, m := range room.members {
		w.sysMsg(m, "魔王陷入狂暴！攻击提升50%，敏捷提升20%！", colorRed)
	}
}

func (w *World) demonBox() int {
	pool := demonNormalBoxes
	if w.rnd.IntN(100) < 30 {
		pool = demonRareBoxes
	}
	return pool[w.rnd.IntN(len(pool))]
}

func (w *World) demonAward(e *entity, ft *fight) {
	d := ft.room.demon
	if !d.eligible[e.char.ID] {
		return
	}
	delete(d.eligible, e.char.ID)
	s, err := w.demonState(e)
	if err != nil || s.Wins >= demonDailyLimit {
		return
	}
	id := w.demonBox()
	s.Wins++
	s.Pending = append(s.Pending, id)
	e.char.DemonChallenge = s.String()
	quality := "普通"
	if slices.Contains(demonRareBoxes, id) {
		quality = "稀有"
	}
	w.sysMsg(e, fmt.Sprintf("魔王挑战胜利！获得%s奖励：%s；今日 %d/%d 次。", quality, w.game.Items[id].Name, s.Wins, demonDailyLimit), colorYellow)
	w.demonClaim(e)
}

func (w *World) demonClaim(e *entity) {
	s, err := w.demonState(e)
	if err != nil || len(s.Pending) == 0 {
		w.sysMsg(e, "暂无可领取的魔王奖励。", colorYellow)
		return
	}
	inv := parseInventory(e.inv.String())
	copy(inv[:data.EquipSlots], e.inv[:data.EquipSlots])
	n := 0
	for _, id := range s.Pending {
		def := w.game.Items[id]
		if def == nil || w.addItem(inv, w.newItem(def)) < 0 {
			break
		}
		n++
	}
	s.Pending = s.Pending[n:]
	c := e.char
	c.Items, c.DemonChallenge = inv.String(), s.String()
	// 与旧存档排在同一队列，背包和待领记录必须一次提交，成功前不交付物品。
	done := make(chan error, 1)
	w.enqueue("prog:"+strconv.FormatInt(c.ID, 10), func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done <- w.db.SaveProgress(ctx, c)
	})
	if err := <-done; err != nil {
		w.log.Error("保存魔王奖励失败", "char", c.ID, "err", err)
		w.sysMsg(e, "奖励尚未交付，请稍后找使者领取。", colorYellow)
		return
	}
	e.char, e.inv = c, inv
	if n > 0 {
		w.sendInventory(e)
		w.sysMsg(e, fmt.Sprintf("已领取 %d 个魔王宠物盒子。", n), colorYellow)
	}
	if len(s.Pending) > 0 {
		w.sysMsg(e, fmt.Sprintf("背包空间不足，保留 %d 盒，腾出空位后找使者领取。", len(s.Pending)), colorYellow)
	}
}

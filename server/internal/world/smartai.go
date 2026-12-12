package world

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// 服务端代打（额外新功能）：玩家在战斗设定里打开"服务端代打"后，轮到下指令而客户端没送指令时，由这里决定人与宠物的指令。
// 客户端的自动战斗与自动遇敌都跑在 requestAnimationFrame 上，锁屏、显示器熄灭或标签页切到后台时浏览器不再回调，
// 客户端就既不走路也不下指令；这一份是 client/src/aismart.ts 的移植，逻辑相同，设定用预设值：
// 补血时机 30%、打不过就逃跑、智能判断时可以用精灵进攻、不自动抓宠（抓宠要看着挑）。
// 学习（aismart.ts 的 AiMemory 存在 localStorage）没有移植，估值一律用"没学到时按等级估"的预设。

const (
	aiHealAt   = 30  // 补血时机：HP 低于这个百分比就补
	aiMaxTurns = 100 // 一场战斗超过这么多回合还没打完就当僵局，逃掉
)

// 宠物技能的种类（按 petskill2.txt 的函数名）
var (
	petGuard  = map[string]bool{"PETSKILL_Guardian": true}
	petDefend = map[string]bool{"PETSKILL_NormalGuard": true, "PETSKILL_SetDuck": true, "PETSKILL_Barrier": true}
	// 不自动用的：离场、偷窃、拐走、变猪、变身、骑乘、地图技能、牺牲自己、挑衅、什么都不做、手下留情等
	petAvoid = map[string]bool{
		"PETSKILL_Retrace": true, "PETSKILL_Steal": true, "PETSKILL_Steal2": true, "PETSKILL_StealMoney": true,
		"PETSKILL_Abduct": true, "PETSKILL_Temptation": true, "PETSKILL_BecomePig": true, "PETSKILL_Vary": true,
		"PETSKILL_Ride": true, "PETSKILL_Merge": true, "PETSKILL_Inslay": true, "PETSKILL_Upinslay": true,
		"PETSKILL_Sacrifice": true, "PETSKILL_ProvokeFight": true, "PETSKILL_None": true, "PETSKILL_Regret": true,
		"PETSKILL_Take": true, "PETSKILL_Relifeact": true, "PETSKILL_Nocast": true, "PETSKILL_SetMagicPet": true,
		"PETSKILL_BattleModel": true, "PETSKILL_Hector": true, "PETSKILL_Lighttakeed": true, "PETSKILL_Mucus": true,
		"PETSKILL_Sars": true, "PETSKILL_ShowMercy": true,
	}
	// 麻、眠、石、障：不能行动
	aiDisabled = map[int]bool{battle.StParalysis: true, battle.StSleep: true, battle.StStone: true, battle.StBarrier: true}
	statusChar = map[int]string{battle.StPoison: "毒", battle.StParalysis: "麻", battle.StSleep: "眠", battle.StStone: "石",
		battle.StDrunk: "醉", battle.StConfusion: "乱", battle.StDeepPoison: "毒"}
	reAtkPct = regexp.MustCompile(`攻%([+-]\d+)`)
	reHeal   = regexp.MustCompile(`回复\D*(\d+)`)
	reNumber = regexp.MustCompile(`(\d+)`)
)

// aiFighter 是一个战斗位置现在的样子（智能战斗只看这些）。
type aiFighter struct {
	slot, hp, maxHp, mp, level, status int
	rideHp, rideMaxHp                  int
	gone, player                       bool
	name                               string
}

// aiItem 是道具栏里的一格：装备着的道具带的咒术（magic）才有 magic* 字段。
type aiItem struct {
	slot                             int
	name, memo                       string
	magic, magicFunc, magicOption    string
	magicTarget, magicField, magicMp int
}

type aiSkill struct {
	slot, id, field, target int
	name, fn, option        string
}

type aiPet struct {
	slot   int
	name   string
	atk    int
	skills []aiSkill
}

// aiCmd 是决定出来的指令：人的 kind/target/item 与这只宠物的 [技能格位, 目标]。
type aiCmd struct {
	kind   string // magic / item / attack / guard / capture / escape / none / skip
	target int
	item   int
	pet    [2]int
}

type aiContext struct {
	me           int
	fighters     [battle.Slots]*aiFighter
	inv          []aiItem
	myAtk        int
	pet          *aiPet
	player       *aiCmd // 主人已经选好的行动（其余的宠物沿用，不再重选）
	capturePlace bool
	noEscape     bool
}

type aiHit struct {
	slot int
	dmg  float64
}

type aiPlan struct {
	value        float64
	kind         string
	target, item int
	hits         []aiHit
}

type aiNeed struct {
	x             *aiFighter
	lethal        bool
	deficit, need float64
}

func aiAtoi(s string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return n
}

// healAmount 是道具说明里"回复"后面的数字（道具的回复量），没有就当 100。
func healAmount(it aiItem) float64 {
	if m := reHeal.FindStringSubmatch(it.memo); m != nil {
		return aiAtoi(m[1])
	}
	if m := reNumber.FindStringSubmatch(it.memo); m != nil {
		return aiAtoi(m[1])
	}
	return 100
}

// petSkillPrior 是技能 option 里的"攻%±N"（攻击力倍率）与连击次数，当作学到之前的估计。
func petSkillPrior(sk aiSkill) float64 {
	k := 1.0
	if m := reAtkPct.FindStringSubmatch(sk.option); m != nil {
		k = 1 + aiAtoi(m[1])/100
	}
	if sk.fn == "PETSKILL_ContinuationAttack" {
		n := aiAtoi(sk.option)
		if n < 1 {
			n = 2
		}
		k *= n * 0.6
	}
	if sk.fn == "PETSKILL_AttackMagic" {
		k *= 0.8
	}
	return k
}

// pickBy 挑够补满的最小的那一个（amount 升序里第一个够的），都不够就挑最大的。
func pickBy(list []aiItem, amount func(aiItem) float64, deficit float64) *aiItem {
	if len(list) == 0 {
		return nil
	}
	asc := append([]aiItem(nil), list...)
	sort.SliceStable(asc, func(i, j int) bool { return amount(asc[i]) < amount(asc[j]) })
	for i := range asc {
		if amount(asc[i]) >= deficit {
			return &asc[i]
		}
	}
	return &asc[len(asc)-1]
}

// smartChoose 决定这一回合：补血、复活、解状态、补气这些紧急的事先做，其余照估值挑最划算的进攻。
func smartChoose(c aiContext) aiCmd {
	out := aiCmd{kind: "none", target: -1, item: -1, pet: [2]int{-1, -1}}
	me, pet := c.me, -1
	if c.pet != nil {
		pet = c.pet.slot
	}
	mine := func(i int) bool { return (i < 10) == (me < 10) }
	if c.player != nil {
		out.kind, out.target, out.item = c.player.kind, c.player.target, c.player.item
		if out.kind == "escape" {
			return out
		}
	}
	side, otherSide := 20, 21
	if me >= 10 {
		side, otherSide = 21, 20
	}
	f := func(i int) *aiFighter {
		x := c.fighters[i]
		if x == nil || x.gone {
			return nil
		}
		return x
	}
	meF := f(me)
	if meF == nil {
		out.kind = "skip"
		return out
	}
	// 倒地不是离场：人物不能行动，但活着的宠物照常估值。
	if meF.hp <= 0 {
		out.kind, out.target, out.item = "skip", -1, -1
	}
	var allies, aliveAllies, enemies []*aiFighter
	for i := range c.fighters {
		x := c.fighters[i]
		if x == nil || x.gone || !mine(i) {
			continue
		}
		allies = append(allies, x)
		if x.hp > 0 {
			aliveAllies = append(aliveAllies, x)
		}
	}
	for i := range c.fighters {
		x := c.fighters[i]
		if x == nil || x.gone || mine(i) || x.hp <= 0 {
			continue
		}
		enemies = append(enemies, x)
	}
	if len(enemies) == 0 {
		if out.kind != "skip" {
			out.kind = "attack"
		}
		return out
	}

	// 威胁：按等级估（没学到时）；不能动的敌人这回合没有威胁
	threat := func(e *aiFighter) float64 {
		if aiDisabled[e.status] {
			return 0
		}
		return float64(e.level)*2.5 + 10
	}
	totalThreat, maxThreat := 0.0, 0.0
	for _, e := range enemies {
		t := threat(e)
		totalThreat += t
		if t > maxThreat {
			maxThreat = t
		}
	}
	incoming := totalThreat/math.Max(1, float64(len(aliveAllies))) + maxThreat*0.5
	weight := func(x *aiFighter) float64 {
		switch {
		case x.slot == me:
			return 1.3
		case x.player:
			return 1.15
		}
		return 1.0
	}
	limit := float64(aiHealAt) / 100
	var needs []aiNeed
	for _, x := range aliveAllies {
		riding := x.rideMaxHp > 0 && x.rideHp > 0
		lethal := float64(x.hp)-incoming*1.2 <= 0
		low := float64(x.hp) < float64(x.maxHp)*limit || (riding && float64(x.rideHp) < float64(x.rideMaxHp)*limit)
		deficit := float64(x.maxHp - x.hp)
		if riding {
			deficit += float64(x.rideMaxHp - x.rideHp)
		}
		if !lethal && !low {
			continue
		}
		n := deficit * weight(x)
		if lethal {
			n *= 2
		}
		needs = append(needs, aiNeed{x: x, lethal: lethal, deficit: deficit, need: n})
	}
	sort.SliceStable(needs, func(i, j int) bool { return needs[i].need > needs[j].need })

	var spells, items []aiItem
	for _, it := range c.inv {
		if it.magic != "" && it.magicField != 2 && it.magicMp*80/100 <= meF.mp { // 光精 MP 八折（同原版的 AI）
			spells = append(spells, it)
		}
		if it.slot >= data.EquipSlots {
			items = append(items, it)
		}
	}
	done := c.player != nil || meF.hp <= 0
	send := func(kind string, target, item int) {
		out.kind, out.target, out.item = kind, target, item
		done = true
	}

	// 补血
	if !done && len(needs) > 0 {
		var heals []aiItem
		for _, m := range spells {
			if m.magicFunc == "MAGIC_Recovery" || m.magicFunc == "MAGIC_OtherRecovery" {
				heals = append(heals, m)
			}
		}
		var group *aiItem
		for i := range heals {
			if heals[i].magicTarget != 2 && heals[i].magicTarget != 8 {
				continue
			}
			if group == nil || aiAtoi(heals[i].magicOption) > aiAtoi(group.magicOption) {
				group = &heals[i]
			}
		}
		if len(needs) >= 2 && group != nil {
			send("magic", side, group.slot)
		} else {
			t, deficit := needs[0].x, needs[0].deficit
			var single []aiItem
			for _, m := range heals {
				if m.magicTarget == 1 || (m.magicTarget == 0 && t.slot == me) {
					single = append(single, m)
				}
			}
			var meat *aiItem
			for i := range items {
				if strings.Contains(items[i].name, "肉") && strings.Contains(items[i].memo, "耐久力") {
					meat = &items[i]
					break
				}
			}
			var healItems []aiItem
			for _, it := range items {
				if strings.Contains(it.memo, "耐久力") && strings.Contains(it.memo, "回复") {
					healItems = append(healItems, it)
				}
			}
			m := pickBy(single, func(x aiItem) float64 { return aiAtoi(x.magicOption) }, deficit)
			it := meat
			if it == nil {
				it = pickBy(healItems, healAmount, deficit)
			}
			switch {
			case m != nil:
				send("magic", t.slot, m.slot)
			case it != nil:
				send("item", t.slot, it.slot)
			case group != nil:
				send("magic", side, group.slot)
			}
		}
	}

	// 复活
	if !done {
		var dead *aiFighter
		for _, x := range allies {
			if x.hp <= 0 && x.slot != me && (dead == nil || weight(x) > weight(dead)) {
				dead = x
			}
		}
		if dead != nil {
			var m, it *aiItem
			for i := range spells {
				if spells[i].magicFunc == "MAGIC_Ressurect" || spells[i].magicFunc == "MAGIC_ResAndDef" {
					m = &spells[i]
					break
				}
			}
			for i := range items {
				if strings.Contains(items[i].memo, "气绝回复") {
					it = &items[i]
					break
				}
			}
			if m != nil {
				send("magic", dead.slot, m.slot)
			} else if it != nil {
				send("item", dead.slot, it.slot)
			}
		}
	}

	// 解状态：队友 / 宠物不能动，或中毒又快没血了
	if !done {
		var cures []aiItem
		for _, m := range spells {
			if m.magicFunc == "MAGIC_StatusRecovery" {
				cures = append(cures, m)
			}
		}
		for _, x := range aliveAllies {
			bad := (aiDisabled[x.status] && x.slot != me) ||
				((x.status == battle.StPoison || x.status == battle.StDeepPoison) && float64(x.hp) < float64(x.maxHp)*0.3)
			if !bad {
				continue
			}
			ch := statusChar[x.status]
			for _, m := range cures {
				if m.magicOption != "全" && (ch == "" || !strings.Contains(m.magicOption, ch)) {
					continue
				}
				t := x.slot
				if m.magicTarget == 2 || m.magicTarget == 8 {
					t = side
				}
				send("magic", t, m.slot)
				break
			}
			if done {
				break
			}
		}
	}

	// 补气：MP 连最便宜的补血精灵都放不了
	if !done {
		cheapest, has := math.MaxInt32, false
		for _, it := range c.inv {
			if it.magicFunc == "MAGIC_Recovery" {
				has = true
				if v := it.magicMp * 80 / 100; v < cheapest {
					cheapest = v
				}
			}
		}
		var mpItem *aiItem
		for i := range items {
			if strings.Contains(items[i].memo, "气") && strings.Contains(items[i].memo, "回复") && !strings.Contains(items[i].memo, "耐久力") {
				mpItem = &items[i]
				break
			}
		}
		if has && meF.mp < cheapest && mpItem != nil {
			send("item", me, mpItem.slot)
		}
	}

	// 进攻的候选：普通攻击与攻击精灵
	hp := map[int]float64{}
	for _, e := range enemies {
		hp[e.slot] = float64(e.hp)
	}
	atkPrior := math.Max(1, float64(c.myAtk)*0.5)
	value := func(hits []aiHit, cost float64) float64 {
		v := -cost
		for _, h := range hits {
			e := f(h.slot)
			if e == nil {
				continue
			}
			left, t := hp[h.slot], threat(e)
			v += math.Min(h.dmg, left) + t*0.3
			if h.dmg >= left {
				v += t*2 + 5
			}
		}
		return v
	}
	var plans []aiPlan
	for _, e := range enemies {
		hits := []aiHit{{e.slot, atkPrior}}
		plans = append(plans, aiPlan{value: value(hits, 0), kind: "attack", target: e.slot, item: -1, hits: hits})
	}
	mpReserve := 1e9
	for _, it := range c.inv {
		if it.magicFunc == "MAGIC_Recovery" && float64(it.magicMp) < mpReserve {
			mpReserve = float64(it.magicMp)
		}
	}
	for _, m := range spells {
		if m.magicFunc != "MAGIC_AttMagic" {
			continue
		}
		d := atkPrior * 0.8
		cost := float64(m.magicMp) * 0.3
		if float64(meF.mp-m.magicMp) < mpReserve { // 会吃掉补血用的 MP 就贵一点
			cost = float64(m.magicMp) * 1.5
		}
		type group struct {
			t    int
			list []*aiFighter
		}
		var groups []group
		switch m.magicTarget {
		case 3, 11:
			groups = append(groups, group{otherSide, enemies})
		case 4:
			groups = append(groups, group{22, enemies})
		case 10:
			lo := 0
			if me < 10 {
				lo = 10
			}
			var front, back []*aiFighter
			for _, e := range enemies {
				if e.slot < lo+5 {
					front = append(front, e)
				} else {
					back = append(back, e)
				}
			}
			if me < 10 {
				groups = append(groups, group{23, front}, group{24, back})
			} else {
				groups = append(groups, group{25, front}, group{26, back})
			}
		default:
			for _, e := range enemies {
				groups = append(groups, group{e.slot, []*aiFighter{e}})
			}
		}
		for _, g := range groups {
			if len(g.list) == 0 {
				continue
			}
			hits := make([]aiHit, 0, len(g.list))
			for _, e := range g.list {
				hits = append(hits, aiHit{e.slot, d})
			}
			plans = append(plans, aiPlan{value: value(hits, cost), kind: "magic", target: g.t, item: m.slot, hits: hits})
		}
	}

	// 逃跑：打不过而且逃得掉
	if !done && !c.noEscape {
		myHp, enemyHp := 0.0, 0.0
		for _, x := range aliveAllies {
			myHp += float64(x.hp)
		}
		for _, e := range enemies {
			enemyHp += float64(e.hp)
		}
		best := 0.0
		for _, p := range plans {
			s := 0.0
			for _, h := range p.hits {
				s += h.dmg
			}
			if s > best {
				best = s
			}
		}
		lost := false
		for _, n := range needs {
			if n.lethal && n.x.slot == me {
				lost = true
			}
		}
		if !lost && totalThreat*2 > myHp && best*2*float64(len(aliveAllies)) < enemyHp {
			lost = true
		}
		if lost {
			out.kind, out.target, out.item, out.pet = "escape", -1, -1, [2]int{-1, -1}
			return out
		}
	}

	var mine0 *aiPlan
	if !done {
		best := -1
		for i := range plans {
			if best < 0 || plans[i].value > plans[best].value {
				best = i
			}
		}
		if best >= 0 {
			mine0 = &plans[best]
			send(mine0.kind, mine0.target, mine0.item)
		} else {
			send("attack", enemies[0].slot, -1)
		}
	}
	// 主人这回合预计打掉的，从敌人剩下的 HP 扣掉，宠物就不去补刀已经打得倒的
	if mine0 == nil {
		for i := range plans {
			if plans[i].kind == out.kind && plans[i].target == out.target && plans[i].item == out.item {
				mine0 = &plans[i]
				break
			}
		}
	}
	if mine0 != nil {
		for _, h := range mine0.hits {
			hp[h.slot] = math.Max(0, hp[h.slot]-h.dmg)
		}
	}

	// 宠物
	if c.pet != nil {
		petF := f(c.pet.slot)
		if petF != nil && petF.hp > 0 {
			type pplan struct {
				value        float64
				slot, target int
			}
			var pplans []pplan
			petPrior := math.Max(1, float64(c.pet.atk)*0.5)
			var meDanger *aiNeed
			for i := range needs {
				if needs[i].x.slot == me {
					meDanger = &needs[i]
					break
				}
			}
			for _, sk := range c.pet.skills {
				if sk.field == 2 || petAvoid[sk.fn] {
					continue
				}
				if petGuard[sk.fn] { // 守护主人
					v := 0.0
					if meDanger != nil {
						v = meDanger.need * 0.8
					}
					pplans = append(pplans, pplan{v, sk.slot, me})
					continue
				}
				if petDefend[sk.fn] { // 自己防御
					v := 0.0
					for i := range needs {
						if needs[i].x.slot == pet && needs[i].lethal {
							v = needs[i].need * 0.5
						}
					}
					pplans = append(pplans, pplan{v, sk.slot, pet})
					continue
				}
				d := petPrior * petSkillPrior(sk)
				var live []*aiFighter
				for _, e := range enemies {
					if hp[e.slot] > 0 {
						live = append(live, e)
					}
				}
				if len(live) == 0 {
					continue
				}
				switch sk.target {
				case 3, 4:
					v := 0.0
					for _, e := range live {
						left := hp[e.slot]
						v += math.Min(d, left)
						if d >= left {
							v += threat(e) * 2
						}
					}
					t := otherSide
					if sk.target == 4 {
						t = 22
					}
					pplans = append(pplans, pplan{v, sk.slot, t})
				case 1, 6, 7:
					for _, e := range live {
						left := hp[e.slot]
						v := math.Min(d, left) + threat(e)*0.3
						if d >= left {
							v += threat(e)*2 + 5
						}
						pplans = append(pplans, pplan{v, sk.slot, e.slot})
					}
				}
			}
			if len(pplans) > 0 {
				best := 0
				for i := range pplans {
					if pplans[i].value > pplans[best].value {
						best = i
					}
				}
				typ := -1
				for _, sk := range c.pet.skills {
					if sk.slot == pplans[best].slot {
						typ = sk.target
					}
				}
				// 守护 / 屏障等非进攻候选也必须遵循技能的群体范围
				t := pplans[best].target
				switch typ {
				case 2:
					t = side
				case 3:
					t = otherSide
				case 4:
					t = 22
				}
				out.pet = [2]int{pplans[best].slot, t}
			}
		}
	}
	return out
}

// autoCommand 替 e 决定这一回合人与宠物还没下的指令（服务端代打）。
func (w *World) autoCommand(e *entity) {
	ft := e.fight
	b := ft.b
	me := b.F[ft.slot]

	var fighters [battle.Slots]*aiFighter
	for i, f := range b.F {
		if f == nil {
			continue
		}
		fighters[i] = &aiFighter{slot: i, name: f.Name, hp: f.HP, maxHp: f.MaxHP, mp: f.MP, level: f.Level, status: f.Status(),
			gone: f.Escaped || f.Flown || f.Captured, player: f.Player}
		if f.Ride != nil {
			fighters[i].rideHp, fighters[i].rideMaxHp = f.Ride.HP, f.Ride.MaxHP
		}
	}
	var inv []aiItem
	for i, it := range e.inv {
		if it == nil {
			continue
		}
		def := w.game.Items[it.ID]
		if def == nil {
			continue
		}
		x := aiItem{slot: i, name: def.Name, memo: def.Memo}
		if it.Name != "" {
			x.name = it.Name
		}
		if it.Memo != "" {
			x.memo = it.Memo
		}
		if m, mp := w.equipMagic(e, i); m != nil {
			x.magic, x.magicFunc, x.magicOption = m.Name, m.Func, m.Option
			x.magicTarget, x.magicField, x.magicMp = m.Target, m.Field, mp
		}
		inv = append(inv, x)
	}
	ctx := aiContext{me: ft.slot, fighters: fighters, inv: inv, myAtk: me.Atk,
		capturePlace: e.floor != 500 || (e.x >= 250 && e.y >= 360), noEscape: ft.room.pvp || ft.room.npc != nil}

	// 还没下指令的宠物按位置排好，主战的那只排第一个（它的决定同时就是人物的指令）
	type entry struct {
		pos int
		p   *fightPet
	}
	var pets []entry
	for pos := range ft.pets {
		if p := ft.petAt(pos); p != nil && p.fighter.Alive() && p.cmd == nil {
			pets = append(pets, entry{pos, p})
		}
	}
	sort.Slice(pets, func(i, j int) bool { return pets[i].pos < pets[j].pos })
	for i, pe := range pets {
		if pe.p.bag == e.pets.Battle {
			pets[0], pets[i] = pets[i], pets[0]
			break
		}
	}
	setPet := func(p *fightPet, cmd aiCmd) {
		if p.cmd != nil || !p.fighter.Alive() {
			return
		}
		c, ok := w.petCommand(ft, p, cmd.pet[0], cmd.pet[1])
		if !ok {
			c = battle.Command{Kind: battle.None} // 技能或对象不对：这回合不做，别卡住整场战斗
		}
		p.cmd = &c
	}
	setPlayer := func(cmd aiCmd) {
		if ft.cmd != nil || !me.Alive() || cmd.kind == "skip" || cmd.kind == "none" {
			return
		}
		c, ok := w.playerCommand(e, cmd.kind, cmd.target, cmd.item)
		if !ok {
			c = battle.Command{Kind: battle.None}
		}
		ft.cmd = &c
	}

	if ft.room.turn >= aiMaxTurns { // 僵局：逃掉（逃不掉的楼层会变成防御）
		setPlayer(aiCmd{kind: "escape", target: -1, item: -1})
		for _, pe := range pets {
			setPet(pe.p, aiCmd{pet: [2]int{-1, -1}})
		}
		return
	}

	var pcmd *aiCmd
	if ft.cmd != nil { // 客户端已经下了人物的指令：宠物沿用它
		pcmd = &aiCmd{kind: string(ft.cmd.Kind), target: ft.cmd.Target, item: ft.cmd.ItemSlot}
	}
	if len(pets) == 0 {
		setPlayer(smartChoose(ctx))
		return
	}
	for _, pe := range pets {
		c := ctx
		c.pet = w.aiPet(e, pe.p)
		if pcmd != nil {
			c.player = pcmd
		}
		out := smartChoose(c)
		if pcmd == nil {
			pcmd = &out
			setPlayer(out)
		}
		setPet(pe.p, out)
	}
}

// aiPet 是一只出战宠物给智能战斗看的资料（技能按格位）。
func (w *World) aiPet(e *entity, p *fightPet) *aiPet {
	ap := &aiPet{slot: p.fighter.Slot, atk: p.fighter.Atk}
	if p.bag >= 0 && p.bag < len(e.pets.Pets) && e.pets.Pets[p.bag] != nil {
		ap.name = e.pets.Pets[p.bag].displayName()
	}
	for k, s := range p.fighter.Skills {
		if s == nil {
			continue
		}
		ap.skills = append(ap.skills, aiSkill{slot: k, id: s.ID, name: s.Name, fn: s.Func, option: s.Option, field: s.Field, target: s.Target})
	}
	return ap
}

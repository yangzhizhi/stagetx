package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 自动寻路（PathReq → PathReply，额外新功能）：在任务窗口点一项任务，服务端算一条到那个任务 NPC 旁边的路，客户端照着走。
// 路线只走"踩上去就传"的传送点（mapwarp.txt 与 npcgen_warp）；传送员、巴士、战斗 NPC 这类要对话的边第一版不走，
// 走不到就回 why。站着 NPC 的格子不当作障碍：服务端 Move 只看地图可不可以走（本来就能穿过 NPC），客户端点地移动也一样；
// 只有战斗 NPC（NPCEnemy）例外——走到它身上会被弹回去并开打（fight.go rollEncounter → npcEnemyBump），那种格子不能走。

// pathTarget 是一个终点：走到 (floor,x,y) 旁边的 8 邻格就算到了。
type pathTarget struct {
	floor, x, y int
	name        string
}

// pathLeg 是同一层楼上连续走的一段：dirs 是每一步的方向（0..7）。
type pathLeg struct {
	floor int
	dirs  []int
}

type pathNode struct {
	floor, x, y int32
	prev        int32 // 上一个节点在 nodes 里的位置；起点是 -1
	dir         int8  // 从上一个节点走到这里的方向
	warp        bool  // 这一步是踩上传送点（已经到目的楼层）
}

// pathMaxNodes 最多展开这么多格，超过就当走不到（全世界可走的格子远不到这个数，纯粹是保险）。
const pathMaxNodes = 4_000_000

// pathReqGap：两次寻路请求之间至少隔这么久。
const pathReqGap = 500 * time.Millisecond

// pathFind 从 start 起做 BFS（一步一格，8 向；踩到传送点就到目的楼层的那一格），走到任一 target 旁边就回传路线。
// blocked 是不能走的格子（战斗 NPC 站的地方）。只读 g 与 blocked，所以可以在世界协程之外跑。
func pathFind(g *data.Game, start [3]int, targets []pathTarget, blocked map[int]map[[2]int]string) ([]pathLeg, pathTarget, bool) {
	goal := map[[3]int]pathTarget{}
	for _, t := range targets {
		f := g.Floors[t.floor]
		if f == nil {
			continue
		}
		for d := 0; d < 8; d++ {
			x, y := t.x+MOVE[d][0], t.y+MOVE[d][1]
			if !g.Tiles.Walkable(f, x, y) || blocked[t.floor][[2]int{x, y}] != "" {
				continue
			}
			if _, isWarp := g.WarpAt(t.floor, x, y); isWarp {
				continue // 终点不能是传送点（踩上去就被传走了）
			}
			goal[[3]int{t.floor, x, y}] = t
		}
	}
	if len(goal) == 0 {
		return nil, pathTarget{}, false
	}
	// seen：楼层 → 格 → 节点位置（-1 还没走到）
	seen := map[int][]int32{}
	mark := func(floor, x, y int) ([]int32, int) {
		s := seen[floor]
		f := g.Floors[floor]
		if s == nil {
			s = make([]int32, f.W*f.H)
			for i := range s {
				s[i] = -1
			}
			seen[floor] = s
		}
		return s, y*f.W + x
	}
	if g.Floors[start[0]] == nil || !g.Floors[start[0]].In(start[1], start[2]) {
		return nil, pathTarget{}, false
	}
	nodes := []pathNode{{floor: int32(start[0]), x: int32(start[1]), y: int32(start[2]), prev: -1, dir: -1}}
	if s, k := mark(start[0], start[1], start[2]); k < len(s) {
		s[k] = 0
	}
	for head := 0; head < len(nodes); head++ {
		n := nodes[head]
		if t, ok := goal[[3]int{int(n.floor), int(n.x), int(n.y)}]; ok {
			return pathLegs(nodes, head), t, true
		}
		if len(nodes) > pathMaxNodes {
			break
		}
		f := g.Floors[int(n.floor)]
		for d := 0; d < 8; d++ {
			nx, ny := int(n.x)+MOVE[d][0], int(n.y)+MOVE[d][1]
			if !g.Tiles.Walkable(f, nx, ny) || blocked[int(n.floor)][[2]int{nx, ny}] != "" {
				continue
			}
			tf, tx, ty, warp := int(n.floor), nx, ny, false
			if wp, ok := g.WarpAt(tf, nx, ny); ok {
				if wp.Free != "" {
					continue // 条件传送点（FREEMORE）：目的地看条件而且随机挑，先不走
				}
				if wp.ToFloor == tf && wp.ToX == nx && wp.ToY == ny {
					continue // 传回原地
				}
				tf, tx, ty, warp = wp.ToFloor, wp.ToX, wp.ToY, true
			}
			df := g.Floors[tf]
			if df == nil || !df.In(tx, ty) {
				continue
			}
			s, k := mark(tf, tx, ty)
			if s[k] != -1 {
				continue
			}
			s[k] = int32(len(nodes))
			nodes = append(nodes, pathNode{floor: int32(tf), x: int32(tx), y: int32(ty), prev: int32(head), dir: int8(d), warp: warp})
		}
	}
	return nil, pathTarget{}, false
}

// pathLegs 把 BFS 找到的那条路拆成一层楼一段：踩传送点的那一步算在出发的楼层，下一段从目的楼层开始。
func pathLegs(nodes []pathNode, end int) []pathLeg {
	var chain []pathNode
	for i := end; i >= 0; i = int(nodes[i].prev) {
		chain = append(chain, nodes[i])
	}
	legs := []pathLeg{}
	floor, dirs := int(chain[len(chain)-1].floor), []int{}
	for i := len(chain) - 2; i >= 0; i-- { // chain 是倒序的，从起点的下一步走起
		n := chain[i]
		dirs = append(dirs, int(n.dir))
		if n.warp {
			legs = append(legs, pathLeg{floor: floor, dirs: dirs})
			floor, dirs = int(n.floor), []int{}
		}
	}
	if len(dirs) > 0 || len(legs) == 0 {
		legs = append(legs, pathLeg{floor: floor, dirs: dirs})
	}
	return legs
}

// PathReq：自动寻路。quest > 0 是走到任务相关的 NPC 旁边；否则走到 (floor,x,y) 旁边。
// 算路在世界协程之外（全世界找一遍要几十到几百毫秒，不能卡住其他人），算完再回到协程里回话。
func (w *World) PathReq(charID, seq, quest, floor, x, y int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		// 限速：隔太近的请求延后处理（不丢掉——客户端会一直等回话）
		var wait time.Duration
		if !e.pathAt.IsZero() {
			if d := pathReqGap - w.now().Sub(e.pathAt); d > 0 {
				wait = d
			}
		}
		e.pathAt = w.now().Add(wait)
		var targets []pathTarget
		why := ""
		if quest > 0 {
			if targets = w.questTargets(quest); len(targets) == 0 {
				why = "这个任务现在没有可以走过去的 NPC。"
			}
		} else if w.game.Floors[floor] != nil {
			targets = []pathTarget{{floor: floor, x: x, y: y}}
		} else {
			why = "没有这一层楼。"
		}
		start := [3]int{e.floor, e.x, e.y}
		blocked := w.pathBlocked()
		go func() {
			if wait > 0 {
				time.Sleep(wait)
			}
			var legs []pathLeg
			var t pathTarget
			ok := false
			gate := ""
			if why == "" {
				legs, t, ok = pathFind(w.game, start, targets, blocked)
				if !ok && len(blocked) > 0 {
					// 是不是只被战斗 NPC 挡住：不挡它们再算一次，看路线上第一个挡路的是谁
					if l2, _, ok2 := pathFind(w.game, start, targets, nil); ok2 {
						gate = pathGate(w.game, start, l2, blocked)
					}
				}
			}
			w.Do(func() {
				p := w.players[charID]
				if p == nil {
					return
				}
				if !ok {
					if why == "" {
						why = "走不到那里（要坐传送员或巴士的路不会自动走）。"
						if gate != "" {
							why = fmt.Sprintf("路上有战斗 NPC「%s」挡着，打赢它才能过去。", gate)
						}
					}
					p.client.Send(&proto.PathReply{Seq: seq, Why: why})
					return
				}
				m := &proto.PathReply{Seq: seq, OK: true, Name: t.name, Floor: t.floor, X: t.x, Y: t.y}
				for _, l := range legs {
					m.Legs = append(m.Legs, proto.PathLeg{Floor: l.floor, Dirs: l.dirs})
				}
				p.client.Send(m)
			})
		}()
	})
}

// pathBlocked：现在不能走的格子——战斗 NPC（NPCEnemy）站着的地方（与 fight.go npcEnemyBump 同一个条件），值是它的名字。
func (w *World) pathBlocked() map[int]map[[2]int]string {
	out := map[int]map[[2]int]string{}
	for fl, es := range w.floors {
		for _, n := range es {
			if n.npc == nil || n.npc.Function != "NPCEnemy" || n.hidden() || !w.npcEnemyValid(n) {
				continue
			}
			if out[fl] == nil {
				out[fl] = map[[2]int]string{}
			}
			out[fl][[2]int{n.x, n.y}] = n.name
		}
	}
	return out
}

// pathGate：照这条路线走时第一个被战斗 NPC 挡住的格子（回它的名字）；没被挡回传 ""。
func pathGate(g *data.Game, start [3]int, legs []pathLeg, blocked map[int]map[[2]int]string) string {
	f, x, y := start[0], start[1], start[2]
	for _, leg := range legs {
		for _, d := range leg.dirs {
			nx, ny := x+MOVE[d][0], y+MOVE[d][1]
			if who := blocked[f][[2]int{nx, ny}]; who != "" {
				return who
			}
			x, y = nx, ny
			if wp, ok := g.WarpAt(f, nx, ny); ok {
				f, x, y = wp.ToFloor, wp.ToX, wp.ToY
			}
		}
	}
	return ""
}

// questTargets：任务编号（事件编号）相关的 NPC 现在站在哪里。两个来源与任务提示一样：jobdaily 的 "npc:名字"，
// 以及参数里 EventNo / EndSetFlg 带这个编号的任务交换 NPC。
func (w *World) questTargets(quest int) []pathTarget {
	names := map[string]bool{}
	for _, j := range w.game.Quests {
		if j.ID == quest {
			if n, ok := strings.CutPrefix(j.Hint, "npc:"); ok {
				names[n] = true
			}
		}
	}
	var out []pathTarget
	seen := map[[3]int]bool{}
	for fl, es := range w.floors {
		for _, n := range es {
			if n.npc == nil || n.name == "" || n.hidden() {
				continue
			}
			if !names[n.name] && !(n.npc.Function == "ExChangeMan" && npcEvent(n.npc.Arg, quest)) {
				continue
			}
			if k := [3]int{fl, n.x, n.y}; !seen[k] {
				seen[k] = true
				out = append(out, pathTarget{floor: fl, x: n.x, y: n.y, name: n.name})
			}
		}
	}
	return out
}

// npcEvent：任务交换 NPC 的参数里有没有这个事件编号（EventNo 或 EndSetFlg）。
func npcEvent(arg string, ev int) bool {
	for _, b := range strings.Split(arg, "EventEnd") {
		if no, ok := data.ArgField(b, "EventNo"); ok && !strings.Contains(no, "-") && data.Atoi(no) == ev {
			return true
		}
		if s, ok := data.ArgField(b, "EndSetFlg"); ok {
			for _, f := range strings.Split(s, ",") {
				if data.Atoi(f) == ev {
					return true
				}
			}
		}
	}
	return false
}

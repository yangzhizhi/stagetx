package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 照路线走一遍：每一步都要可走；踩到传送点就得换楼层；最后要站在某个终点旁边。
func walkLegs(t *testing.T, g *data.Game, start [3]int, legs []pathLeg, targets []pathTarget, blocked map[int]map[[2]int]string) {
	t.Helper()
	f, x, y := start[0], start[1], start[2]
	for i, leg := range legs {
		if leg.floor != f {
			t.Fatalf("第 %d 段是 %d 层，人在 %d 层", i, leg.floor, f)
		}
		for j, d := range leg.dirs {
			if d < 0 || d > 7 {
				t.Fatalf("第 %d 段第 %d 步方向 %d 不对", i, j, d)
			}
			nx, ny := x+MOVE[d][0], y+MOVE[d][1]
			if !g.Tiles.Walkable(g.Floors[f], nx, ny) {
				t.Fatalf("第 %d 段第 %d 步：%d(%d,%d) 不可走", i, j, f, nx, ny)
			}
			if blocked[f][[2]int{nx, ny}] != "" {
				t.Fatalf("第 %d 段第 %d 步：%d(%d,%d) 是战斗 NPC 站的地方", i, j, f, nx, ny)
			}
			x, y = nx, ny
			if wp, ok := g.WarpAt(f, nx, ny); ok {
				if j != len(leg.dirs)-1 {
					t.Fatalf("第 %d 段第 %d 步踩到传送点，传送点只能是这一段的最后一步", i, j)
				}
				f, x, y = wp.ToFloor, wp.ToX, wp.ToY
			}
		}
	}
	near := false
	for _, tg := range targets {
		if tg.floor == f && max(abs(tg.x-x), abs(tg.y-y)) == 1 {
			near = true
		}
	}
	if !near {
		t.Fatalf("走完停在 %d(%d,%d)，不在任何终点旁边：%+v", f, x, y, targets)
	}
}

// 同一层楼：走到那一层的 NPC 旁边，只有一段。
func TestPathSameFloor(t *testing.T) {
	w, _, g := setup(t)
	h := data.Hometowns[0]
	var targets []pathTarget
	w.Do(func() {
		for _, n := range w.floors[h.Floor] {
			if n.npc != nil && n.name != "" && !n.hidden() {
				targets = append(targets, pathTarget{floor: h.Floor, x: n.x, y: n.y, name: n.name})
			}
		}
	})
	if len(targets) == 0 {
		t.Fatal("出生村应有 NPC")
	}
	var blocked map[int]map[[2]int]string
	w.Do(func() { blocked = w.pathBlocked() })
	legs, got, ok := pathFind(g, [3]int{h.Floor, h.X, h.Y}, targets, blocked)
	if !ok || len(legs) != 1 || legs[0].floor != h.Floor {
		t.Fatalf("同一层应只有一段：%+v %v", legs, ok)
	}
	walkLegs(t, g, [3]int{h.Floor, h.X, h.Y}, legs, targets, blocked)
	if got.name == "" {
		t.Fatal("应回传走到的 NPC 名字")
	}
}

// 跨楼层：事件 2（日美子，在 1000 层），从出生村出发要踩传送点；路线照走一遍每一步都对。
func TestPathCrossFloor(t *testing.T) {
	w, _, g := setup(t)
	var targets []pathTarget
	var blocked map[int]map[[2]int]string
	w.Do(func() { targets = w.questTargets(2); blocked = w.pathBlocked() })
	if len(targets) == 0 {
		t.Fatal("事件 2 应有任务 NPC")
	}
	h := data.Hometowns[0]
	legs, _, ok := pathFind(g, [3]int{h.Floor, h.X, h.Y}, targets, blocked)
	if !ok {
		t.Fatal("从出生村应走得到日美子")
	}
	if len(legs) < 2 {
		t.Fatalf("跨楼层应有好几段：%+v", legs)
	}
	walkLegs(t, g, [3]int{h.Floor, h.X, h.Y}, legs, targets, blocked)
}

// 走不到的地方（要坐传送员或巴士）回 why，不回路线。
func TestPathUnreachable(t *testing.T) {
	w, _, g := setup(t)
	var targets []pathTarget
	var blocked map[int]map[[2]int]string
	w.Do(func() { targets = w.questTargets(91); blocked = w.pathBlocked() }) // 尼克斯民房：没有踩上去就传的传送点
	if len(targets) == 0 {
		t.Skip("没有事件 91 的 NPC")
	}
	h := data.Hometowns[0]
	if _, _, ok := pathFind(g, [3]int{h.Floor, h.X, h.Y}, targets, blocked); ok {
		t.Fatal("尼克斯民房不该走得到")
	}
}

// 等 PathReply（算路在世界协程之外，不马上回）；等不到回 nil。
func waitReply(cl *fakeClient, d time.Duration) *proto.PathReply {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		for _, m := range cl.take() {
			if r, ok := m.(*proto.PathReply); ok {
				return r
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

// PathReq：算路在世界协程之外，算完回 PathReply（走得到的带路线，走不到的说原因）。
func TestPathReq(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "seeker", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	cl.take()
	w.PathReq(id, 7, 2, 0, 0, 0)
	r := waitReply(cl, 5*time.Second)
	if r == nil || !r.OK || r.Seq != 7 || r.Name == "" || len(r.Legs) == 0 {
		t.Fatalf("应回走得到的路线：%+v", r)
	}
	if r.Legs[0].Floor != h.Floor || r.Legs[0].Dirs[0] < 0 {
		t.Fatalf("第一段应从现在这一层走起：%+v", r.Legs[0])
	}
	// 限速：马上再要一次不会马上回，延后一点才回
	w.PathReq(id, 8, 2, 0, 0, 0)
	if again := waitReply(cl, 300*time.Millisecond); again != nil {
		t.Fatalf("两次寻路隔太近，第二次不该马上回：%+v", again)
	}
	if r = waitReply(cl, 3*time.Second); r == nil || !r.OK || r.Seq != 8 {
		t.Fatalf("延后还是要回话：%+v", r)
	}
	// 走不到的任务
	w.Do(func() { w.players[id].pathAt = time.Time{} })
	w.PathReq(id, 9, 91, 0, 0, 0)
	if r = waitReply(cl, 5*time.Second); r == nil || r.OK || !strings.Contains(r.Why, "走不到") {
		t.Fatalf("走不到应说原因：%+v", r)
	}
	// 路上有战斗 NPC 挡着（事件 3 要穿过坏心眼的愿藏）
	w.Do(func() { w.players[id].pathAt = time.Time{} })
	w.PathReq(id, 11, 3, 0, 0, 0)
	if r = waitReply(cl, 8*time.Second); r == nil || r.OK || !strings.Contains(r.Why, "战斗 NPC") {
		t.Fatalf("被战斗 NPC 挡住应说是谁挡着：%+v", r)
	}
	// 没有这一层
	w.Do(func() { w.players[id].pathAt = time.Time{} })
	w.PathReq(id, 10, 0, 999999, 0, 0)
	if r = waitReply(cl, 5*time.Second); r == nil || r.OK {
		t.Fatalf("没有的楼层应说原因：%+v", r)
	}
}

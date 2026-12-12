package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestStore(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a, err := s.CreateAccount(ctx, "Alice", "secret", "code")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAccount(ctx, "alice", "x", "code"); !errors.Is(err, ErrExists) {
		t.Fatalf("账号名应不区分大小写唯一，得到 %v", err)
	}
	if _, err := s.Authenticate(ctx, "alice", "wrong"); !errors.Is(err, ErrBadLogin) {
		t.Fatal("错误密码应失败")
	}
	if _, err := s.Authenticate(ctx, "nobody", "x"); !errors.Is(err, ErrBadLogin) {
		t.Fatal("不存在的账号应失败")
	}
	if got, err := s.Authenticate(ctx, "ALICE", "secret"); err != nil || got.ID != a.ID {
		t.Fatalf("登录失败：%v", err)
	}

	c, err := s.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "石器勇者", Sprite: 100000, Level: 1, Floor: 1006, X: 15, Y: 22})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "石器勇者", Sprite: 100005}); !errors.Is(err, ErrExists) {
		t.Fatal("角色名应唯一")
	}
	if err := s.SavePosition(ctx, c.ID, 1000, 5, 6, 3); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetCharacter(ctx, a.ID, c.ID)
	if got.Floor != 1000 || got.X != 5 || got.Y != 6 || got.Dir != 3 {
		t.Fatalf("存档位置不对：%+v", got)
	}
	if _, err := s.GetCharacter(ctx, a.ID+1, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("不能读到别人账号下的角色")
	}
	if err := s.DeleteCharacter(ctx, a.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListCharacters(ctx, a.ID); len(list) != 0 {
		t.Fatal("删除后列表应为空")
	}
	if _, err := s.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "石器勇者", Sprite: 100000}); err != nil {
		t.Fatalf("删除后名字应可重用：%v", err)
	}
}

func TestDemonChallengePersistence(t *testing.T) {
	// JSON 仅作不透明的存档样本，结构由世界层决定。
	for _, tt := range []struct {
		name  string
		state string
	}{
		{"空值", ""},
		{"JSON", `{"date":"2026-12-09","count":1,"pendingBoxID":1001}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "t.db")
			s, err := OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			a, err := s.CreateAccount(ctx, "Alice", "secret", "code")
			if err != nil {
				t.Fatal(err)
			}
			c, err := s.CreateCharacter(ctx, Character{
				AccountID: a.ID, Name: "挑战勇者", Sprite: 100000, Level: 1,
				Items: `["initial"]`, DemonChallenge: tt.state,
			})
			if err != nil {
				t.Fatal(err)
			}
			if c.DemonChallenge != tt.state {
				t.Fatalf("新建角色的挑战状态不对：%q", c.DemonChallenge)
			}
			check := func() {
				t.Helper()
				got, err := s.GetCharacter(ctx, a.ID, c.ID)
				if err != nil || got != c {
					t.Fatalf("读取角色不对：%+v，%v", got, err)
				}
				list, err := s.ListCharacters(ctx, a.ID)
				if err != nil || len(list) != 1 || list[0] != c {
					t.Fatalf("角色列表不对：%+v，%v", list, err)
				}
				all, err := s.AllCharacters(ctx)
				if err != nil || len(all) != 1 || all[0] != c {
					t.Fatalf("所有角色存档不对：%+v，%v", all, err)
				}
			}
			check()
			c.Items = `["reward"]`
			c.DemonChallenge = `{"date":"2026-12-09","count":2,"pendingBoxID":0}`
			if err := s.SaveProgress(ctx, c); err != nil {
				t.Fatal(err)
			}
			check()
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			check()
			c.DemonChallenge = ""
			if err := s.SaveProgress(ctx, c); err != nil {
				t.Fatal(err)
			}
			check()
		})
	}
}

func TestDemonChallengeSaveProgressAtomic(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.CreateAccount(ctx, "Alice", "secret", "code")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "挑战勇者", Items: `[]`})
	if err != nil {
		t.Fatal(err)
	}
	// 拒绝只改变其中一列的语句，保证不能用两个 UPDATE（即使放在同一事务中）分别保存。
	_, err = s.(*sqliteStore).db.Exec(`CREATE TRIGGER check_demon_atomic
		AFTER UPDATE OF items, demon_challenge ON characters
		WHEN (NEW.items != OLD.items) != (NEW.demon_challenge != OLD.demon_challenge)
			OR NEW.demon_challenge = '{"reject":true}'
		BEGIN SELECT RAISE(ABORT, 'challenge save rejected'); END`)
	if err != nil {
		t.Fatal(err)
	}
	c.Items = `["reward"]`
	c.DemonChallenge = `{"saved":true}`
	if err := s.SaveProgress(ctx, c); err != nil {
		t.Fatalf("道具与挑战状态应在同一语句中保存：%v", err)
	}
	got, err := s.GetCharacter(ctx, a.ID, c.ID)
	if err != nil || got != c {
		t.Fatalf("原子保存后存档不对：%+v，%v", got, err)
	}
	rejected := c
	rejected.Items = `[]`
	rejected.DemonChallenge = `{"reject":true}`
	if err := s.SaveProgress(ctx, rejected); err == nil {
		t.Fatal("触发器拒绝的保存应失败")
	}
	got, err = s.GetCharacter(ctx, a.ID, c.ID)
	if err != nil || got != c {
		t.Fatalf("保存失败后道具与挑战状态应保持原值：%+v，%v", got, err)
	}
}

func TestDemonChallengeMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	// 构造缺少 demon_challenge 列的旧库，不接触任何实际存档。
	for _, m := range migrations {
		if strings.Contains(m, "demon_challenge") {
			continue
		}
		if _, err := db.Exec(m); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`INSERT INTO accounts(id, name, pass_hash, pass_salt, created_at)
		VALUES(1, 'Alice', X'', X'', 0);
		INSERT INTO characters(id, account_id, name, sprite, hometown, floor, x, y, created_at, items)
		VALUES(1, 1, '旧角色', 100000, 0, 1006, 15, 22, 0, '["old"]')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := s.GetCharacter(ctx, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if c.DemonChallenge != "" || c.Items != `["old"]` || c.Name != "旧角色" {
		t.Fatalf("旧库迁移应使用空挑战状态并保留旧存档：%+v", c)
	}
	c.Items = `["old","reward"]`
	c.DemonChallenge = `{"saved":true}`
	if err := s.SaveProgress(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetCharacter(ctx, 1, 1)
	if err != nil || got != c {
		t.Fatalf("迁移后应能保存挑战状态：%+v，%v", got, err)
	}
}

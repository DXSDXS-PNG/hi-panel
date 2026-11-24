package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStorePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	err = s.Update(func(st *State) error {
		st.Users = append(st.Users, User{ID: "u1", Username: "admin", PwdHash: "x", Role: "admin", CreatedAt: now})
		st.Sites = append(st.Sites, Site{ID: "s1", Domain: "example.com", RootPath: "/www/example.com", CreatedAt: now})
		st.Tasks = append(st.Tasks, Task{ID: "t1", Name: "备份", Cron: "0 3 * * *", Command: "echo hi", Enabled: true})
		st.SSLApply["example.com"] = now
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = reopened.View(func(st *State) error {
		if len(st.Users) != 1 || st.Users[0].Username != "admin" {
			t.Fatalf("users not persisted: %+v", st.Users)
		}
		if len(st.Sites) != 1 || st.Sites[0].Domain != "example.com" {
			t.Fatalf("sites not persisted: %+v", st.Sites)
		}
		if FindTask(st, "t1") == nil {
			t.Fatal("task not found after reload")
		}
		if _, ok := st.SSLApply["example.com"]; !ok {
			t.Fatal("ssl apply timestamps not persisted")
		}
		return nil
	})
}

func TestUpdateRollbackOnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update(func(st *State) error {
		st.Users = append(st.Users, User{Username: "ghost"})
		return errTest
	})
	if err == nil {
		t.Fatal("expected error")
	}
	_ = s.View(func(st *State) error {
		if len(st.Users) != 0 {
			t.Fatal("failed update should not persist changes")
		}
		return nil
	})
}

var errTest = &testError{}

type testError struct{}

func (e *testError) Error() string { return "test error" }

func TestAuditTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	a, err := NewAuditor(path)
	if err != nil {
		t.Fatal(err)
	}
	a.Log(AuditEntry{Time: time.Now(), User: "admin", Action: "login", OK: true})
	a.Log(AuditEntry{Time: time.Now(), User: "admin", Action: "file_delete", Target: "/tmp/a", OK: false, Msg: "denied"})
	entries, err := a.Tail(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0].Action != "file_delete" {
		t.Fatalf("expected newest first, got %+v", entries[0])
	}
	if entries[1].Action != "login" {
		t.Fatalf("unexpected second entry %+v", entries[1])
	}
}

// FindTask 是测试辅助。
func FindTask(st *State, id string) *Task {
	for i := range st.Tasks {
		if st.Tasks[i].ID == id {
			return &st.Tasks[i]
		}
	}
	return nil
}

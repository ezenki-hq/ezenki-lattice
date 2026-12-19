package admin

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
)

func TestSearchAdminsNameEmailAndPagination(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	first, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "alice@example.com", Name: "Alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "alicia@example.com", Name: "Alicia", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateAdmin(ctx, CreateAdminInput{Email: "other@example.com", Name: "Other", Password: "secret"}); err != nil {
		t.Fatal(err)
	}

	rows, total, err := m.SearchAdmins(ctx, " ALI ", Page{Limit: 1, Offset: 1})
	if err != nil || total != 2 || len(rows) != 1 || rows[0].ID != second.ID {
		t.Fatalf("rows=%v total=%d err=%v", rows, total, err)
	}
	rows, total, err = m.SearchAdmins(ctx, "EXAMPLE.COM", Page{})
	if err != nil || total != 3 || len(rows) != 3 {
		t.Fatalf("email rows=%v total=%d err=%v", rows, total, err)
	}
	all, err := m.ListAdmins(ctx, Page{})
	if err != nil {
		t.Fatal(err)
	}
	blank, blankTotal, err := m.SearchAdmins(ctx, "  ", Page{})
	if err != nil || blankTotal != int64(len(all)) || len(blank) != len(all) {
		t.Fatalf("blank rows=%v total=%d err=%v", blank, blankTotal, err)
	}
	for i := range all {
		if blank[i].ID != all[i].ID {
			t.Fatalf("blank result order differs at %d: %q != %q", i, blank[i].ID, all[i].ID)
		}
	}
	if rows, total, err = m.SearchAdmins(ctx, "missing", Page{}); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("missing rows=%v total=%d err=%v", rows, total, err)
	}
	for _, result := range append(blank, rows...) {
		if result.ID == first.ID && result.Email != "alice@example.com" {
			t.Fatalf("unexpected public result: %+v", result)
		}
	}
}

func TestSearchAdminsLiteralPatterns(t *testing.T) {
	m := preparedAdmin(t)
	ctx := context.Background()
	for i, name := range []string{"100% Real", "under_score", "bang!mark", `back\slash`, "ordinary"} {
		if _, err := m.CreateAdmin(ctx, CreateAdminInput{Email: fmt.Sprintf("literal%d@example.com", i), Name: name, Password: "secret"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"%", "_", "!", `\`} {
		rows, total, err := m.SearchAdmins(ctx, query, Page{})
		if err != nil || total != 1 || len(rows) != 1 {
			t.Errorf("query %q rows=%v total=%d err=%v", query, rows, total, err)
		}
	}
	rows, total, err := m.SearchAdmins(ctx, "' OR 1=1 --", Page{})
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("SQL-looking query matched rows=%v total=%d err=%v", rows, total, err)
	}
}

func TestSearchAdminsInvalidAndFailedRequests(t *testing.T) {
	m := preparedAdmin(t)
	for _, page := range []Page{{Offset: -1}, {Limit: -1}} {
		if _, _, err := m.SearchAdmins(context.Background(), "", page); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("page %+v err=%v, want ErrInvalidInput", page, err)
		}
	}
	if _, _, err := m.SearchAdmins(context.Background(), string(make([]byte, 321)), Page{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("long query err=%v, want ErrInvalidInput", err)
	}
	var unset module
	if _, _, err := unset.SearchAdmins(context.Background(), "", Page{}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("uninitialized err=%v, want ErrNotReady", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := m.SearchAdmins(ctx, "", Page{}); err == nil {
		t.Fatal("canceled context unexpectedly succeeded")
	}
	if err := m.db.Migrator().DropTable(&adminRecord{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.SearchAdmins(context.Background(), "", Page{}); err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing table err=%v, want database error", err)
	}
}

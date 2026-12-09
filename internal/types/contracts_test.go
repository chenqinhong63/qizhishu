package types

import (
	"testing"
	"time"
)

// TDD red first: these tests name the contract shapes before the
// implementation exists. DaysUntilExpiry and ContractReminderStage are
// pure functions (no DB, no framework) so the T-30/T-7/T-1 rule can be
// pinned without standing up a server.

func TestContractDaysUntilExpiry(t *testing.T) {
	end, err := ParseDateOnly("2026-12-31")
	if err != nil {
		t.Fatalf("ParseDateOnly: %v", err)
	}
	cases := []struct {
		today string
		want  int
	}{
		{"2026-12-01", 30},
		{"2026-12-24", 7},
		{"2026-12-30", 1},
		{"2026-12-31", 0},
		{"2027-01-01", -1},
	}
	for _, tc := range cases {
		today, err := time.Parse("2006-01-02", tc.today)
		if err != nil {
			t.Fatalf("parse today: %v", err)
		}
		if got := ContractDaysUntilExpiry(end, today); got != tc.want {
			t.Errorf("DaysUntilExpiry(2026-12-31, %s) = %d, want %d", tc.today, got, tc.want)
		}
	}
}

func TestContractReminderStage(t *testing.T) {
	end, err := ParseDateOnly("2026-12-31")
	if err != nil {
		t.Fatalf("ParseDateOnly: %v", err)
	}
	cases := []struct {
		today string
		want  string
		ok    bool
	}{
		{"2026-12-01", "T-30", true},
		{"2026-12-24", "T-7", true},
		{"2026-12-30", "T-1", true},
		{"2026-12-02", "", false},
		{"2026-12-31", "", false},
		{"2027-01-05", "", false},
	}
	for _, tc := range cases {
		today, err := time.Parse("2006-01-02", tc.today)
		if err != nil {
			t.Fatalf("parse today: %v", err)
		}
		got, ok := ContractReminderStage(end, today)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ReminderStage(2026-12-31, %s) = (%q, %v), want (%q, %v)", tc.today, got, ok, tc.want, tc.ok)
		}
	}
}

func TestValidContractStatus(t *testing.T) {
	for _, s := range []ContractStatus{ContractStatusActive, ContractStatusExpired, ContractStatusRenewed, ContractStatusTerminated} {
		if !ValidContractStatus(s) {
			t.Errorf("ValidContractStatus(%q) = false, want true", s)
		}
	}
	for _, s := range []ContractStatus{"", "draft", "ACTIVE"} {
		if ValidContractStatus(s) {
			t.Errorf("ValidContractStatus(%q) = true, want false", s)
		}
	}
}

func TestContractListFilterValidate(t *testing.T) {
	f := &ContractListFilter{}
	if err := f.Validate(); err != nil {
		t.Fatalf("Validate empty filter: %v", err)
	}
	if f.Page != 1 || f.PageSize != 20 || f.Sort != "end_date" || f.Order != "asc" {
		t.Errorf("defaults = page %d size %d sort %q order %q, want 1/20/end_date/asc", f.Page, f.PageSize, f.Sort, f.Order)
	}

	f = &ContractListFilter{Status: "draft"}
	if err := f.Validate(); err == nil {
		t.Error("Validate accepted status draft, want an error")
	}
	f = &ContractListFilter{Sort: "name"}
	if err := f.Validate(); err == nil {
		t.Error("Validate accepted sort name, want an error")
	}
	f = &ContractListFilter{Order: "sideways"}
	if err := f.Validate(); err == nil {
		t.Error("Validate accepted order sideways, want an error")
	}
	f = &ContractListFilter{Keyword: "  acme  ", Sort: "created_at", Order: "desc"}
	if err := f.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if f.Keyword != "acme" {
		t.Errorf("Keyword = %q, want acme (trimmed)", f.Keyword)
	}
}

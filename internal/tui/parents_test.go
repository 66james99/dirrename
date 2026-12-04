package tui

import "testing"

func TestAddParentLevelAppendsHighestParent(t *testing.T) {
	levels := []string{"%date% - %originalname%", "%month%"}
	got := AddParentLevel(levels)
	want := []string{"%date% - %originalname%", "%month%", ""}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestDeleteParentLevelRemovesHighestParent(t *testing.T) {
	levels := []string{"%date% - %originalname%", "%month%", "%year%"}
	got, err := DeleteParentLevel(levels)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"%date% - %originalname%", "%month%"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestDeleteParentLevelRejectsBaseOnly(t *testing.T) {
	if _, err := DeleteParentLevel([]string{"%date%"}); err == nil {
		t.Fatal("expected error when deleting the base level")
	}
}

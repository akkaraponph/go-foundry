package pagination

import (
	"math"
	"slices"
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		page, pageSize, wantPage, wantSize int
	}{
		{0, 0, 1, DefaultPageSize},
		{-5, -1, 1, DefaultPageSize},
		{3, 10, 3, 10},
		{1, MaxPageSize + 1, 1, MaxPageSize},
	}
	for _, tt := range tests {
		page, size := Normalize(tt.page, tt.pageSize)
		if page != tt.wantPage || size != tt.wantSize {
			t.Errorf("Normalize(%d, %d) = (%d, %d), want (%d, %d)",
				tt.page, tt.pageSize, page, size, tt.wantPage, tt.wantSize)
		}
	}
}

func TestBounds(t *testing.T) {
	tests := []struct {
		name                  string
		total, page, pageSize int
		wantStart, wantEnd    int
	}{
		{"first page", 5, 1, 2, 0, 2},
		{"middle page", 5, 2, 2, 2, 4},
		{"partial last page", 5, 3, 2, 4, 5},
		{"exact last page", 4, 2, 2, 2, 4},
		{"past last page", 5, 4, 2, 0, 0},
		{"empty collection", 0, 1, 10, 0, 0},
		{"zero page", 5, 0, 2, 0, 0},
		{"negative page", 5, -1, 2, 0, 0},
		{"zero page size", 5, 1, 0, 0, 0},
		{"page size above total", 3, 1, 100, 0, 3},
		{"max int page", 5, math.MaxInt, 100, 0, 0},
		{"max int page size", 5, 1, math.MaxInt, 0, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end := Bounds(tt.total, tt.page, tt.pageSize)
			if start != tt.wantStart || end != tt.wantEnd {
				t.Fatalf("Bounds(%d, %d, %d) = (%d, %d), want (%d, %d)",
					tt.total, tt.page, tt.pageSize, start, end, tt.wantStart, tt.wantEnd)
			}
		})
	}
}

func TestSlice(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}
	got := Slice(items, 2, 2)
	if !slices.Equal(got, []int{3, 4}) {
		t.Fatalf("Slice page 2 = %v, want [3 4]", got)
	}
	got[0] = 99
	if items[2] != 3 {
		t.Fatal("Slice result aliases the input")
	}
	if empty := Slice(items, 9, 2); empty == nil || len(empty) != 0 {
		t.Fatalf("Slice past end = %#v, want non-nil empty", empty)
	}
	if empty := Slice[int](nil, 1, 2); empty == nil || len(empty) != 0 {
		t.Fatalf("Slice of nil = %#v, want non-nil empty", empty)
	}
}

func TestSortedMapPage(t *testing.T) {
	m := map[string]int{"c": 3, "a": 1, "e": 5, "b": 2, "d": 4}
	pages := [][]int{{1, 2}, {3, 4}, {5}}
	for i, want := range pages {
		if got := SortedMapPage(m, i+1, 2); !slices.Equal(got, want) {
			t.Fatalf("page %d = %v, want %v", i+1, got, want)
		}
	}
	for _, page := range []int{0, 4, math.MaxInt} {
		if got := SortedMapPage(m, page, 2); got == nil || len(got) != 0 {
			t.Fatalf("page %d = %#v, want non-nil empty", page, got)
		}
	}
	if got := SortedMapPage(map[string]int{}, 1, 2); got == nil || len(got) != 0 {
		t.Fatalf("empty map = %#v, want non-nil empty", got)
	}
}

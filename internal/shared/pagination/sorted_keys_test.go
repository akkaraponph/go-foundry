package pagination

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestSortedKeysInsertRemove(t *testing.T) {
	var keys SortedKeys[string]
	for _, k := range []string{"c", "a", "b"} {
		if !keys.Insert(k) {
			t.Fatalf("insert %q reported duplicate", k)
		}
	}
	if keys.Insert("b") || keys.Len() != 3 {
		t.Fatalf("duplicate insert changed set: %v", keys.keys)
	}
	if !slices.Equal(keys.keys, []string{"a", "b", "c"}) {
		t.Fatalf("keys = %v", keys.keys)
	}
	if !keys.Remove("b") || keys.Remove("b") || keys.Remove("zz") {
		t.Fatal("remove reported wrong presence")
	}
	if !slices.Equal(keys.keys, []string{"a", "c"}) {
		t.Fatalf("keys = %v", keys.keys)
	}
}

// IndexedPage must return exactly what SortedMapPage returns for the same map.
func TestIndexedPageMatchesSortedMapPage(t *testing.T) {
	m := map[string]int{}
	var keys SortedKeys[string]
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range 500 {
		k := fmt.Sprintf("k%04d", rng.IntN(1000))
		m[k] = i
		keys.Insert(k)
		if i%7 == 0 {
			delete(m, k)
			keys.Remove(k)
		}
	}
	for _, size := range []int{1, 3, 20, 100} {
		for page := 0; page <= keys.Len()/size+2; page++ {
			got := IndexedPage(&keys, m, page, size)
			want := SortedMapPage(m, page, size)
			if got == nil || !slices.Equal(got, want) {
				t.Fatalf("page %d size %d: got %v, want %v", page, size, got, want)
			}
		}
	}
	if got := IndexedPage(&keys, m, math.MaxInt, math.MaxInt); got == nil || len(got) != 0 {
		t.Fatalf("extreme page = %v", got)
	}
}

func BenchmarkListPage(b *testing.B) {
	m := map[string]int{}
	var keys SortedKeys[string]
	for i := range 100_000 {
		k := fmt.Sprintf("%032x", i*2654435761)
		m[k] = i
		keys.Insert(k)
	}
	b.Run("SortedMapPage", func(b *testing.B) {
		for b.Loop() {
			SortedMapPage(m, 10, 20)
		}
	})
	b.Run("IndexedPage", func(b *testing.B) {
		for b.Loop() {
			IndexedPage(&keys, m, 10, 20)
		}
	})
}

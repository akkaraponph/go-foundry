package pagination

import (
	"cmp"
	"slices"
)

// SortedKeys keeps a set of keys in ascending order so a page can be read
// in O(log n + pageSize) instead of sorting the whole collection per request.
// Insert and Remove cost O(n) for the shift. It is not synchronized: use it
// under the same lock that guards the map it indexes.
type SortedKeys[K cmp.Ordered] struct {
	keys []K
}

// Insert adds key and reports whether it was absent.
func (s *SortedKeys[K]) Insert(key K) bool {
	i, found := slices.BinarySearch(s.keys, key)
	if found {
		return false
	}
	s.keys = slices.Insert(s.keys, i, key)
	return true
}

// Remove deletes key and reports whether it was present.
func (s *SortedKeys[K]) Remove(key K) bool {
	i, found := slices.BinarySearch(s.keys, key)
	if !found {
		return false
	}
	s.keys = slices.Delete(s.keys, i, i+1)
	return true
}

// Len returns the number of keys.
func (s *SortedKeys[K]) Len() int { return len(s.keys) }

// IndexedPage returns one page of m's values in the order of keys. Every key
// must be present in m. The result is a new slice, empty and never nil when
// the page holds no items.
func IndexedPage[K cmp.Ordered, V any](keys *SortedKeys[K], m map[K]V, page, pageSize int) []V {
	start, end := Bounds(keys.Len(), page, pageSize)
	result := make([]V, 0, end-start)
	for _, key := range keys.keys[start:end] {
		result = append(result, m[key])
	}
	return result
}

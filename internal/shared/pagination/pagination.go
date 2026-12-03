// Package pagination normalizes page requests and slices collections into
// one-based pages.
package pagination

import (
	"cmp"
	"maps"
	"slices"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// Normalize returns a one-based page and a bounded page size.
func Normalize(page, pageSize int) (int, int) {
	if pageSize < 1 {
		pageSize = DefaultPageSize
	}
	return max(page, 1), min(pageSize, MaxPageSize)
}

// Bounds returns the half-open range [start, end) of a one-based page within
// a collection of total items. It returns start == end when page or pageSize
// is below 1 or the page lies past the last item. It does not overflow for
// any page value.
func Bounds(total, page, pageSize int) (start, end int) {
	if page < 1 || pageSize < 1 || total < 1 || page-1 > (total-1)/pageSize {
		return 0, 0
	}
	start = (page - 1) * pageSize
	return start, start + min(pageSize, total-start)
}

// Slice returns one page of items as a new slice, so callers cannot alias the
// input. The result is empty, never nil, when the page holds no items.
func Slice[T any](items []T, page, pageSize int) []T {
	start, end := Bounds(len(items), page, pageSize)
	return append(make([]T, 0, end-start), items[start:end]...)
}

// SortedMapPage returns one page of the map's values ordered by key. The
// result is empty, never nil, when the page holds no items. It reads m without
// locking: call it inside the lock that guards m, such as the mutex or database transaction that owns it.
func SortedMapPage[K cmp.Ordered, V any](m map[K]V, page, pageSize int) []V {
	start, end := Bounds(len(m), page, pageSize)
	if start == end {
		return []V{}
	}
	keys := slices.Sorted(maps.Keys(m))
	result := make([]V, 0, end-start)
	for _, key := range keys[start:end] {
		result = append(result, m[key])
	}
	return result
}

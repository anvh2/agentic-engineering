package repository

import (
	"cmp"
	"slices"
)

// shares splits budget among demands fairly: none gets more than it asks for,
// and what a small one leaves goes to the others.
func shares(demands []int, budget int) []int {
	order := make([]int, len(demands))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(demands[a], demands[b]) })
	given := make([]int, len(demands))
	remaining := max(budget, 0)
	for position, i := range order {
		given[i] = min(demands[i], remaining/(len(order)-position))
		remaining -= given[i]
	}
	return given
}

// total is the cost of every item.
func total[T any](items []T, cost func(T) int) int {
	sum := 0
	for _, item := range items {
		sum += cost(item)
	}
	return sum
}

// take returns the leading items that fit in room.
func take[T any](room int, items []T, cost func(T) int) []T {
	for i, item := range items {
		room -= cost(item)
		if room < 0 {
			return items[:i]
		}
	}
	return items
}

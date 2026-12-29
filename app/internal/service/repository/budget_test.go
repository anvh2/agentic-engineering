package repository

import (
	"slices"
	"testing"
)

func TestSharesAreFairAndUnusedRoomGoesToTheOthers(t *testing.T) {
	cases := []struct {
		demands []int
		budget  int
		want    []int
	}{
		{demands: []int{10, 10}, budget: 100, want: []int{10, 10}},
		{demands: []int{500, 500}, budget: 100, want: []int{50, 50}},
		{demands: []int{500, 20, 500}, budget: 120, want: []int{50, 20, 50}},
		{demands: []int{500}, budget: -1, want: []int{0}},
		{demands: nil, budget: 10, want: []int{}},
	}
	for _, c := range cases {
		if got := shares(c.demands, c.budget); !slices.Equal(got, c.want) {
			t.Errorf("shares(%v, %d) = %v, want %v", c.demands, c.budget, got, c.want)
		}
	}
}

func TestTakeKeepsThePrefixThatFits(t *testing.T) {
	size := func(n int) int { return n }
	items := []int{4, 4, 4, 1}
	if got := take(10, items, size); !slices.Equal(got, []int{4, 4}) {
		t.Fatalf("take = %v; a later, smaller item must not jump the queue", got)
	}
	if got := take(total(items, size), items, size); !slices.Equal(got, items) {
		t.Fatalf("take = %v when everything fits", got)
	}
}

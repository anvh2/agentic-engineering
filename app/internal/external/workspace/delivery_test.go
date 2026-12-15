package workspace

import (
	"context"
	"testing"
)

func TestCheckDelivery(t *testing.T) {
	cases := []struct {
		name  string
		local map[string]string
		other map[string]string
		want  Delivery
	}{
		{name: "unchanged checkout", want: DeliveryApplies},
		{name: "unrelated commit", other: map[string]string{"other.txt": "x"}, want: DeliveryApplies},
		{
			name:  "conflicting commit",
			other: map[string]string{"shared.txt": "theirs\n"},
			want:  DeliveryConflicts,
		},
		{name: "unrelated local work", local: map[string]string{"notes.txt": "mine"}, want: DeliveryApplies},
		{
			name:  "local work in a changed file",
			local: map[string]string{"shared.txt": "mine\n"},
			want:  DeliveryLocalChanges,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo, git := fixtureRepository(t, map[string]string{".gitignore": ".worktrees/\n", "shared.txt": "base\n"})
			assignee, err := Create(ctx, repo, "assignee")
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, assignee.Dir, "shared.txt", "ours\n")
			snapshot, err := assignee.Capture(ctx, "fixture snapshot")
			if err != nil {
				t.Fatal(err)
			}
			for name, content := range tc.other {
				writeFile(t, repo.Path, name, content)
				git("add", name)
				git("-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "other")
			}
			for name, content := range tc.local {
				writeFile(t, repo.Path, name, content)
			}
			head := git("rev-parse", "HEAD")
			status := git("status", "--porcelain")
			got, err := CheckDelivery(ctx, repo.Path, snapshot.Commit, snapshot.Files)
			if err != nil || got != tc.want {
				t.Fatalf("delivery = %q, %v; want %q", got, err, tc.want)
			}
			if git("rev-parse", "HEAD") != head || git("status", "--porcelain") != status {
				t.Fatal("checking delivery changed the checkout")
			}
		})
	}
}

package featurewire

import (
	"reflect"
	"testing"

	changesapi "github.com/cocofhu/grasp/internal/worktree/api"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

func TestReadyReposPreserveCheckoutOrderAndBaseline(t *testing.T) {
	got := readyRepos([]projectapi.Repo{
		{Name: "z", RepoDirName: "checkout", BaseSHA: "abc", Ready: true},
		{Name: "incomplete", BaseSHA: "def"},
		{Name: "a", RepoDirName: "other", BaseSHA: "123", Ready: true},
	})
	want := []changesapi.Repo{{Name: "z", RepoDirName: "checkout", BaseSHA: "abc"}, {Name: "a", RepoDirName: "other", BaseSHA: "123"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("members: %+v", got)
	}
}

package projects

import (
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
)

func TestReadyReposPreserveCheckoutOrderAndBaseline(t *testing.T) {
	got := readyRepos([]api.Repo{
		{Name: "z", RepoDirName: "checkout", BaseSHA: "abc", Ready: true},
		{Name: "incomplete", BaseSHA: "def"},
		{Name: "a", RepoDirName: "other", BaseSHA: "123", Ready: true},
	})
	want := []changesapi.Repo{{Name: "z", RepoDirName: "checkout", BaseSHA: "abc"}, {Name: "a", RepoDirName: "other", BaseSHA: "123"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("members: %+v", got)
	}
}

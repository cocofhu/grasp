package github

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSeparateRepositorySearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		var list []string
		for _, name := range []string{"one", "two"} {
			if !strings.Contains(q, "is:pr") && strings.Contains(q, "repo:org/"+name) && r.Header.Get("Authorization") == "Bearer fake-"+name {
				list = append(list, fmt.Sprintf(`{"number":1,"repository_url":"https://api.github.com/repos/org/%s","title":"ok"}`, name))
			}
		}
		if _, err := fmt.Fprintf(w, `{"total_count":%d,"items":[%s]}`, len(list), strings.Join(list, ",")); err != nil {
			t.Errorf("write search response: %v", err)
		}
	}))
	defer server.Close()
	client := NewReferenceClient(server.URL, server.Client())
	req := githubSearchRequest{Query: "ok", Repos: []githubRepo{{Owner: "org", Repo: "one"}, {Owner: "org", Repo: "two"}}}
	got, err := client.Search(t.Context(), req, func(r githubRepo) string { return "fake-" + r.Repo })
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Incomplete || got.Total == nil || *got.Total != 2 || searchCounts(got) != "2/0" {
		t.Errorf("expected two issues from different repositories, got %+v with counts %s", got, searchCounts(got))
	}
}

func TestMergeRepositoryPages(t *testing.T) {
	var batches []repositoryBatch
	count := 15
	for _, repo := range []string{"one", "two"} {
		result := githubSearchResult{Total: &count}
		for i := range count {
			result.Items = append(result.Items, githubItem{Target: fmt.Sprintf("%s#%02d", repo, i), UpdatedAt: fmt.Sprintf("%02d", i)})
		}
		batches = append(batches, repositoryBatch{page: result})
	}
	first, err := mergeRepositoryPages(batches, 1)
	if err != nil || first.NextPage != 2 || len(first.Items) != 20 || first.Items[19].Target != "two#05" {
		t.Fatalf("page one: %+v %v", first, err)
	}
	second, err := mergeRepositoryPages(batches, 2)
	if err != nil || second.NextPage != 0 || len(second.Items) != 10 || second.Items[0].Target != "one#04" {
		t.Fatalf("page two: %+v %v", second, err)
	}
	failed := repositoryBatch{err: errors.New("repository offline")}
	batches[1] = failed
	partial, err := mergeRepositoryPages(batches, 1)
	if err != nil || !partial.Incomplete || partial.Total != nil || len(partial.Items) != 15 {
		t.Fatalf("partial: %+v %v", partial, err)
	}
	if _, err := mergeRepositoryPages([]repositoryBatch{failed, failed}, 1); !errors.Is(err, failed.err) {
		t.Fatalf("all failed: %v", err)
	}
}

func TestMergeRepositoryPagesKeepsOnlyCompleteCounts(t *testing.T) {
	count, zero := githubPageSize+1, 0
	batches := []repositoryBatch{
		{page: githubSearchResult{Total: &count, Counts: &githubCounts{Issue: &count, PR: &zero}}},
		{page: githubSearchResult{Counts: &githubCounts{PR: &zero}}},
	}
	page, err := mergeRepositoryPages(batches, 1)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != nil || page.NextPage != 2 {
		t.Fatalf("partial total should allow paging without reporting a total: %+v", page)
	}
	if page.Counts == nil || page.Counts.Issue != nil || page.Counts.PR == nil || *page.Counts.PR != 0 {
		t.Fatalf("only the zero PR count is complete: %+v", page.Counts)
	}
}

func TestEqualTimestampsAcrossGrowingPrefixes(t *testing.T) {
	batches := make([]repositoryBatch, 2)
	count := githubPageSize + 1
	batches[0].page.Total = &count
	for i := 1; i <= count; i++ {
		batches[0].page.Items = append(batches[0].page.Items, githubItem{
			Target: fmt.Sprintf("org/one#%d", i), UpdatedAt: "2026-12-01T00:00:00Z",
		})
		if i < githubPageSize {
			continue
		}
		page, err := mergeRepositoryPages(batches, i-githubPageSize+1)
		if err != nil || len(page.Items) == 0 || page.Items[len(page.Items)-1].Target != fmt.Sprintf("org/one#%d", i) {
			t.Errorf("unstable last result for prefix %d: %+v, %v", i, page.Items, err)
		}
	}
}

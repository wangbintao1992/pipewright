package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/huangchengsir/pipewright/internal/auth"
	"github.com/huangchengsir/pipewright/internal/run"
)

type recentBranchesRunStub struct{ run.Service }

func (recentBranchesRunStub) RecentBranches(context.Context, string, int) ([]run.RecentBranch, error) {
	return []run.RecentBranch{
		{Branch: "feature/a", LastUsedAt: "2026-12-10T02:00:00Z"},
		{Branch: "main", LastUsedAt: "2026-12-10T01:00:00Z"},
	}, nil
}

func TestRecentBranchesEndpoint(t *testing.T) {
	st := testStoreAuth(t)
	svc := auth.NewService(st.DB, nil)
	if err := svc.Bootstrap("admin", "testpass"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	srv := httptest.NewServer(New(testWebFSAuth(), svc, WithRuns(recentBranchesRunStub{}, nil)))
	t.Cleanup(srv.Close)
	client := newTestClient(t)
	csrf := loginWithClient(t, client, srv.URL)

	resp := doJSON(t, client, http.MethodGet, srv.URL+"/api/projects/p1/recent-branches", csrf, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	var body struct {
		Branches []run.RecentBranch `json:"branches"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Branches) != 2 || body.Branches[0].Branch != "feature/a" || body.Branches[1].Branch != "main" {
		t.Fatalf("branches=%+v", body.Branches)
	}
}

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/gen/proto/go/session/v1/sessionv1connect"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/tests/demo/scenario"
)

// backlogOnly sends BacklogService calls to the server and drops the rest, which
// need a whole running server (website-ci's smoke recording covers those).
type backlogOnly struct {
	scenario.HTTPClient
	// home stands in for the server's scratch HOME.
	home string
}

func (c backlogOnly) Call(ctx context.Context, service, method string, req, resp any) error {
	if method == "ListPathCompletions" {
		prefix, _ := req.(map[string]any)["pathPrefix"].(string)
		_, statErr := os.Stat(prefix)
		data, err := json.Marshal(map[string]any{"baseDir": c.home, "pathExists": statErr == nil})
		if err != nil {
			return err
		}
		return json.Unmarshal(data, resp)
	}
	if service != "BacklogService" {
		return nil
	}
	return c.HTTPClient.Call(ctx, service, method, req, resp)
}

func asOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(middleware.ContextWithOwnerSession(r.Context())))
	})
}

// kibitzer:ignore long-function -- one linear arrange/act/assert test.
// The fake client in scenario's tests accepts any transition; this runs the seeder
// against the real handlers so a workflow rule change fails here, not at deploy.
func TestBacklogSeedingPassesTheRealWorkflowRules(t *testing.T) {
	t.Parallel()
	storage, err := session.NewStorageWithRepository(session.NewTestEntRepository(t))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	path, handler := sessionv1connect.NewBacklogServiceHandler(backlogsvc.NewBacklogService(storage, nil, nil, nil, nil, nil))
	// The seeder signs in as the owner against a real server; stamp that here.
	mux.Handle("/api"+path, http.StripPrefix("/api", asOwner(handler)))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	c, err := scenario.Compose([]string{"backlog"}, scenario.Deps{OwnHome: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ref := time.Now()
	client := backlogOnly{HTTPClient: scenario.HTTPClient{BaseURL: srv.URL}, home: t.TempDir()}
	if err := c.SeedRPC(t.Context(), client, ref); err != nil {
		t.Fatal(err)
	}

	listed, err := sessionv1connect.NewBacklogServiceClient(srv.Client(), srv.URL+"/api").
		ListBacklogItems(t.Context(), connect.NewRequest(&sessionv1.ListBacklogItemsRequest{IncludeTerminal: true}))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, it := range listed.Msg.Items {
		got[it.Title] = it.Status
	}
	bundle, err := c.Bundle(ref)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range bundle.Backlog {
		if got[want.Title] != want.Status {
			t.Errorf("%q: status %q, want %q", want.Title, got[want.Title], want.Status)
		}
	}
}

func TestRPCStageRefusesTheLiveServicePorts(t *testing.T) {
	t.Parallel()
	for _, url := range []string{"http://localhost:8543", "https://box:8444/"} {
		err := run([]string{"rpc", "--scenario", "approvals", "--url", url, "--workdir", t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "live service") {
			t.Errorf("%s: want a refusal, got %v", url, err)
		}
	}
}

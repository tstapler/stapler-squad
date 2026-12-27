package github

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

// refAPI fakes the three calls CreateBranchFromDefault makes; the POST answers
// with status and body, and got receives its payload.
func refAPI(status int, body string, got *map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/acme/api":
			_, _ = w.Write([]byte(`{"default_branch":"release/v2"}`))
		case "GET /repos/acme/api/git/ref/heads/release/v2":
			_, _ = w.Write([]byte(`{"object":{"sha":"abc123"}}`))
		case "POST /repos/acme/api/git/refs":
			if got != nil {
				_ = json.NewDecoder(r.Body).Decode(got)
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	}
}

func branchRepoRef(t *testing.T) RepoRef {
	t.Helper()
	ref, err := NewRepoRef("acme", "api")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestCreateBranchFromDefault_should_PointNewRefAtDefaultHead_When_BranchIsNew(t *testing.T) {
	got := map[string]string{}
	startGitHubCom(t, refAPI(http.StatusCreated, `{}`, &got))

	created, err := CreateBranchFromDefault(t.Context(), branchRepoRef(t), "jules/item")

	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if got["ref"] != "refs/heads/jules/item" || got["sha"] != "abc123" {
		t.Fatalf("payload=%v", got)
	}
}

func TestCreateBranchFromDefault_should_ClassifyRefusal_When_GitHubRejects(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		denied  bool
		wantErr bool
	}{
		{"already exists", http.StatusUnprocessableEntity, `{"message":"Reference already exists"}`, false, false},
		{"invalid name", http.StatusUnprocessableEntity, `{"message":"refs/heads/a..b is not a valid ref name."}`, false, true},
		{"forbidden", http.StatusForbidden, `{"message":"Resource not accessible by personal access token"}`, true, true},
		{"hidden as 404", http.StatusNotFound, `{"message":"Not Found"}`, true, true},
		{"server error", http.StatusBadGateway, ``, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			startGitHubCom(t, refAPI(tc.status, tc.body, nil))

			created, err := CreateBranchFromDefault(t.Context(), branchRepoRef(t), "jules/item")

			if created || (err != nil) != tc.wantErr || errors.Is(err, ErrRefWriteDenied) != tc.denied {
				t.Fatalf("created=%v err=%v", created, err)
			}
		})
	}
}

// A token that cannot read a private repository gets 404 on the first read.
func TestCreateBranchFromDefault_should_ReportDenied_When_RepositoryCannotBeRead(t *testing.T) {
	startGitHubCom(t, http.NotFoundHandler())

	_, err := CreateBranchFromDefault(t.Context(), branchRepoRef(t), "jules/item")

	if !errors.Is(err, ErrRefWriteDenied) {
		t.Fatalf("err=%v", err)
	}
}

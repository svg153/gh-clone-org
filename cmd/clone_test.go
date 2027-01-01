package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

type mockRESTClient struct {
	responses map[string]string
	errs      map[string]error
	calls     []string
}

func (m *mockRESTClient) Get(path string, response interface{}) error {
	m.calls = append(m.calls, path)
	if err, ok := m.errs[path]; ok {
		return err
	}
	raw, ok := m.responses[path]
	if !ok {
		return fmt.Errorf("unexpected path: %s", path)
	}
	return json.Unmarshal([]byte(raw), response)
}

func TestValidateTarget_NonExistent(t *testing.T) {
	// This will fail because the org doesn't exist, but it tests the flow
	err := validateTarget("this-org-definitely-does-not-exist-xyz-123", false)
	if err == nil {
		t.Error("expected error for non-existent org")
	}
}

func TestValidateTarget_User(t *testing.T) {
	// This should fail because "dependabot[bot]" is a user, not an org
	err := validateTarget("dependabot[bot]", false)
	if err == nil {
		t.Error("expected error for user")
	}
}

func TestValidateTarget_UserMode(t *testing.T) {
	// In user mode, dependabot[bot] should pass (it's a user)
	// But without a real token, this will fail on API call — just check it doesn't panic
	_ = validateTarget("dependabot[bot]", true)
}

func TestValidateTargetWithClient(t *testing.T) {
	tests := []struct {
		name     string
		target   string
		userMode bool
		client   *mockRESTClient
		wantErr  bool
	}{
		{
			name:     "valid org",
			target:   "acme",
			userMode: false,
			client: &mockRESTClient{responses: map[string]string{
				"users/acme": `{"type":"Organization"}`,
				"orgs/acme":  `{"login":"acme"}`,
			}},
		},
		{
			name:     "user rejected without --user",
			target:   "alice",
			userMode: false,
			client: &mockRESTClient{responses: map[string]string{
				"users/alice": `{"type":"User"}`,
			}},
			wantErr: true,
		},
		{
			name:     "valid user with --user",
			target:   "alice",
			userMode: true,
			client: &mockRESTClient{responses: map[string]string{
				"users/alice": `{"type":"User"}`,
			}},
		},
		{
			name:     "org rejected with --user",
			target:   "acme",
			userMode: true,
			client: &mockRESTClient{responses: map[string]string{
				"users/acme": `{"type":"Organization"}`,
			}},
			wantErr: true,
		},
		{
			name:     "api failure on user lookup",
			target:   "missing",
			userMode: false,
			client: &mockRESTClient{errs: map[string]error{
				"users/missing": errors.New("404 Not Found"),
			}},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateTargetWithClient(tc.client, tc.target, tc.userMode)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateTargetWithClient() err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestFlagParsing(t *testing.T) {
	if err := cloneCmd.Flags().Parse([]string{
		"--update-org-folder",
		"--disable-clone-protection",
		"--skip-archived",
		"--skip-forks",
		"--include-pattern", "api-*",
		"--include-pattern", "cli-*",
		"--exclude-pattern", "*-old",
		"--limit", "5",
		"--dry-run",
		"--user",
		"--parallel", "4",
		"--bare",
		"-vv",
	}); err != nil {
		t.Fatalf("Flags().Parse() failed: %v", err)
	}
	t.Cleanup(func() {
		_ = cloneCmd.Flags().Set("update-org-folder", "false")
		_ = cloneCmd.Flags().Set("disable-clone-protection", "false")
		_ = cloneCmd.Flags().Set("skip-archived", "false")
		_ = cloneCmd.Flags().Set("skip-forks", "false")
		_ = cloneCmd.Flags().Set("limit", "0")
		_ = cloneCmd.Flags().Set("dry-run", "false")
		_ = cloneCmd.Flags().Set("user", "false")
		_ = cloneCmd.Flags().Set("parallel", "0")
		_ = cloneCmd.Flags().Set("bare", "false")
	})

	if v, _ := cloneCmd.Flags().GetBool("skip-archived"); !v {
		t.Error("expected skip-archived=true")
	}
	if v, _ := cloneCmd.Flags().GetBool("skip-forks"); !v {
		t.Error("expected skip-forks=true")
	}
	if v, _ := cloneCmd.Flags().GetBool("update-org-folder"); !v {
		t.Error("expected update-org-folder=true")
	}
	if v, _ := cloneCmd.Flags().GetBool("disable-clone-protection"); !v {
		t.Error("expected disable-clone-protection=true")
	}
	if v, _ := cloneCmd.Flags().GetBool("dry-run"); !v {
		t.Error("expected dry-run=true")
	}
	if v, _ := cloneCmd.Flags().GetBool("user"); !v {
		t.Error("expected user=true")
	}
	if v, _ := cloneCmd.Flags().GetBool("bare"); !v {
		t.Error("expected bare=true")
	}
	if v, _ := cloneCmd.Flags().GetInt("limit"); v != 5 {
		t.Errorf("limit = %d, want 5", v)
	}
	if v, _ := cloneCmd.Flags().GetInt("parallel"); v != 4 {
		t.Errorf("parallel = %d, want 4", v)
	}
	if v, _ := cloneCmd.Flags().GetCount("verbose"); v != 2 {
		t.Errorf("verbose = %d, want 2", v)
	}
	if got, _ := cloneCmd.Flags().GetStringArray("include-pattern"); !reflect.DeepEqual(got, []string{"api-*", "cli-*"}) {
		t.Errorf("include-pattern = %v, want [api-* cli-*]", got)
	}
	if got, _ := cloneCmd.Flags().GetStringArray("exclude-pattern"); !reflect.DeepEqual(got, []string{"*-old"}) {
		t.Errorf("exclude-pattern = %v, want [*-old]", got)
	}
}

func TestMatchesAnyPattern(t *testing.T) {
	if !matchesAnyPattern("service-api", []string{"web-*", "service-*"}) {
		t.Error("expected glob match")
	}
	if !matchesAnyPattern("repo-42", []string{`^repo-\d+$`}) {
		t.Error("expected regex match")
	}
	if matchesAnyPattern("docs", []string{"api-*", `^repo-\d+$`}) {
		t.Error("expected non-match")
	}
}

func TestFetchRepoSSHURLs_FiltersAndHostRewrite(t *testing.T) {
	sample := []repoSummary{
		{Name: "api-core", SSHURL: "git@github.com:acme/api-core.git"},
		{Name: "api-legacy", SSHURL: "git@github.com:acme/api-legacy.git", Archived: true},
		{Name: "api-fork", SSHURL: "git@github.com:acme/api-fork.git", Fork: true},
		{Name: "api-old", SSHURL: "git@github.com:acme/api-old.git"},
		{Name: "web-app", SSHURL: "git@github.com:acme/web-app.git"},
		{Name: "api-v2", SSHURL: "git@github.com:acme/api-v2.git"},
	}
	raw, err := json.Marshal(sample)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	client := &mockRESTClient{
		responses: map[string]string{
			"orgs/acme/repos?per_page=100&page=1": string(raw),
		},
	}

	cfg := &config{
		skipArchived:    true,
		skipForks:       true,
		includePatterns: []string{"api-*"},
		excludePatterns: []string{"*-old"},
		limit:           1,
	}

	urls, err := fetchRepoSSHURLs(client, "orgs/acme/repos?per_page=%d&page=%d", "github.com-work", cfg, nil, "failed to list repos")
	if err != nil {
		t.Fatalf("fetchRepoSSHURLs() unexpected error: %v", err)
	}

	want := []string{"git@github.com-work:acme/api-core.git"}
	if !reflect.DeepEqual(urls, want) {
		t.Errorf("urls = %v, want %v", urls, want)
	}
}

func TestRunParallelClone(t *testing.T) {
	jobs := make([]cloneJob, 6)
	for i := range jobs {
		jobs[i] = cloneJob{name: fmt.Sprintf("repo-%d", i), url: fmt.Sprintf("git@github.com:acme/repo-%d.git", i)}
	}

	var active, maxSeen, completed atomic.Int32
	errs := runParallelClone(jobs, 2, func(j cloneJob) error {
		cur := active.Add(1)
		for {
			prev := maxSeen.Load()
			if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		active.Add(-1)
		completed.Add(1)
		if j.name == "repo-3" {
			return errors.New("boom")
		}
		return nil
	})

	if completed.Load() != int32(len(jobs)) {
		t.Errorf("completed = %d, want %d", completed.Load(), len(jobs))
	}
	if maxSeen.Load() > 2 {
		t.Errorf("max concurrency = %d, want <= 2", maxSeen.Load())
	}
	if len(errs) != 1 {
		t.Fatalf("len(errs) = %d, want 1 (%v)", len(errs), errs)
	}
}

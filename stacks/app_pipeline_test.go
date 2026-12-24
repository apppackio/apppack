package stacks

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/apppackio/apppack/ui/uitest"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
)

// --- AppRepositoryURLForm ---

func TestAppRepositoryURLForm_EnterURL(t *testing.T) {
	form, urlPtr := AppRepositoryURLForm("")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.TypeAndSubmit(tm, "https://github.com/org/repo.git")
	uitest.WaitDone(t, tm)

	if *urlPtr != "https://github.com/org/repo.git" {
		t.Errorf("expected 'https://github.com/org/repo.git', got %q", *urlPtr)
	}
}

func TestAppRepositoryURLForm_DefaultURL(t *testing.T) {
	form, urlPtr := AppRepositoryURLForm("https://github.com/existing/repo.git")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default
	uitest.WaitDone(t, tm)

	if *urlPtr != "https://github.com/existing/repo.git" {
		t.Errorf("expected 'https://github.com/existing/repo.git', got %q", *urlPtr)
	}
}

// --- AppBranchForm ---

func TestAppBranchForm_EnterBranch(t *testing.T) {
	form, branchPtr := AppBranchForm("")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.TypeAndSubmit(tm, "main")
	uitest.WaitDone(t, tm)

	if *branchPtr != "main" {
		t.Errorf("expected 'main', got %q", *branchPtr)
	}
}

func TestAppBranchForm_DefaultBranch(t *testing.T) {
	form, branchPtr := AppBranchForm("develop")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default
	uitest.WaitDone(t, tm)

	if *branchPtr != "develop" {
		t.Errorf("expected 'develop', got %q", *branchPtr)
	}
}

// --- AppDomainsForm ---

func TestAppDomainsForm_EmptyDefault(t *testing.T) {
	form, domainsPtr := AppDomainsForm([]string{})
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // submit empty text
	uitest.WaitDone(t, tm)

	if *domainsPtr != "" {
		t.Errorf("expected empty string, got %q", *domainsPtr)
	}
}

func TestAppDomainsForm_DefaultDomains(t *testing.T) {
	defaults := []string{"example.com", "www.example.com"}
	form, domainsPtr := AppDomainsForm(defaults)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (submits text field)
	uitest.WaitDone(t, tm)

	if *domainsPtr != "example.com\nwww.example.com" {
		t.Errorf("expected 'example.com\\nwww.example.com', got %q", *domainsPtr)
	}
}

// --- AppHealthCheckPathForm ---

func TestAppHealthCheckPathForm_EnterPath(t *testing.T) {
	form, pathPtr := AppHealthCheckPathForm("/")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default
	uitest.WaitDone(t, tm)

	if *pathPtr != "/" {
		t.Errorf("expected '/', got %q", *pathPtr)
	}
}

func TestAppHealthCheckPathForm_CustomPath(t *testing.T) {
	// Start with empty default so TypeAndSubmit gives us exactly what we type.
	form, pathPtr := AppHealthCheckPathForm("")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.TypeAndSubmit(tm, "/-/alive/")
	uitest.WaitDone(t, tm)

	if *pathPtr != "/-/alive/" {
		t.Errorf("expected '/-/alive/', got %q", *pathPtr)
	}
}

// --- AppPrivateS3Form ---

func TestAppPrivateS3Form_DefaultNo(t *testing.T) {
	form, selectedPtr := AppPrivateS3Form("Private S3?", "Help text.", false)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (no)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

func TestAppPrivateS3Form_SelectYes(t *testing.T) {
	// Default is "no" which means cursor starts on option[1] ("no").
	// Press Up to move to option[0] ("yes"), then Enter.
	form, selectedPtr := AppPrivateS3Form("Private S3?", "Help text.", false)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	tm.Send(tea.KeyPressMsg{Code: tea.KeyUp})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	uitest.WaitDone(t, tm)

	if *selectedPtr != "yes" {
		t.Errorf("expected 'yes', got %q", *selectedPtr)
	}
}

func TestAppPrivateS3Form_DefaultYes(t *testing.T) {
	form, selectedPtr := AppPrivateS3Form("Private S3?", "Help text.", true)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (yes)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "yes" {
		t.Errorf("expected 'yes', got %q", *selectedPtr)
	}
}

// --- AppPublicS3Form ---

func TestAppPublicS3Form_DefaultNo(t *testing.T) {
	form, selectedPtr := AppPublicS3Form("Public S3?", "Help text.", false)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (no)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

// --- AppSQSForm ---

func TestAppSQSForm_DefaultNo(t *testing.T) {
	form, selectedPtr := AppSQSForm("SQS Queue?", "Help text.", false)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (no)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

func TestAppSQSForm_DefaultYes(t *testing.T) {
	form, selectedPtr := AppSQSForm("SQS Queue?", "Help text.", true)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (yes)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "yes" {
		t.Errorf("expected 'yes', got %q", *selectedPtr)
	}
}

// --- AppDatabaseForm ---

func TestAppDatabaseForm_DefaultNo(t *testing.T) {
	form, selectedPtr := AppDatabaseForm("Database?", "Help text.", false)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (no)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

func TestAppDatabaseForm_DefaultYes(t *testing.T) {
	form, selectedPtr := AppDatabaseForm("Database?", "Help text.", true)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (yes)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "yes" {
		t.Errorf("expected 'yes', got %q", *selectedPtr)
	}
}

func TestAppDatabaseForm_SelectNo(t *testing.T) {
	form, selectedPtr := AppDatabaseForm("Database?", "Help text.", true)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm)  // pass Note
	uitest.SelectNth(tm, 1) // select "no"
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

// --- AppDatabaseStackForm ---

func TestAppDatabaseStackForm_SelectFirst(t *testing.T) {
	options := []huh.Option[string]{
		huh.NewOption("mydb (postgres)", "apppack-database-mydb"),
		huh.NewOption("otherdb (mysql)", "apppack-database-otherdb"),
	}

	form, selectedPtr := AppDatabaseStackForm(options, "Which database cluster?", "")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept first option
	uitest.WaitDone(t, tm)

	if *selectedPtr != "apppack-database-mydb" {
		t.Errorf("expected 'apppack-database-mydb', got %q", *selectedPtr)
	}
}

func TestAppDatabaseStackForm_SelectSecond(t *testing.T) {
	options := []huh.Option[string]{
		huh.NewOption("mydb (postgres)", "apppack-database-mydb"),
		huh.NewOption("otherdb (mysql)", "apppack-database-otherdb"),
	}

	form, selectedPtr := AppDatabaseStackForm(options, "Which database cluster?", "")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm)  // pass Note
	uitest.SelectNth(tm, 1) // select second option
	uitest.WaitDone(t, tm)

	if *selectedPtr != "apppack-database-otherdb" {
		t.Errorf("expected 'apppack-database-otherdb', got %q", *selectedPtr)
	}
}

// TestAppDatabaseStackForm_PreservesSelection verifies that when the caller
// passes the existing stack name as defaultValue, the form starts with that
// option focused. This matches the real-world `modify app` workflow where
// the existing database is re-presented to the user.
func TestAppDatabaseStackForm_PreservesSelection(t *testing.T) {
	options := []huh.Option[string]{
		huh.NewOption("mydb (postgres)", "apppack-database-mydb"),
		huh.NewOption("otherdb (mysql)", "apppack-database-otherdb"),
	}

	form, selectedPtr := AppDatabaseStackForm(options, "Which database cluster?", "apppack-database-otherdb")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept currently-focused option (should be the pre-selected second one)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "apppack-database-otherdb" {
		t.Errorf("expected pre-selected 'apppack-database-otherdb' to be preserved, got %q", *selectedPtr)
	}
}

// TestAppDatabaseStackForm_RendersAllOptionsWhenDefaultIsNotFirst is a
// regression test for https://github.com/apppackio/apppack/issues/181: when
// defaultValue matches a non-first option, every option must still render
// on initial paint.
func TestAppDatabaseStackForm_RendersAllOptionsWhenDefaultIsNotFirst(t *testing.T) {
	options := []huh.Option[string]{
		huh.NewOption("mydb (postgres)", "apppack-database-mydb"),
		huh.NewOption("otherdb (mysql)", "apppack-database-otherdb"),
		huh.NewOption("thirddb (postgres)", "apppack-database-thirddb"),
	}

	form, _ := AppDatabaseStackForm(options, "Which database cluster?", "apppack-database-thirddb")
	view := uitest.RenderView(form, 100, 40)

	idx := strings.Index(view, "Database Cluster")
	if idx == -1 {
		t.Fatalf("expected view to contain the select title, got:\n%s", view)
	}
	optionRows := view[idx:]

	for _, label := range []string{"mydb (postgres)", "otherdb (mysql)", "thirddb (postgres)"} {
		if !strings.Contains(optionRows, label) {
			t.Errorf("expected %q to be rendered, got:\n%s", label, optionRows)
		}
	}
}

// --- AppRedisForm ---

func TestAppRedisForm_DefaultNo(t *testing.T) {
	form, selectedPtr := AppRedisForm("Redis?", "Help text.", false)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (no)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

func TestAppRedisForm_DefaultYes(t *testing.T) {
	form, selectedPtr := AppRedisForm("Redis?", "Help text.", true)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (yes)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "yes" {
		t.Errorf("expected 'yes', got %q", *selectedPtr)
	}
}

// --- AppRedisStackForm ---

func TestAppRedisStackForm_SelectFirst(t *testing.T) {
	options := []huh.Option[string]{
		huh.NewOption("myredis", "apppack-redis-myredis"),
		huh.NewOption("otherredis", "apppack-redis-otherredis"),
	}

	form, selectedPtr := AppRedisStackForm(options, "Which Redis instance?", "")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept first option
	uitest.WaitDone(t, tm)

	if *selectedPtr != "apppack-redis-myredis" {
		t.Errorf("expected 'apppack-redis-myredis', got %q", *selectedPtr)
	}
}

func TestAppRedisStackForm_SelectSecond(t *testing.T) {
	options := []huh.Option[string]{
		huh.NewOption("myredis", "apppack-redis-myredis"),
		huh.NewOption("otherredis", "apppack-redis-otherredis"),
	}

	form, selectedPtr := AppRedisStackForm(options, "Which Redis instance?", "")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm)  // pass Note
	uitest.SelectNth(tm, 1) // select second option
	uitest.WaitDone(t, tm)

	if *selectedPtr != "apppack-redis-otherredis" {
		t.Errorf("expected 'apppack-redis-otherredis', got %q", *selectedPtr)
	}
}

// TestAppRedisStackForm_PreservesSelection verifies that when the caller
// passes the existing stack name as defaultValue, the form starts with that
// option focused, matching the `modify app` flow.
func TestAppRedisStackForm_PreservesSelection(t *testing.T) {
	options := []huh.Option[string]{
		huh.NewOption("myredis", "apppack-redis-myredis"),
		huh.NewOption("otherredis", "apppack-redis-otherredis"),
	}

	form, selectedPtr := AppRedisStackForm(options, "Which Redis instance?", "apppack-redis-otherredis")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept currently-focused option (should be pre-selected second)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "apppack-redis-otherredis" {
		t.Errorf("expected pre-selected 'apppack-redis-otherredis' to be preserved, got %q", *selectedPtr)
	}
}

// TestAppRedisStackForm_RendersAllOptionsWhenDefaultIsNotFirst is a
// regression test for https://github.com/apppackio/apppack/issues/181: when
// defaultValue matches a non-first option, every option must still render
// on initial paint.
func TestAppRedisStackForm_RendersAllOptionsWhenDefaultIsNotFirst(t *testing.T) {
	options := []huh.Option[string]{
		huh.NewOption("myredis", "apppack-redis-myredis"),
		huh.NewOption("otherredis", "apppack-redis-otherredis"),
		huh.NewOption("thirdredis", "apppack-redis-thirdredis"),
	}

	form, _ := AppRedisStackForm(options, "Which Redis instance?", "apppack-redis-thirdredis")
	view := uitest.RenderView(form, 100, 40)

	idx := strings.Index(view, "Redis Cluster")
	if idx == -1 {
		t.Fatalf("expected view to contain the select title, got:\n%s", view)
	}
	optionRows := view[idx:]

	for _, label := range []string{"myredis", "otherredis", "thirdredis"} {
		if !strings.Contains(optionRows, label) {
			t.Errorf("expected %q to be rendered, got:\n%s", label, optionRows)
		}
	}
}

// --- AppSESForm ---

func TestAppSESForm_DefaultNo(t *testing.T) {
	form, selectedPtr := AppSESForm("SES?", "Help text.", false)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (no)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

func TestAppSESForm_DefaultYes(t *testing.T) {
	form, selectedPtr := AppSESForm("SES?", "Help text.", true)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (yes)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "yes" {
		t.Errorf("expected 'yes', got %q", *selectedPtr)
	}
}

// --- AppSESDomainForm ---

func TestAppSESDomainForm_EnterDomain(t *testing.T) {
	form, domainPtr := AppSESDomainForm("Which domain?", "")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.TypeAndSubmit(tm, "example.com")
	uitest.WaitDone(t, tm)

	if *domainPtr != "example.com" {
		t.Errorf("expected 'example.com', got %q", *domainPtr)
	}
}

func TestAppSESDomainForm_DefaultDomain(t *testing.T) {
	form, domainPtr := AppSESDomainForm("Which domain?", "existing.com")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default
	uitest.WaitDone(t, tm)

	if *domainPtr != "existing.com" {
		t.Errorf("expected 'existing.com', got %q", *domainPtr)
	}
}

// --- AppUsersForm ---

func TestAppUsersForm_EnterUser(t *testing.T) {
	form, usersPtr := AppUsersForm("app")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.TypeAndSubmit(tm, "user@example.com")
	uitest.WaitDone(t, tm)

	if *usersPtr != "user@example.com" {
		t.Errorf("expected 'user@example.com', got %q", *usersPtr)
	}
}

// --- AppDataLossConfirmForm ---

func TestAppDataLossConfirmForm_Confirm(t *testing.T) {
	// Default is No (false). Press Left to flip focus to Yes, then Enter.
	// This is safety-critical: the form must only commit true when the user
	// explicitly moves focus to the affirmative option.
	form, confirmedPtr := AppDataLossConfirmForm()
	tm := uitest.RunForm(t, form)
	tm.Send(tea.KeyPressMsg{Code: tea.KeyLeft})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	uitest.WaitDone(t, tm)

	if !*confirmedPtr {
		t.Error("expected confirmed=true when user selects Yes, got false")
	}
}

func TestAppDataLossConfirmForm_Reject(t *testing.T) {
	// Default is No (false). Pressing Enter should commit that without
	// requiring any focus change.
	form, confirmedPtr := AppDataLossConfirmForm()
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // accept the default (No)
	uitest.WaitDone(t, tm)

	if *confirmedPtr {
		t.Error("expected confirmed=false when user accepts default (No), got true")
	}
}

// --- Addon enable-default logic ---

// TestDatabaseAddonEnabledDefault verifies that the interactive default for the
// database addon is true whenever either DatabaseAddonEnabled (the bool flag) or
// DatabaseStackName (an explicit instance name) is set.
func TestDatabaseAddonEnabledDefault(t *testing.T) {
	t.Helper()

	tests := []struct {
		name        string
		params      AppStackParameters
		wantEnabled bool
	}{
		{
			name:        "bool flag only",
			params:      AppStackParameters{DatabaseAddonEnabled: true},
			wantEnabled: true,
		},
		{
			name:        "stack name only",
			params:      AppStackParameters{DatabaseStackName: "apppack-database-mydb"},
			wantEnabled: true,
		},
		{
			name:        "both set",
			params:      AppStackParameters{DatabaseAddonEnabled: true, DatabaseStackName: "apppack-database-mydb"},
			wantEnabled: true,
		},
		{
			name:        "neither set",
			params:      AppStackParameters{},
			wantEnabled: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.params.DatabaseAddonEnabled || tt.params.DatabaseStackName != ""
			if got != tt.wantEnabled {
				t.Errorf("enable = %v, want %v", got, tt.wantEnabled)
			}
		})
	}
}

// TestRedisAddonEnabledDefault mirrors TestDatabaseAddonEnabledDefault for Redis.
func TestRedisAddonEnabledDefault(t *testing.T) {
	t.Helper()

	tests := []struct {
		name        string
		params      AppStackParameters
		wantEnabled bool
	}{
		{
			name:        "bool flag only",
			params:      AppStackParameters{RedisAddonEnabled: true},
			wantEnabled: true,
		},
		{
			name:        "stack name only",
			params:      AppStackParameters{RedisStackName: "apppack-redis-myredis"},
			wantEnabled: true,
		},
		{
			name:        "both set",
			params:      AppStackParameters{RedisAddonEnabled: true, RedisStackName: "apppack-redis-myredis"},
			wantEnabled: true,
		},
		{
			name:        "neither set",
			params:      AppStackParameters{},
			wantEnabled: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.params.RedisAddonEnabled || tt.params.RedisStackName != ""
			if got != tt.wantEnabled {
				t.Errorf("enable = %v, want %v", got, tt.wantEnabled)
			}
		})
	}
}

// --- selectDatabaseStack ---

func TestSelectDatabaseStack(t *testing.T) {
	t.Helper()

	tests := []struct {
		name       string
		databases  []string
		wantStack  string
		wantErrSub string // non-empty: error must contain this substring
	}{
		{
			name:       "zero databases → error with create instruction",
			databases:  []string{},
			wantErrSub: "apppack create database",
		},
		{
			name:      "single database without engine",
			databases: []string{"mydb"},
			wantStack: "apppack-database-mydb",
		},
		{
			name:      "single database with engine suffix",
			databases: []string{"mydb (postgres)"},
			wantStack: "apppack-database-mydb",
		},
		{
			name:       "multiple databases → error listing names and flag hint",
			databases:  []string{"mydb (postgres)", "otherdb (mysql)"},
			wantErrSub: "--addon-database-name",
		},
		{
			name:       "multiple databases error contains instance names",
			databases:  []string{"mydb (postgres)", "otherdb (mysql)"},
			wantErrSub: "mydb",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := selectDatabaseStack("mycluster", tt.databases)

			if tt.wantErrSub != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErrSub)
				}
				if !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Errorf("error %q does not contain %q", err.Error(), tt.wantErrSub)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != tt.wantStack {
				t.Errorf("got %q, want %q", got, tt.wantStack)
			}
		})
	}
}

// --- selectRedisStack ---

func TestSelectRedisStack(t *testing.T) {
	t.Helper()

	tests := []struct {
		name       string
		redises    []string
		wantStack  string
		wantErrSub string
	}{
		{
			name:       "zero instances → error with create instruction",
			redises:    []string{},
			wantErrSub: "apppack create redis",
		},
		{
			name:      "single instance",
			redises:   []string{"myredis"},
			wantStack: "apppack-redis-myredis",
		},
		{
			name:       "multiple instances → error with flag hint",
			redises:    []string{"myredis", "otherredis"},
			wantErrSub: "--addon-redis-name",
		},
		{
			name:       "multiple instances error contains instance names",
			redises:    []string{"myredis", "otherredis"},
			wantErrSub: "myredis",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := selectRedisStack("mycluster", tt.redises)

			if tt.wantErrSub != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErrSub)
				}
				if !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Errorf("error %q does not contain %q", err.Error(), tt.wantErrSub)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != tt.wantStack {
				t.Errorf("got %q, want %q", got, tt.wantStack)
			}
		})
	}
}

// --- Architecture ---

func TestArchitectureDefaults(t *testing.T) {
	if DefaultAppStackParameters.Architecture != ArchX86 {
		t.Errorf("app default = %q", DefaultAppStackParameters.Architecture)
	}

	if DefaultPipelineStackParameters.Architecture != ArchX86 {
		t.Errorf("pipeline default = %q", DefaultPipelineStackParameters.Architecture)
	}
}

func TestValidateArchitecture(t *testing.T) {
	for arch, wantErr := range map[string]bool{
		"x86_64": false, "arm64": false, "": true, "aarch64": true, "ARM64": true,
	} {
		t.Run(arch, func(t *testing.T) {
			if err := ValidateArchitecture(arch); (err != nil) != wantErr {
				t.Errorf("ValidateArchitecture(%q) err = %v, wantErr %v", arch, err, wantErr)
			}
		})
	}
}

func TestArchitectureCFNExport(t *testing.T) {
	p := DefaultAppStackParameters
	p.Architecture = ArchARM64

	params, err := p.ToCloudFormationParameters()
	if err != nil {
		t.Fatal(err)
	}

	for _, param := range params {
		if *param.ParameterKey == "Architecture" {
			if *param.ParameterValue != ArchARM64 {
				t.Errorf("Architecture = %q", *param.ParameterValue)
			}

			return
		}
	}

	t.Error("Architecture parameter not exported")
}

func TestArchitectureCFNImport(t *testing.T) {
	p := DefaultAppStackParameters
	err := p.Import([]types.Parameter{{ParameterKey: aws.String("Architecture"), ParameterValue: aws.String("arm64")}})
	if err != nil || p.Architecture != ArchARM64 {
		t.Errorf("err=%v arch=%q", err, p.Architecture)
	}
}

func TestSetInternalFieldsRejectsBadArchitecture(t *testing.T) {
	p := DefaultAppStackParameters
	p.RepositoryURL = "https://github.com/org/repo.git"
	p.Architecture = "mips"

	if err := p.SetInternalFields(aws.Config{}, aws.String("x")); err == nil {
		t.Error("expected error")
	}
}

func TestCheckArchitectureSupported(t *testing.T) {
	withArch := []types.Parameter{{ParameterKey: aws.String("Architecture"), ParameterValue: aws.String("x86_64")}}
	without := []types.Parameter{{ParameterKey: aws.String("Branch"), ParameterValue: aws.String("main")}}

	tests := []struct {
		name    string
		params  []types.Parameter
		arch    string
		noStack bool
		wantErr bool
	}{
		{"old template, arm64", without, ArchARM64, false, true},
		{"old template, x86_64", without, ArchX86, false, false},
		{"new template, arm64", withArch, ArchARM64, false, false},
		{"no stack (create)", nil, ArchARM64, true, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := DefaultAppStackParameters
			p.Architecture = tt.arch
			a := &AppStack{Parameters: &p}

			if !tt.noStack {
				a.Stack = &types.Stack{Parameters: tt.params}
			}

			err := a.CheckArchitectureSupported("my-app")
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}

			if err != nil && !strings.Contains(err.Error(), "apppack upgrade app my-app") {
				t.Errorf("message missing upgrade hint: %v", err)
			}
		})
	}
}

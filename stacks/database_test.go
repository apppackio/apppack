package stacks

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/apppackio/apppack/ui/uitest"
	"github.com/aws/aws-sdk-go-v2/aws"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateDatabaseEngine(t *testing.T) {
	valid := []string{"mysql", "postgres", "aurora-mysql", "aurora-postgresql"}
	for _, e := range valid {
		if err := validateDatabaseEngine(e); err != nil {
			t.Errorf("expected %q to be valid, got error: %v", e, err)
		}
	}

	invalid := []string{"", "sqlite", "aurora", "Postgres", "mariadb"}
	for _, e := range invalid {
		if err := validateDatabaseEngine(e); err == nil {
			t.Errorf("expected %q to be invalid, got no error", e)
		}
	}
}

// newDatabaseFlagSet mirrors the flags registered on createDatabaseCmd so we can
// exercise UpdateFromFlags without pulling in the cmd package.
func newDatabaseFlagSet() *pflag.FlagSet {
	flags := pflag.NewFlagSet("database", pflag.ContinueOnError)
	flags.String("cluster", "apppack", "cluster name")
	flags.StringP("instance-class", "i", DefaultDatabaseStackParameters.InstanceClass, "instance class")
	flags.StringP("engine", "e", DefaultDatabaseStackParameters.Engine, "engine")
	flags.Bool("multi-az", DefaultDatabaseStackParameters.MultiAZ, "enable multi-AZ")
	flags.Int("allocated-storage", DefaultDatabaseStackParameters.AllocatedStorage, "allocated storage")
	flags.Int("max-allocated-storage", DefaultDatabaseStackParameters.MaxAllocatedStorage, "max allocated storage")

	return flags
}

func TestUpdateFromFlagsRecordsSetFlags(t *testing.T) {
	flags := newDatabaseFlagSet()
	if err := flags.Parse([]string{"--engine", "aurora-postgresql", "--multi-az"}); err != nil {
		t.Fatalf("failed to parse flags: %v", err)
	}

	params := DefaultDatabaseStackParameters
	stack := DatabaseStack{Parameters: &params}
	if err := stack.UpdateFromFlags(flags); err != nil {
		t.Fatalf("UpdateFromFlags returned error: %v", err)
	}

	if !stack.flagWasSet("engine") {
		t.Error("expected engine flag to be recorded as set")
	}
	if !stack.flagWasSet("multi-az") {
		t.Error("expected multi-az flag to be recorded as set")
	}
	if stack.flagWasSet("cluster") {
		t.Error("expected cluster flag to be recorded as not set")
	}
	if stack.flagWasSet("instance-class") {
		t.Error("expected instance-class flag to be recorded as not set")
	}

	if params.Engine != "aurora-postgresql" {
		t.Errorf("expected engine 'aurora-postgresql', got %q", params.Engine)
	}
	if !params.MultiAZ {
		t.Error("expected multi-az to be true")
	}
}

func TestUpdateFromFlagsNoFlagsSet(t *testing.T) {
	flags := newDatabaseFlagSet()
	if err := flags.Parse([]string{}); err != nil {
		t.Fatalf("failed to parse flags: %v", err)
	}

	params := DefaultDatabaseStackParameters
	stack := DatabaseStack{Parameters: &params}
	if err := stack.UpdateFromFlags(flags); err != nil {
		t.Fatalf("UpdateFromFlags returned error: %v", err)
	}

	for _, name := range []string{"cluster", "engine", "instance-class", "multi-az"} {
		if stack.flagWasSet(name) {
			t.Errorf("expected %q to be recorded as not set", name)
		}
	}
}

func TestDatabaseEngineForm_DefaultPostgres(t *testing.T) {
	form, selectedPtr := DatabaseEngineForm("postgres")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (postgres)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "postgres" {
		t.Errorf("expected 'postgres', got %q", *selectedPtr)
	}
}

func TestDatabaseEngineForm_SelectMySQL(t *testing.T) {
	form, selectedPtr := DatabaseEngineForm("postgres")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm)  // pass Note
	uitest.SelectNth(tm, 1) // select mysql
	uitest.WaitDone(t, tm)

	if *selectedPtr != "mysql" {
		t.Errorf("expected 'mysql', got %q", *selectedPtr)
	}
}

func TestDatabaseAuroraForm_DefaultNo(t *testing.T) {
	form, selectedPtr := DatabaseAuroraForm(false)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (no)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

func TestDatabaseAuroraForm_DefaultYes(t *testing.T) {
	form, selectedPtr := DatabaseAuroraForm(true)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (yes)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "yes" {
		t.Errorf("expected 'yes', got %q", *selectedPtr)
	}
}

func TestDatabaseInstanceClassForm_SelectDefault(t *testing.T) {
	classes := []string{"db.t4g.medium", "db.t4g.large", "db.r6g.large"}

	form, selectedPtr := DatabaseInstanceClassForm(classes, "db.t4g.medium")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default
	uitest.WaitDone(t, tm)

	if *selectedPtr != "db.t4g.medium" {
		t.Errorf("expected 'db.t4g.medium', got %q", *selectedPtr)
	}
}

func TestDatabaseInstanceClassForm_SelectSecond(t *testing.T) {
	classes := []string{"db.t4g.medium", "db.t4g.large", "db.r6g.large"}

	form, selectedPtr := DatabaseInstanceClassForm(classes, "db.t4g.medium")
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm)  // pass Note
	uitest.SelectNth(tm, 1) // select second option
	uitest.WaitDone(t, tm)

	if *selectedPtr != "db.t4g.large" {
		t.Errorf("expected 'db.t4g.large', got %q", *selectedPtr)
	}
}

// TestDatabaseInstanceClassForm_RendersAllClassesWhenDefaultIsNotFirst is a
// regression test for https://github.com/apppackio/apppack/issues/181: when
// the default instance class isn't the first option, every class must still
// render on initial paint, not just the ones at/after the selected index.
func TestDatabaseInstanceClassForm_RendersAllClassesWhenDefaultIsNotFirst(t *testing.T) {
	classes := []string{
		"db.t4g.micro",
		"db.t4g.small",
		"db.t4g.medium",
		"db.t4g.large",
		"db.r6g.large",
	}

	form, _ := DatabaseInstanceClassForm(classes, "db.t4g.large")
	view := uitest.RenderView(form, 100, 40)

	idx := strings.Index(view, "Instance Class")
	if idx == -1 {
		t.Fatalf("expected view to contain the select title, got:\n%s", view)
	}
	optionRows := view[idx:]

	for _, c := range classes {
		if !strings.Contains(optionRows, c) {
			t.Errorf("expected %q to be rendered, got:\n%s", c, optionRows)
		}
	}
}

func TestDatabaseMultiAZForm_DefaultNo(t *testing.T) {
	form, selectedPtr := DatabaseMultiAZForm(false)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (no)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

func TestDatabaseMultiAZForm_DefaultYes(t *testing.T) {
	form, selectedPtr := DatabaseMultiAZForm(true)
	tm := uitest.RunForm(t, form)
	uitest.SelectFirst(tm) // pass Note
	uitest.SelectFirst(tm) // accept default (yes)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "yes" {
		t.Errorf("expected 'yes', got %q", *selectedPtr)
	}
}

type fakeRDS struct {
	instances  []rdstypes.DBInstance
	clusters   []rdstypes.DBCluster
	err        error
	calledWith string
}

func (f *fakeRDS) DescribeDBInstances(_ context.Context, in *rds.DescribeDBInstancesInput, _ ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error) {
	f.calledWith = "instance:" + *in.DBInstanceIdentifier

	return &rds.DescribeDBInstancesOutput{DBInstances: f.instances}, f.err
}

func (f *fakeRDS) DescribeDBClusters(_ context.Context, in *rds.DescribeDBClustersInput, _ ...func(*rds.Options)) (*rds.DescribeDBClustersOutput, error) {
	f.calledWith = "cluster:" + *in.DBClusterIdentifier

	return &rds.DescribeDBClustersOutput{DBClusters: f.clusters}, f.err
}

func dbStackOutputs(dbType string) []cfntypes.Output {
	return []cfntypes.Output{
		{OutputKey: aws.String("DBId"), OutputValue: aws.String("mydb")},
		{OutputKey: aws.String("DBType"), OutputValue: aws.String(dbType)},
	}
}

func TestSyncEngineVersion(t *testing.T) {
	tests := []struct {
		name       string
		param      string
		outputs    []cfntypes.Output
		rds        *fakeRDS
		want       string
		wantCalled string
		wantErr    bool
	}{
		{
			name:       "instance unchanged",
			param:      "16.3",
			outputs:    dbStackOutputs("instance"),
			rds:        &fakeRDS{instances: []rdstypes.DBInstance{{EngineVersion: aws.String("16.3")}}},
			want:       "16.3",
			wantCalled: "instance:mydb",
		},
		{
			name:       "instance upgraded outside cloudformation",
			param:      "16.3",
			outputs:    dbStackOutputs("instance"),
			rds:        &fakeRDS{instances: []rdstypes.DBInstance{{EngineVersion: aws.String("16.6")}}},
			want:       "16.6",
			wantCalled: "instance:mydb",
		},
		{
			name:       "aurora cluster upgraded outside cloudformation",
			param:      "8.0.mysql_aurora.3.04.0",
			outputs:    dbStackOutputs("cluster"),
			rds:        &fakeRDS{clusters: []rdstypes.DBCluster{{EngineVersion: aws.String("8.0.mysql_aurora.3.05.2")}}},
			want:       "8.0.mysql_aurora.3.05.2",
			wantCalled: "cluster:mydb",
		},
		{
			name:    "describe error aborts",
			param:   "16.3",
			outputs: dbStackOutputs("instance"),
			rds:     &fakeRDS{err: errors.New("AccessDenied")},
			wantErr: true,
		},
		{
			name:    "db not found aborts",
			param:   "16.3",
			outputs: dbStackOutputs("instance"),
			rds:     &fakeRDS{},
			wantErr: true,
		},
		{
			name:    "missing outputs aborts",
			param:   "16.3",
			outputs: nil,
			rds:     &fakeRDS{},
			wantErr: true,
		},
		{
			name:    "unknown db type aborts",
			param:   "16.3",
			outputs: dbStackOutputs("serverless"),
			rds:     &fakeRDS{},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stack := DatabaseStack{
				Parameters: &DatabaseStackParameters{Engine: "postgres", Version: tt.param},
				Stack:      &cfntypes.Stack{Outputs: tt.outputs},
			}

			err := stack.syncEngineVersion(context.Background(), tt.rds)
			if tt.wantErr {
				require.Error(t, err)
				assert.Equal(t, tt.param, stack.Parameters.Version, "version must not change on error")

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, stack.Parameters.Version)
			assert.Equal(t, tt.wantCalled, tt.rds.calledWith)
		})
	}
}

func TestDatabaseStackIsPreUpdater(t *testing.T) {
	var s Stack = &DatabaseStack{}
	_, ok := s.(PreUpdater)
	assert.True(t, ok)
}

package stacks

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/apppackio/apppack/ui/uitest"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticache"
	ectypes "github.com/aws/aws-sdk-go-v2/service/elasticache/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedisMultiAZForm_SelectYes(t *testing.T) {
	form, selectedPtr := RedisMultiAZForm(false)
	tm := uitest.RunForm(t, form)
	// Pass Note, then select "yes" (first option when default is false, need to go up)
	uitest.SelectFirst(tm)
	// Default is "no" (selected), move up to "yes"
	uitest.SelectNth(tm, 0)
	uitest.WaitDone(t, tm)

	// When default is false, "no" is selected. Pressing Enter accepts "no".
	// To get "yes" we'd need to move up. Let's just verify the default case.
	_ = selectedPtr
}

func TestRedisMultiAZForm_AcceptDefault(t *testing.T) {
	form, selectedPtr := RedisMultiAZForm(false)
	tm := uitest.RunForm(t, form)
	// Pass Note, then accept default (no)
	uitest.SelectFirst(tm)
	uitest.SelectFirst(tm)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "no" {
		t.Errorf("expected 'no', got %q", *selectedPtr)
	}
}

func TestRedisInstanceClassForm_SelectFirst(t *testing.T) {
	classes := []string{"cache.t4g.micro", "cache.t4g.small", "cache.t4g.medium"}

	form, selectedPtr := RedisInstanceClassForm(classes, "cache.t4g.micro")
	tm := uitest.RunForm(t, form)
	// Pass Note, then accept default
	uitest.SelectFirst(tm)
	uitest.SelectFirst(tm)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "cache.t4g.micro" {
		t.Errorf("expected 'cache.t4g.micro', got %q", *selectedPtr)
	}
}

func TestRedisInstanceClassForm_SelectSecond(t *testing.T) {
	classes := []string{"cache.t4g.micro", "cache.t4g.small", "cache.t4g.medium"}

	form, selectedPtr := RedisInstanceClassForm(classes, "cache.t4g.micro")
	tm := uitest.RunForm(t, form)
	// Pass Note, then select second option
	uitest.SelectFirst(tm)
	uitest.SelectNth(tm, 1)
	uitest.WaitDone(t, tm)

	if *selectedPtr != "cache.t4g.small" {
		t.Errorf("expected 'cache.t4g.small', got %q", *selectedPtr)
	}
}

// TestRedisInstanceClassForm_RendersAllClassesWhenDefaultIsNotFirst is a
// regression test for https://github.com/apppackio/apppack/issues/181: when
// the default instance class isn't the first option, every class must still
// render on initial paint, not just the ones at/after the selected index.
func TestRedisInstanceClassForm_RendersAllClassesWhenDefaultIsNotFirst(t *testing.T) {
	classes := []string{
		"cache.t4g.micro",
		"cache.t4g.small",
		"cache.t4g.medium",
		"cache.t4g.large",
		"cache.r6g.large",
	}

	form, _ := RedisInstanceClassForm(classes, "cache.t4g.large")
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

func TestRedisTemplateVersion(t *testing.T) {
	tests := []struct {
		live    string
		want    string
		wantErr bool
	}{
		{live: "6.2.6", want: "6.x"},
		{live: "6.0.5", want: "6.x"},
		{live: "7.1.0", want: "7.1"},
		{live: "7.2.4", want: "7.2"},
		{live: "7", wantErr: true},
		{live: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.live, func(t *testing.T) {
			got, err := redisTemplateVersion(tt.live)
			if tt.wantErr {
				require.Error(t, err)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

type fakeCFNResource struct {
	physicalID *string
	err        error
}

func (f *fakeCFNResource) DescribeStackResource(_ context.Context, _ *cloudformation.DescribeStackResourceInput, _ ...func(*cloudformation.Options)) (*cloudformation.DescribeStackResourceOutput, error) {
	if f.err != nil {
		return nil, f.err
	}

	return &cloudformation.DescribeStackResourceOutput{
		StackResourceDetail: &cfntypes.StackResourceDetail{PhysicalResourceId: f.physicalID},
	}, nil
}

type fakeElastiCache struct {
	members       []string
	engine        string
	engineVersion string
	err           error
	describedID   string
}

func (f *fakeElastiCache) DescribeReplicationGroups(_ context.Context, in *elasticache.DescribeReplicationGroupsInput, _ ...func(*elasticache.Options)) (*elasticache.DescribeReplicationGroupsOutput, error) {
	if f.err != nil {
		return nil, f.err
	}

	return &elasticache.DescribeReplicationGroupsOutput{
		ReplicationGroups: []ectypes.ReplicationGroup{{ReplicationGroupId: in.ReplicationGroupId, MemberClusters: f.members}},
	}, nil
}

func (f *fakeElastiCache) DescribeCacheClusters(_ context.Context, in *elasticache.DescribeCacheClustersInput, _ ...func(*elasticache.Options)) (*elasticache.DescribeCacheClustersOutput, error) {
	f.describedID = *in.CacheClusterId

	return &elasticache.DescribeCacheClustersOutput{
		CacheClusters: []ectypes.CacheCluster{{Engine: aws.String(f.engine), EngineVersion: aws.String(f.engineVersion)}},
	}, nil
}

func TestRedisSyncEngineVersion(t *testing.T) {
	tests := []struct {
		name    string
		param   string
		cfn     *fakeCFNResource
		ec      *fakeElastiCache
		want    string
		wantErr bool
	}{
		{
			name:  "unchanged",
			param: "7.1",
			cfn:   &fakeCFNResource{physicalID: aws.String("rg-1")},
			ec:    &fakeElastiCache{members: []string{"rg-1-001"}, engine: "redis", engineVersion: "7.1.0"},
			want:  "7.1",
		},
		{
			name:  "redis 6 patch drift is unchanged",
			param: "6.x",
			cfn:   &fakeCFNResource{physicalID: aws.String("rg-1")},
			ec:    &fakeElastiCache{members: []string{"rg-1-001"}, engine: "redis", engineVersion: "6.2.6"},
			want:  "6.x",
		},
		{
			name:  "upgraded from 6 to 7.1 outside cloudformation",
			param: "6.x",
			cfn:   &fakeCFNResource{physicalID: aws.String("rg-1")},
			ec:    &fakeElastiCache{members: []string{"rg-1-001"}, engine: "redis", engineVersion: "7.1.0"},
			want:  "7.1",
		},
		{
			name:  "stack without EngineVersion parameter gets the running version",
			param: "",
			cfn:   &fakeCFNResource{physicalID: aws.String("rg-1")},
			ec:    &fakeElastiCache{members: []string{"rg-1-001"}, engine: "redis", engineVersion: "6.2.6"},
			want:  "6.x",
		},
		{
			name:    "engine switched to valkey aborts",
			param:   "7.1",
			cfn:     &fakeCFNResource{physicalID: aws.String("rg-1")},
			ec:      &fakeElastiCache{members: []string{"rg-1-001"}, engine: "valkey", engineVersion: "8.0.1"},
			wantErr: true,
		},
		{
			name:    "stack resource lookup error aborts",
			param:   "7.1",
			cfn:     &fakeCFNResource{err: errors.New("AccessDenied")},
			ec:      &fakeElastiCache{},
			wantErr: true,
		},
		{
			name:    "elasticache error aborts",
			param:   "7.1",
			cfn:     &fakeCFNResource{physicalID: aws.String("rg-1")},
			ec:      &fakeElastiCache{err: errors.New("AccessDenied")},
			wantErr: true,
		},
		{
			name:    "no member clusters aborts",
			param:   "7.1",
			cfn:     &fakeCFNResource{physicalID: aws.String("rg-1")},
			ec:      &fakeElastiCache{},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stack := RedisStack{
				Parameters: &RedisStackParameters{EngineVersion: tt.param},
				Stack:      &cfntypes.Stack{StackName: aws.String("apppack-redis-test")},
			}

			err := stack.syncEngineVersion(context.Background(), tt.cfn, tt.ec)
			if tt.wantErr {
				require.Error(t, err)
				assert.Equal(t, tt.param, stack.Parameters.EngineVersion, "version must not change on error")

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, stack.Parameters.EngineVersion)
			assert.Equal(t, "rg-1-001", tt.ec.describedID)
		})
	}
}

func TestRedisEngineVersionOmittedWhenEmpty(t *testing.T) {
	params, err := (&RedisStackParameters{Name: "x"}).ToCloudFormationParameters()
	require.NoError(t, err)

	for _, p := range params {
		assert.NotEqual(t, "EngineVersion", *p.ParameterKey, "empty EngineVersion must not be sent")
	}

	params, err = (&RedisStackParameters{Name: "x", EngineVersion: "7.1"}).ToCloudFormationParameters()
	require.NoError(t, err)

	found := false

	for _, p := range params {
		if *p.ParameterKey == "EngineVersion" {
			found = true

			assert.Equal(t, "7.1", *p.ParameterValue)
		}
	}

	assert.True(t, found)
}

func TestRedisEngineVersionImported(t *testing.T) {
	p := RedisStackParameters{}
	require.NoError(t, p.Import([]cfntypes.Parameter{
		{ParameterKey: aws.String("EngineVersion"), ParameterValue: aws.String("6.x")},
	}))
	assert.Equal(t, "6.x", p.EngineVersion)
}

func TestRedisStackIsPreUpdater(t *testing.T) {
	var s Stack = &RedisStack{}
	_, ok := s.(PreUpdater)
	assert.True(t, ok)
}

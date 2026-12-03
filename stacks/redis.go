package stacks

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/huh/v2"
	"github.com/apppackio/apppack/bridge"
	"github.com/apppackio/apppack/ui"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticache"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/sirupsen/logrus"
	"github.com/spf13/pflag"
)

var previousElasticacheGenerations = []string{
	"cache.t3",
	"cache.r5.",
	"cache.m5.",
}

func isPreviousElasticacheGeneration(instanceClass *string) bool {
	for _, p := range previousElasticacheGenerations {
		if strings.HasPrefix(*instanceClass, p) {
			return true
		}
	}

	return false
}

type RedisStackParameters struct {
	Name               string
	ClusterStackName   string `flag:"cluster;fmtString:apppack-cluster-%s"`
	InstanceClass      string `flag:"instance-class"`
	MultiAZ            bool   `cfnbool:"yesno"                             flag:"multi-az"`
	AuthTokenParameter string
	// EngineVersion is never set by the user. It is only populated from the
	// existing stack and reconciled with the running cluster before updates.
	EngineVersion string `cfnomitempty:"true"`
}

func (p *RedisStackParameters) Import(parameters []types.Parameter) error {
	return CloudformationParametersToStruct(p, parameters)
}

func (p *RedisStackParameters) ToCloudFormationParameters() ([]types.Parameter, error) {
	return StructToCloudformationParameters(p)
}

var DefaultRedisStackParameters = RedisStackParameters{
	InstanceClass: "cache.t4g.micro",
	MultiAZ:       false,
}

func listElasticacheInstanceClasses(cfg aws.Config) ([]string, error) {
	elasticacheSvc := elasticache.NewFromConfig(cfg)

	out, err := elasticacheSvc.DescribeReservedCacheNodesOfferings(context.Background(), &elasticache.DescribeReservedCacheNodesOfferingsInput{
		OfferingType:       aws.String("No Upfront"),
		Duration:           aws.String("1"),
		ProductDescription: aws.String("redis"),
	})
	if err != nil {
		return nil, err
	}

	var instanceClasses []string

	for _, opt := range out.ReservedCacheNodesOfferings {
		if !isPreviousElasticacheGeneration(opt.CacheNodeType) {
			instanceClasses = append(instanceClasses, *opt.CacheNodeType)
		}
	}

	instanceClasses = dedupe(instanceClasses)
	bridge.SortInstanceClasses(instanceClasses)

	return instanceClasses, nil
}

// SetInternalFields updates fields that aren't exposed to the user
func (p *RedisStackParameters) SetInternalFields(cfg aws.Config, name *string) error {
	if p.AuthTokenParameter == "" {
		authToken := fmt.Sprintf(redisAuthTokenParameterTmpl, *name)
		p.AuthTokenParameter = authToken

		password, err := GeneratePassword()
		if err != nil {
			return err
		}

		ssmSvc := ssm.NewFromConfig(cfg)
		_, err = ssmSvc.PutParameter(context.Background(), &ssm.PutParameterInput{
			Name:  &authToken,
			Value: &password,
			Type:  ssmtypes.ParameterTypeSecureString,
		})

		return err
	}

	if p.Name == "" {
		p.Name = *name
	}

	return nil
}

type RedisStack struct {
	Stack      *types.Stack
	Parameters *RedisStackParameters
}

func (a *RedisStack) GetParameters() Parameters {
	return a.Parameters
}

func (a *RedisStack) GetStack() *types.Stack {
	return a.Stack
}

func (a *RedisStack) SetStack(stack *types.Stack) {
	a.Stack = stack
}

func (*RedisStack) PostCreate(_ aws.Config) error {
	return nil
}

func (*RedisStack) PreDelete(_ aws.Config) error {
	return nil
}

func (a *RedisStack) PostDelete(cfg aws.Config, name *string) error {
	// PostDelete gets called during destroy even if the stack doesn't exist
	// to cleanup orphaned resources. In that scenario, the name is provided
	// otherwise it can be looked up from the Stack.
	if name == nil {
		name = aws.String("")

		_, err := fmt.Sscanf(*a.Stack.StackName, redisStackNameTmpl, name)
		if err != nil {
			return err
		}
	}

	parameterName := fmt.Sprintf(redisAuthTokenParameterTmpl, *name)
	logrus.WithFields(logrus.Fields{"name": parameterName}).Debug("deleting SSM parameter")

	ssmSvc := ssm.NewFromConfig(cfg)
	_, err := ssmSvc.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{
		Name: &parameterName,
	})

	return err
}

func (a *RedisStack) ClusterName() string {
	return strings.TrimPrefix(a.Parameters.ClusterStackName, fmt.Sprintf(clusterStackNameTmpl, ""))
}

func (a *RedisStack) UpdateFromFlags(flags *pflag.FlagSet) error {
	return ui.FlagsToStruct(a.Parameters, flags)
}

func (a *RedisStack) AskQuestions(cfg aws.Config) error {
	if a.Stack == nil {
		err := AskForCluster(
			cfg,
			"Which cluster should this Redis instance be installed in?",
			"A cluster represents an isolated network and its associated resources (Apps, Database, Redis, etc.).",
			&a.Parameters.ClusterStackName,
		)
		if err != nil {
			return err
		}
	}

	if a.Parameters.InstanceClass == "" {
		a.Parameters.InstanceClass = DefaultRedisStackParameters.InstanceClass
	}

	// Multi-AZ prompt
	multiAZForm, multiAZPtr := RedisMultiAZForm(a.Parameters.MultiAZ)
	if err := multiAZForm.Run(); err != nil {
		return err
	}
	a.Parameters.MultiAZ = ui.YesNoToBool(*multiAZPtr)

	// Fetch instance classes from AWS
	ui.StartSpinner()
	ui.Spinner.Suffix = " retrieving instance classes"

	instanceClasses, err := listElasticacheInstanceClasses(cfg)
	if err != nil {
		return err
	}

	ui.Spinner.Stop()
	ui.Spinner.Suffix = ""

	// Instance class prompt
	instanceClassForm, instanceClassPtr := RedisInstanceClassForm(instanceClasses, a.Parameters.InstanceClass)
	if err := instanceClassForm.Run(); err != nil {
		return err
	}
	a.Parameters.InstanceClass = *instanceClassPtr

	return nil
}

// RedisMultiAZForm builds the interactive form for selecting multi-AZ mode.
// Returns the form and a pointer to the selected "yes"/"no" value.
func RedisMultiAZForm(defaultMultiAZ bool) (*huh.Form, *string) {
	selected := ui.BooleanAsYesNo(defaultMultiAZ)

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewNote().
				Title("Should this Redis instance be setup in multiple availability zones?").
				Description("Multiple availability zones (AZs) provide more resilience in the case of an AZ outage,\nbut double the cost at AWS. For more info see\nhttps://docs.aws.amazon.com/AmazonElastiCache/latest/red-ug/AutoFailover.html."),
			huh.NewSelect[string]().
				Title("Multi AZ").
				Options(ui.YesNoOptions()...).
				Value(&selected),
		),
	)

	return form, &selected
}

// RedisInstanceClassForm builds the interactive form for selecting an instance class.
// Returns the form and a pointer to the selected instance class.
func RedisInstanceClassForm(instanceClasses []string, defaultClass string) (*huh.Form, *string) {
	selected := defaultClass

	options := make([]huh.Option[string], len(instanceClasses))
	for i, c := range instanceClasses {
		options[i] = huh.NewOption(c, c)
	}

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewNote().
				Title("What instance class should be used for this Redis instance?").
				Description("Enter the Redis instance class. For more info see https://aws.amazon.com/elasticache/pricing/."),
			huh.NewSelect[string]().
				Title("Instance Class").
				Options(options...).
				Value(&selected),
		),
	)

	return form, &selected
}

func (*RedisStack) StackName(name *string) *string {
	stackName := fmt.Sprintf(redisStackNameTmpl, *name)

	return &stackName
}

func (*RedisStack) StackType() string {
	return "redis"
}

func (a *RedisStack) Tags(name *string) []types.Tag {
	return []types.Tag{
		{Key: aws.String("apppack:redis"), Value: name},
		{Key: aws.String("apppack:cluster"), Value: aws.String(a.ClusterName())},
		{Key: aws.String("apppack"), Value: aws.String("true")},
	}
}

func (*RedisStack) Capabilities() []types.Capability {
	return []types.Capability{
		types.CapabilityCapabilityIam,
	}
}

func (*RedisStack) TemplateURL(release *string) *string {
	url := redisFormationURL
	if release != nil && *release != "" {
		url = strings.Replace(url, "/latest/", fmt.Sprintf("/%s/", *release), 1)
	}

	return &url
}

// PreUpdate syncs the EngineVersion parameter with the version the cluster is
// actually running, so an update never asks ElastiCache to downgrade a cluster
// that was upgraded outside of CloudFormation.
func (a *RedisStack) PreUpdate(cfg aws.Config) error {
	return a.syncEngineVersion(context.Background(), cloudformation.NewFromConfig(cfg), elasticache.NewFromConfig(cfg))
}

type cfnStackResourceDescriber interface {
	DescribeStackResource(ctx context.Context, params *cloudformation.DescribeStackResourceInput, optFns ...func(*cloudformation.Options)) (*cloudformation.DescribeStackResourceOutput, error)
}

type elasticacheDescriber interface {
	DescribeReplicationGroups(ctx context.Context, params *elasticache.DescribeReplicationGroupsInput, optFns ...func(*elasticache.Options)) (*elasticache.DescribeReplicationGroupsOutput, error)
	DescribeCacheClusters(ctx context.Context, params *elasticache.DescribeCacheClustersInput, optFns ...func(*elasticache.Options)) (*elasticache.DescribeCacheClustersOutput, error)
}

func (a *RedisStack) syncEngineVersion(ctx context.Context, cfnSvc cfnStackResourceDescriber, ecSvc elasticacheDescriber) error {
	engine, live, err := a.liveEngineVersion(ctx, cfnSvc, ecSvc)
	if err != nil {
		return fmt.Errorf("unable to verify the running Redis engine version, aborting so it is not downgraded: %w", err)
	}

	if engine != "redis" {
		return fmt.Errorf("the cluster's engine was changed to %s outside of AppPack; this stack can't be updated without reverting it", engine)
	}

	version, err := redisTemplateVersion(live)
	if err != nil {
		return err
	}

	// ElastiCache cannot downgrade an engine, so the running version is never
	// older than the one last deployed. A difference means it was upgraded
	// outside of CloudFormation. If the template doesn't allow the running
	// version, CloudFormation rejects the update before changing anything.
	if version != a.Parameters.EngineVersion {
		logrus.Infof("Redis is running %s; updating stack parameter from %q to %q", live, a.Parameters.EngineVersion, version)
		a.Parameters.EngineVersion = version
	}

	return nil
}

// redisTemplateVersion converts a running Redis version (e.g. 7.1.0 or 6.2.6)
// to the form the template's EngineVersion parameter uses: "6.x" for Redis 6,
// "major.minor" from Redis 7 on.
func redisTemplateVersion(live string) (string, error) {
	parts := strings.Split(live, ".")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("unrecognized Redis engine version %q", live)
	}

	if parts[0] == "6" {
		return "6.x", nil
	}

	return parts[0] + "." + parts[1], nil
}

func (a *RedisStack) liveEngineVersion(ctx context.Context, cfnSvc cfnStackResourceDescriber, ecSvc elasticacheDescriber) (engine, version string, err error) {
	if a.Stack == nil || a.Stack.StackName == nil {
		return "", "", errors.New("stack not loaded")
	}

	res, err := cfnSvc.DescribeStackResource(ctx, &cloudformation.DescribeStackResourceInput{
		StackName:         a.Stack.StackName,
		LogicalResourceId: aws.String("ReplicationGroup"),
	})
	if err != nil {
		return "", "", err
	}

	if res.StackResourceDetail == nil || res.StackResourceDetail.PhysicalResourceId == nil {
		return "", "", errors.New("stack has no ReplicationGroup resource")
	}

	groupID := res.StackResourceDetail.PhysicalResourceId

	groups, err := ecSvc.DescribeReplicationGroups(ctx, &elasticache.DescribeReplicationGroupsInput{ReplicationGroupId: groupID})
	if err != nil {
		return "", "", err
	}

	if len(groups.ReplicationGroups) != 1 || len(groups.ReplicationGroups[0].MemberClusters) == 0 {
		return "", "", fmt.Errorf("replication group %s has no member clusters", *groupID)
	}

	member := groups.ReplicationGroups[0].MemberClusters[0]

	clusters, err := ecSvc.DescribeCacheClusters(ctx, &elasticache.DescribeCacheClustersInput{CacheClusterId: &member})
	if err != nil {
		return "", "", err
	}

	if len(clusters.CacheClusters) != 1 {
		return "", "", fmt.Errorf("expected 1 cache cluster named %s, found %d", member, len(clusters.CacheClusters))
	}

	c := clusters.CacheClusters[0]
	if c.Engine == nil || c.EngineVersion == nil || *c.EngineVersion == "" {
		return "", "", fmt.Errorf("ElastiCache returned no engine version for %s", member)
	}

	return *c.Engine, *c.EngineVersion, nil
}

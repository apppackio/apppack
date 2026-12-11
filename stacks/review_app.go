package stacks

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/apppackio/apppack/bridge"
	"github.com/apppackio/apppack/ui"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/spf13/pflag"
)

// IsReviewAppName checks if a name follows the review app naming convention (pipeline:pr)
func IsReviewAppName(name string) bool {
	return strings.Contains(name, ":")
}

func splitReviewAppName(name *string) (string, string) {
	parts := strings.Split(*name, ":")

	return parts[0], parts[1]
}

type ReviewAppStackParameters struct {
	Name                     string
	PipelineStackName        string
	LoadBalancerRulePriority int

	PrivateS3BucketEnabled bool
	PublicS3BucketEnabled  bool
	SesDomain              bool
	DatabaseAddon          bool
	RedisAddon             bool
	SQSQueueEnabled        bool
	CustomTaskPolicy       bool

	// PreDestroyLambdaArn runs the review app's pre-destroy command before the
	// stack is deleted. Blank when the pipeline stack predates the hook.
	PreDestroyLambdaArn string
}

func (p *ReviewAppStackParameters) Import(parameters []types.Parameter) error {
	return CloudformationParametersToStruct(p, parameters)
}

func (p *ReviewAppStackParameters) ToCloudFormationParameters() ([]types.Parameter, error) {
	return StructToCloudformationParameters(p)
}

// SetParametersFromPipeline sets parameters for the review app based on output from the pipeline stack
func (p *ReviewAppStackParameters) SetParametersFromPipeline(stack *types.Stack) error {
	databaseLambda, err := bridge.GetStackOutput(stack.Outputs, "DatabaseManagerLambdaArn")
	if err != nil {
		return err
	}

	p.DatabaseAddon = *databaseLambda != "~"

	redisUserGroupAssociationLambdaArn, err := bridge.GetStackOutput(stack.Outputs, "RedisUserGroupAssociationLambdaArn")
	if err != nil {
		return err
	}

	p.RedisAddon = *redisUserGroupAssociationLambdaArn != "~"

	privateS3Bucket, err := bridge.GetStackOutput(stack.Outputs, "PrivateS3Bucket")
	if err != nil {
		return err
	}

	p.PrivateS3BucketEnabled = *privateS3Bucket != "~"

	publicS3Bucket, err := bridge.GetStackOutput(stack.Outputs, "PublicS3Bucket")
	if err != nil {
		return err
	}

	p.PublicS3BucketEnabled = *publicS3Bucket != "~"

	ses, err := bridge.GetStackOutput(stack.Outputs, "SesDomain")
	if err != nil {
		return err
	}

	p.SesDomain = *ses != "~"

	sqs, err := bridge.GetStackOutput(stack.Outputs, "SQSQueueEnabled")
	if err != nil {
		return err
	}

	p.SQSQueueEnabled = *sqs == Enabled

	customTaskPolicyArn, err := bridge.GetStackOutput(stack.Outputs, "CustomTaskPolicyArn")
	if err != nil {
		return err
	}

	p.CustomTaskPolicy = *customTaskPolicyArn != "~"

	// Pipelines that haven't been upgraded don't have this output; leave the
	// hook off rather than failing.
	p.PreDestroyLambdaArn = ""
	if preDestroy, err := bridge.GetStackOutput(stack.Outputs, "ReviewAppPreDestroyLambdaArn"); err == nil && *preDestroy != "~" {
		p.PreDestroyLambdaArn = *preDestroy
	}

	return nil
}

// SetInternalFields updates fields that aren't exposed to the user
func (p *ReviewAppStackParameters) SetInternalFields(cfg aws.Config, name *string) error {
	ui.StartSpinner()

	pipeline, pr := splitReviewAppName(name)

	pipelineStack, err := bridge.GetStack(cfg, fmt.Sprintf(PipelineStackNameTmpl, pipeline))
	if err != nil {
		return err
	}

	p.PipelineStackName = *pipelineStack.StackName
	if err := p.SetParametersFromPipeline(pipelineStack); err != nil {
		return err
	}

	p.LoadBalancerRulePriority = rand.Intn(50000-200) + 200 // #nosec G404 -- Non-crypto random for LB priority assignment
	p.Name = pr

	ui.Spinner.Stop()

	return nil
}

type ReviewAppStack struct {
	Stack      *types.Stack
	Parameters *ReviewAppStackParameters
}

func (a *ReviewAppStack) GetParameters() Parameters {
	return a.Parameters
}

func (a *ReviewAppStack) GetStack() *types.Stack {
	return a.Stack
}

func (a *ReviewAppStack) SetStack(stack *types.Stack) {
	a.Stack = stack
}

func (*ReviewAppStack) PostCreate(_ aws.Config) error {
	return nil
}

func (*ReviewAppStack) PreDelete(_ aws.Config) error {
	return nil
}

func (*ReviewAppStack) PostDelete(_ aws.Config, _ *string) error {
	return nil
}

func (a *ReviewAppStack) UpdateFromFlags(flags *pflag.FlagSet) error {
	return ui.FlagsToStruct(a.Parameters, flags)
}

func (*ReviewAppStack) AskQuestions(_ aws.Config) error {
	return nil
}

func (*ReviewAppStack) StackName(name *string) *string {
	stackName := fmt.Sprintf(reviewAppStackNameTmpl, strings.ReplaceAll(*name, ":", ""))

	return &stackName
}

func (*ReviewAppStack) StackType() string {
	return "review app"
}

func (*ReviewAppStack) Tags(name *string) []types.Tag {
	pipeline, pr := splitReviewAppName(name)

	return []types.Tag{
		{Key: aws.String("apppack:appName"), Value: &pipeline},
		{Key: aws.String("apppack:reviewApp"), Value: aws.String("pr" + pr)},
		// {Key: aws.String("apppack:cluster"), Value: aws.String("...")},
		{Key: aws.String("apppack"), Value: aws.String("true")},
	}
}

func (*ReviewAppStack) Capabilities() []types.Capability {
	return []types.Capability{
		types.CapabilityCapabilityIam,
	}
}

func (a *ReviewAppStack) CfnRole(cfg aws.Config) (*string, error) {
	stack, err := bridge.GetStack(cfg, a.Parameters.PipelineStackName)
	if err != nil {
		return nil, err
	}

	return bridge.GetStackOutput(stack.Outputs, "ReviewAppCfnRoleArn")
}

func (*ReviewAppStack) TemplateURL(release *string) *string {
	url := reviewAppFormationURL
	if release != nil && *release != "" {
		url = strings.Replace(url, "/latest/", fmt.Sprintf("/%s/", *release), 1)
	}

	return &url
}

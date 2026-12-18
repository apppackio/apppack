package stacks

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/apppackio/apppack/bridge"
	"github.com/apppackio/apppack/stringslice"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/sirupsen/logrus"
	"github.com/spf13/pflag"
)

var ErrStackCreationFailed = errors.New("stack creation failed")

type Parameters interface {
	Import([]types.Parameter) error
	ToCloudFormationParameters() ([]types.Parameter, error)
	SetInternalFields(cfg aws.Config, name *string) error
}
type Stack interface {
	GetParameters() Parameters
	GetStack() *types.Stack
	SetStack(stack *types.Stack)
	UpdateFromFlags(flags *pflag.FlagSet) error
	AskQuestions(cfg aws.Config) error
	StackName(name *string) *string
	StackType() string
	Tags(name *string) []types.Tag
	Capabilities() []types.Capability
	TemplateURL(release *string) *string
	PostCreate(cfg aws.Config) error
	PreDelete(cfg aws.Config) error
	PostDelete(cfg aws.Config, name *string) error
}

// PreUpdater is implemented by stacks that must inspect live resources before
// their parameters are sent to CloudFormation on an update.
type PreUpdater interface {
	PreUpdate(cfg aws.Config) error
}

func CloudformationParametersToStruct(s Parameters, parameters []types.Parameter) error {
	structValue := reflect.ValueOf(s).Elem()
	structType := structValue.Type()

	// Build a map from CloudFormation parameter names to struct fields using cfnparam tags
	paramToFieldMap := make(map[string]reflect.StructField)
	fields := reflect.VisibleFields(structType)
	for _, field := range fields {
		// If field has a cfnparam tag, map the CloudFormation parameter name to this field
		if cfnParamName, ok := field.Tag.Lookup("cfnparam"); ok && cfnParamName != "" {
			paramToFieldMap[cfnParamName] = field
		}
		// Also map the field name itself for standard cases (when CloudFormation name matches Go name)
		paramToFieldMap[field.Name] = field
	}

	for _, param := range parameters {
		// Look up the field for this CloudFormation parameter
		field, ok := paramToFieldMap[*param.ParameterKey]
		if !ok {
			logrus.WithFields(logrus.Fields{"name": *param.ParameterKey}).Debug("unable to match Parameter")
			continue
		}

		val := structValue.FieldByIndex(field.Index)
		if !val.CanSet() {
			logrus.WithFields(logrus.Fields{"name": *param.ParameterKey}).Debug("unable to set Parameter")
			continue
		}

		switch field.Type.Kind() {
		case reflect.String:
			val.SetString(*param.ParameterValue)
		case reflect.Bool:
			var trueVal string
			if field.Tag.Get("cfnbool") == "yesno" {
				trueVal = "yes"
			} else {
				trueVal = Enabled
			}

			if *param.ParameterValue == trueVal {
				val.SetBool(true)
			} else {
				val.SetBool(false)
			}
		case reflect.Int:
			i, err := strconv.Atoi(*param.ParameterValue)
			if err != nil {
				return err
			}

			val.SetInt(int64(i))
		case reflect.Slice:
			val.Set(reflect.ValueOf(strings.Split(*param.ParameterValue, ",")))
		default:
			return fmt.Errorf("unable to convert parameter %s to field", *param.ParameterKey)
		}
	}

	return nil
}

func StructToCloudformationParameters(s Parameters) ([]types.Parameter, error) {
	var params []types.Parameter

	structValue := reflect.ValueOf(s).Elem()
	if structValue.Kind() != reflect.Struct {
		return nil, fmt.Errorf("expected struct, got %s", structValue.Kind())
	}

	fields := reflect.VisibleFields(structValue.Type())
	for i, field := range fields {
		f := structValue.Field(i)

		// skip fields marked as non-CloudFormation (CLI-only flags)
		if field.Tag.Get("cfnignore") != "" {
			continue
		}

		// Get the CloudFormation parameter name - use cfnparam tag if present, otherwise use field name
		paramName := field.Name
		if cfnParamName, ok := field.Tag.Lookup("cfnparam"); ok && cfnParamName != "" {
			paramName = cfnParamName
		}

		var param types.Parameter

		switch field.Type.Kind() {
		case reflect.String:
			param = types.Parameter{
				ParameterKey:   aws.String(paramName),
				ParameterValue: aws.String(f.String()),
			}
		case reflect.Bool:
			var trueVal string

			var falseVal string

			param = types.Parameter{ParameterKey: aws.String(paramName)}

			if field.Tag.Get("cfnbool") == "yesno" {
				trueVal = "yes"
				falseVal = "no"
			} else {
				trueVal = Enabled
				falseVal = "disabled"
			}

			if f.Bool() {
				param.ParameterValue = &trueVal
			} else {
				param.ParameterValue = &falseVal
			}

		case reflect.Int:
			val := f.Int()
			param = types.Parameter{
				ParameterKey:   aws.String(paramName),
				ParameterValue: aws.String(strconv.Itoa(int(val))),
			}
		case reflect.Slice:
			if f.Type().Elem().Kind() != reflect.String {
				return nil, fmt.Errorf("%s is not a slice of strings", field.Name)
			}

			// Not a bare assertion: Elem().Kind() being String still allows a
			// named type such as `type Tags []string`, whose dynamic type is
			// not []string and would panic here.
			val, ok := f.Interface().([]string)
			if !ok {
				return nil, fmt.Errorf("%s is not a []string", field.Name)
			}

			param = types.Parameter{
				ParameterKey:   aws.String(paramName),
				ParameterValue: aws.String(strings.Join(val, ",")),
			}
		default:
			return nil, fmt.Errorf("unable to convert field %s to parameter", field.Name)
		}

		params = append(params, param)
	}

	return params, nil
}

// exportUpdateParameters runs the stack's PreUpdate hook, if it has one, then
// exports its parameters for an update of an existing stack.
func exportUpdateParameters(cfg aws.Config, s Stack, name *string) ([]types.Parameter, error) {
	if p, ok := s.(PreUpdater); ok {
		if err := p.PreUpdate(cfg); err != nil {
			return nil, err
		}
	}

	return ExportParameters(s.GetParameters(), cfg, name)
}

// ExportParameters converts the parameters back into a list of cloudformation parameters
func ExportParameters(parameters Parameters, cfg aws.Config, name *string) ([]types.Parameter, error) {
	if err := parameters.SetInternalFields(cfg, name); err != nil {
		return nil, err
	}

	return parameters.ToCloudFormationParameters()
}

// PruneUnsupportedParameters builds the parameter list to send to CloudFormation.
// templateParameterNames are the parameters declared by the template being
// deployed. Desired parameters are kept only if the template declares them.
// Parameters on the current stack that the CLI isn't setting get
// UsePreviousValue, but only if the template still declares them; the rest are
// dropped because CloudFormation rejects parameters the template lacks.
func PruneUnsupportedParameters(currentParameters []types.Parameter, templateParameterNames []string, desiredParameters []types.Parameter) []types.Parameter {
	desiredParameterNames := make(map[string]bool)
	for _, param := range desiredParameters {
		desiredParameterNames[*param.ParameterKey] = true
	}

	var prunedParameters []types.Parameter

	// Add parameters that we're explicitly setting
	for _, param := range desiredParameters {
		if stringslice.Contains(*param.ParameterKey, templateParameterNames) {
			prunedParameters = append(prunedParameters, param)
		} else {
			logrus.WithFields(logrus.Fields{"name": *param.ParameterKey}).Debug("parameter not supported by template")
		}
	}

	// Add UsePreviousValue for parameters in CloudFormation that we're NOT setting
	// This prevents them from being reset to template defaults
	for _, param := range currentParameters {
		if desiredParameterNames[*param.ParameterKey] {
			continue
		}

		if !stringslice.Contains(*param.ParameterKey, templateParameterNames) {
			logrus.WithFields(logrus.Fields{"name": *param.ParameterKey}).
				Warn("parameter is not in the target template; its value will be discarded")

			continue
		}

		prunedParameters = append(prunedParameters, types.Parameter{
			ParameterKey:     param.ParameterKey,
			UsePreviousValue: aws.Bool(true),
		})
		logrus.WithFields(logrus.Fields{"name": *param.ParameterKey}).Debug("preserving existing parameter value")
	}

	return prunedParameters
}

// parameterNames returns the keys of the given parameters.
func parameterNames(params []types.Parameter) []string {
	names := make([]string, 0, len(params))
	for _, param := range params {
		names = append(names, *param.ParameterKey)
	}

	return names
}

// pruneForTemplate prunes params against the parameters declared by the
// template at templateURL. The template is fetched from its public URL, so no
// extra IAM permission is needed. If it can't be read, it falls back to the
// current stack's parameters.
func pruneForTemplate(s Stack, templateURL *string, params []types.Parameter) []types.Parameter {
	current := s.GetStack().Parameters

	var names []string

	declared, err := templateParameterNames(context.TODO(), *templateURL)
	if err != nil {
		logrus.WithError(err).Warn("unable to read target template; assuming it has the same parameters as the deployed stack")

		names = parameterNames(current)
	} else {
		for name := range declared {
			names = append(names, name)
		}
	}

	return PruneUnsupportedParameters(current, names, params)
}

func LoadStackFromCloudformation(cfg aws.Config, stack Stack, name *string) error {
	cfnStackName := stack.StackName(name)

	cfnStack, err := bridge.GetStack(cfg, *cfnStackName)
	if err != nil {
		return err
	}

	stack.SetStack(cfnStack)

	return stack.GetParameters().Import(cfnStack.Parameters)
}

// CreateStack creates a Cloudformation stack and waits for it to be created
func CreateStack(cfg aws.Config, s Stack, name, release *string) error {
	params, err := ExportParameters(s.GetParameters(), cfg, name)
	if err != nil {
		return err
	}

	cfnStack, err := CreateStackAndWait(cfg, &cloudformation.CreateStackInput{
		StackName:    s.StackName(name),
		Parameters:   params,
		Capabilities: s.Capabilities(),
		Tags:         s.Tags(name),
		TemplateURL:  s.TemplateURL(release),
	})
	if err != nil {
		return err
	}

	if cfnStack.StackStatus != "CREATE_COMPLETE" {
		return ErrStackCreationFailed
	}

	s.SetStack(cfnStack)

	return s.PostCreate(cfg)
}

// ModifyStack modifies a Cloudformation stack and waits for it to finish
func ModifyStack(cfg aws.Config, s Stack, name *string) error {
	params, err := exportUpdateParameters(cfg, s, name)
	if err != nil {
		return err
	}

	params = PruneUnsupportedParameters(s.GetStack().Parameters, parameterNames(s.GetStack().Parameters), params)

	cfnStack, err := UpdateStackAndWait(cfg, &cloudformation.UpdateStackInput{
		StackName:           s.GetStack().StackName,
		Parameters:          params,
		UsePreviousTemplate: aws.Bool(true),
		Capabilities:        s.Capabilities(),
	})
	if err != nil {
		return err
	}

	if cfnStack.StackStatus != "UPDATE_COMPLETE" {
		return fmt.Errorf("stack update failed: %s", cfnStack.StackStatus)
	}

	return nil
}

// UpdateStack updates a Cloudformation stack and waits for it to finish
func UpdateStack(cfg aws.Config, s Stack, name, release *string) error {
	params, err := exportUpdateParameters(cfg, s, name)
	if err != nil {
		return err
	}

	templateURL := s.TemplateURL(release)
	params = pruneForTemplate(s, templateURL, params)

	cfnStack, err := UpdateStackAndWait(cfg, &cloudformation.UpdateStackInput{
		StackName:    s.GetStack().StackName,
		Parameters:   params,
		Capabilities: s.Capabilities(),
		TemplateURL:  templateURL,
	})
	if err != nil {
		return err
	}

	if cfnStack.StackStatus != "UPDATE_COMPLETE" {
		return fmt.Errorf("stack update failed: %s", cfnStack.StackStatus)
	}

	return nil
}

func CreateStackChangeset(cfg aws.Config, s Stack, name, release *string) (string, error) {
	params, err := ExportParameters(s.GetParameters(), cfg, name)
	if err != nil {
		return "", err
	}

	changeSetType := types.ChangeSetTypeCreate
	changeSetName := fmt.Sprintf("create-%d", time.Now().Unix())
	input := &cloudformation.CreateChangeSetInput{
		ChangeSetType: changeSetType,
		ChangeSetName: &changeSetName,
		StackName:     s.StackName(name),
		Parameters:    params,
		Capabilities:  s.Capabilities(),
		Tags:          s.Tags(name),
		TemplateURL:   s.TemplateURL(release),
	}

	out, err := CreateChangeSetAndWait(cfg, input)
	if err != nil {
		return "", err
	}

	url := fmt.Sprintf(
		"https://%s.console.aws.amazon.com/cloudformation/home#/stacks/changesets/changes?stackId=%s&changeSetId=%s",
		cfg.Region,
		url.QueryEscape(*out.StackId),
		url.QueryEscape(*out.ChangeSetId),
	)

	return url, nil
}

func ModifyStackChangeset(cfg aws.Config, s Stack, name *string) (string, error) {
	params, err := exportUpdateParameters(cfg, s, name)
	if err != nil {
		return "", err
	}

	// Match ModifyStack/UpdateStack so the change set previews exactly what
	// the real command would do.
	params = PruneUnsupportedParameters(s.GetStack().Parameters, parameterNames(s.GetStack().Parameters), params)

	method := types.ChangeSetTypeUpdate
	changeSetName := fmt.Sprintf("update-%d", time.Now().Unix())
	input := &cloudformation.CreateChangeSetInput{
		ChangeSetType:       method,
		ChangeSetName:       &changeSetName,
		StackName:           s.GetStack().StackName,
		UsePreviousTemplate: aws.Bool(true),
		Parameters:          params,
		Capabilities:        s.Capabilities(),
	}

	out, err := CreateChangeSetAndWait(cfg, input)
	if err != nil {
		return "", err
	}

	url := fmt.Sprintf(
		"https://%s.console.aws.amazon.com/cloudformation/home#/stacks/changesets/changes?stackId=%s&changeSetId=%s",
		cfg.Region,
		url.QueryEscape(*out.StackId),
		url.QueryEscape(*out.ChangeSetId),
	)

	return url, nil
}

func UpdateStackChangeset(cfg aws.Config, s Stack, name, release *string) (string, error) {
	params, err := exportUpdateParameters(cfg, s, name)
	if err != nil {
		return "", err
	}

	// Match ModifyStack/UpdateStack so the change set previews exactly what
	// the real command would do.
	templateURL := s.TemplateURL(release)
	params = pruneForTemplate(s, templateURL, params)

	method := types.ChangeSetTypeUpdate
	changeSetName := fmt.Sprintf("update-%d", time.Now().Unix())
	input := &cloudformation.CreateChangeSetInput{
		ChangeSetType: method,
		ChangeSetName: &changeSetName,
		StackName:     s.GetStack().StackName,
		TemplateURL:   templateURL,
		Parameters:    params,
		Capabilities:  s.Capabilities(),
	}

	out, err := CreateChangeSetAndWait(cfg, input)
	if err != nil {
		return "", err
	}

	url := fmt.Sprintf(
		"https://%s.console.aws.amazon.com/cloudformation/home#/stacks/changesets/changes?stackId=%s&changeSetId=%s",
		cfg.Region,
		url.QueryEscape(*out.StackId),
		url.QueryEscape(*out.ChangeSetId),
	)

	return url, nil
}

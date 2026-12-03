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
	"github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/sirupsen/logrus"
	"github.com/spf13/pflag"
)

var previousRDSGenerations = []string{
	"db.t2.",
	"db.t3",
	"db.m3.",
	"db.m4.",
	"db.m5.",
	"db.m5d.",
	"db.r3.",
	"db.r4.",
	"db.r5.",
	"db.r5b.",
	"db.r5d.",
}

func dedupe(s []string) []string {
	for i := 0; i < len(s); i++ {
		for i2 := i + 1; i2 < len(s); i2++ {
			if s[i] == s[i2] {
				// delete
				s = append(s[:i2], s[i2+1:]...)
				i2--
			}
		}
	}

	return s
}

func isPreviousRDSGeneration(instanceClass *string) bool {
	for _, p := range previousRDSGenerations {
		if strings.HasPrefix(*instanceClass, p) {
			return true
		}
	}

	return false
}

func auroraEngineName(engine *string) (string, error) {
	if *engine == "mysql" {
		return "aurora-mysql", nil
	}

	if *engine == "postgres" {
		return "aurora-postgresql", nil
	}

	return "", errors.New("unrecognized databae engine. valid options are 'mysql' or 'postgres'")
}

func standardEngineName(engine *string) (string, error) {
	if *engine == "mysql" || *engine == "postgres" {
		return *engine, nil
	}

	return "", errors.New("unrecognized databae engine. valid options are 'mysql' or 'postgres'")
}

var validDatabaseEngines = []string{"mysql", "postgres", "aurora-mysql", "aurora-postgresql"}

// validateDatabaseEngine ensures an engine value passed via the --engine flag is
// one AppPack supports. The full engine name (including the aurora- variants) is
// accepted so that flags fully bypass the interactive engine/aurora prompts.
func validateDatabaseEngine(engine string) error {
	for _, e := range validDatabaseEngines {
		if engine == e {
			return nil
		}
	}

	return fmt.Errorf("invalid engine %q -- must be one of %s", engine, strings.Join(validDatabaseEngines, ", "))
}

func getLatestRdsVersion(cfg aws.Config, engine *string) (string, error) {
	rdsSvc := rds.NewFromConfig(cfg)

	resp, err := rdsSvc.DescribeDBEngineVersions(context.Background(), &rds.DescribeDBEngineVersionsInput{Engine: engine})
	if err != nil {
		return "", err
	}
	// Filter for the latest version without "limitless"
	for i := len(resp.DBEngineVersions) - 1; i >= 0; i-- {
		if version := *resp.DBEngineVersions[i].EngineVersion; !strings.Contains(version, "limitless") {
			return version, nil
		}
	}

	return "", fmt.Errorf("no compatible version found for engine %s", *engine)
}

func listRDSInstanceClasses(cfg aws.Config, engine, version *string) ([]string, error) {
	rdsSvc := rds.NewFromConfig(cfg)

	var instanceClassResults []rdstypes.OrderableDBInstanceOption

	paginator := rds.NewDescribeOrderableDBInstanceOptionsPaginator(rdsSvc, &rds.DescribeOrderableDBInstanceOptionsInput{
		Engine:        engine,
		EngineVersion: version,
	})

	for paginator.HasMorePages() {
		resp, err := paginator.NextPage(context.Background())
		if err != nil {
			return nil, err
		}

		instanceClassResults = append(instanceClassResults, resp.OrderableDBInstanceOptions...)
	}

	var instanceClasses []string

	for _, opt := range instanceClassResults {
		if !isPreviousRDSGeneration(opt.DBInstanceClass) && *opt.DBInstanceClass != "db.serverless" {
			instanceClasses = append(instanceClasses, *opt.DBInstanceClass)
		}
	}

	instanceClasses = dedupe(instanceClasses)
	bridge.SortInstanceClasses(instanceClasses)

	return instanceClasses, nil
}

type DatabaseStackParameters struct {
	Name                string
	ClusterStackName    string `flag:"cluster;fmtString:apppack-cluster-%s"`
	Engine              string `flag:"engine"`
	Version             string
	OneTimePassword     string
	InstanceClass       string `flag:"instance-class"`
	MultiAZ             bool   `cfnbool:"yesno"              flag:"multi-az"`
	AllocatedStorage    int    `flag:"allocated-storage"`
	MaxAllocatedStorage int    `flag:"max-allocated-storage"`
}

func (p *DatabaseStackParameters) Import(parameters []types.Parameter) error {
	return CloudformationParametersToStruct(p, parameters)
}

func (p *DatabaseStackParameters) ToCloudFormationParameters() ([]types.Parameter, error) {
	return StructToCloudformationParameters(p)
}

// SetInternalFields updates fields that aren't exposed to the user
func (p *DatabaseStackParameters) SetInternalFields(cfg aws.Config, name *string) error {
	var err error
	if p.Version == "" {
		p.Version, err = getLatestRdsVersion(cfg, &p.Engine)
		if err != nil {
			return err
		}
	}

	p.OneTimePassword, err = GeneratePassword()
	if err != nil {
		return err
	}

	if p.Name == "" {
		p.Name = *name
	}

	return nil
}

var DefaultDatabaseStackParameters = DatabaseStackParameters{
	Engine:              "postgres",
	MultiAZ:             false,
	MaxAllocatedStorage: 500,
	AllocatedStorage:    50,
	InstanceClass:       "db.t4g.medium",
}

type DatabaseStack struct {
	Stack      *types.Stack
	Parameters *DatabaseStackParameters
	// setFlags records which flags were explicitly provided on the command line
	// so AskQuestions can skip the corresponding interactive prompt.
	setFlags map[string]bool
}

// flagWasSet reports whether the named flag was explicitly provided by the user.
func (a *DatabaseStack) flagWasSet(name string) bool {
	return a.setFlags[name]
}

func (a *DatabaseStack) GetParameters() Parameters {
	return a.Parameters
}

func (a *DatabaseStack) GetStack() *types.Stack {
	return a.Stack
}

func (a *DatabaseStack) SetStack(stack *types.Stack) {
	a.Stack = stack
}

// SetDeletionProtection toggles the deletion protection flag on the database instance or cluster
func (a *DatabaseStack) SetDeletionProtection(cfg aws.Config, value bool) error {
	rdsSvc := rds.NewFromConfig(cfg)
	DBID, err1 := bridge.GetStackOutput(a.Stack.Outputs, "DBId")
	DBType, err2 := bridge.GetStackOutput(a.Stack.Outputs, "DBType")
	// If stack failed to complete successfully, we may not have a DB instance to modify
	if DBID != nil && DBType != nil {
		input := rds.ModifyDBInstanceInput{
			DBInstanceIdentifier: DBID,
			DeletionProtection:   &value,
			ApplyImmediately:     aws.Bool(true),
		}

		logrus.WithFields(logrus.Fields{"identifier": DBID, "value": value}).Debug("setting RDS deletion protection")

		if *DBType == "instance" {
			_, err := rdsSvc.ModifyDBInstance(context.Background(), &input)

			return err
		}

		if *DBType == "cluster" {
			_, err := rdsSvc.ModifyDBCluster(context.Background(), &rds.ModifyDBClusterInput{
				DBClusterIdentifier: input.DBInstanceIdentifier,
				DeletionProtection:  input.DeletionProtection,
				ApplyImmediately:    input.ApplyImmediately,
			})

			return err
		}

		return fmt.Errorf("unexpected DB type %s", *DBType)
	}
	// if we get an error trying to set deletion protection, return it
	// just log errors trying to turn it off because the instance/cluster may not exist
	// in the case of a stack failure
	if err1 != nil {
		logrus.WithFields(
			logrus.Fields{"error": err1},
		).Debug("unable to lookup Cloudformation outputs to set RDS deletion protection")

		if value {
			return err1
		}
	}

	if err2 != nil {
		logrus.WithFields(
			logrus.Fields{"error": err2},
		).Debug("unable to lookup Cloudformation outputs to set RDS deletion protection")

		if value {
			return err2
		}
	}

	return nil
}

// PreDelete will remove deletion protection on the stack
func (a *DatabaseStack) PreDelete(cfg aws.Config) error {
	return a.SetDeletionProtection(cfg, false)
}

func (a *DatabaseStack) PostCreate(cfg aws.Config) error {
	return a.SetDeletionProtection(cfg, true)
}

func (*DatabaseStack) PostDelete(_ aws.Config, _ *string) error {
	return nil
}

// PreUpdate syncs the Version parameter with the engine version that is
// actually running, so an update never asks RDS to downgrade a database that
// was upgraded outside of CloudFormation.
func (a *DatabaseStack) PreUpdate(cfg aws.Config) error {
	return a.syncEngineVersion(context.Background(), rds.NewFromConfig(cfg))
}

// rdsDescriber is the subset of the RDS client used to read live engine versions.
type rdsDescriber interface {
	DescribeDBInstances(ctx context.Context, params *rds.DescribeDBInstancesInput, optFns ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error)
	DescribeDBClusters(ctx context.Context, params *rds.DescribeDBClustersInput, optFns ...func(*rds.Options)) (*rds.DescribeDBClustersOutput, error)
}

func (a *DatabaseStack) syncEngineVersion(ctx context.Context, client rdsDescriber) error {
	live, err := a.liveEngineVersion(ctx, client)
	if err != nil {
		return fmt.Errorf("unable to verify the running database engine version, aborting so it is not downgraded: %w", err)
	}

	// RDS cannot downgrade an engine, so the running version is never older
	// than the one last deployed. Any difference means it was upgraded outside
	// of CloudFormation (auto minor version upgrade or a manual upgrade).
	if live != a.Parameters.Version {
		logrus.Infof("database is running %s %s; updating stack parameter from %s", a.Parameters.Engine, live, a.Parameters.Version)
		a.Parameters.Version = live
	}

	return nil
}

func (a *DatabaseStack) liveEngineVersion(ctx context.Context, client rdsDescriber) (string, error) {
	if a.Stack == nil {
		return "", errors.New("stack not loaded")
	}

	dbID, err := bridge.GetStackOutput(a.Stack.Outputs, "DBId")
	if err != nil {
		return "", err
	}

	dbType, err := bridge.GetStackOutput(a.Stack.Outputs, "DBType")
	if err != nil {
		return "", err
	}

	var version *string

	switch *dbType {
	case "instance":
		out, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: dbID})
		if err != nil {
			return "", err
		}

		if len(out.DBInstances) != 1 {
			return "", fmt.Errorf("expected 1 DB instance named %s, found %d", *dbID, len(out.DBInstances))
		}

		version = out.DBInstances[0].EngineVersion
	case "cluster":
		out, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: dbID})
		if err != nil {
			return "", err
		}

		if len(out.DBClusters) != 1 {
			return "", fmt.Errorf("expected 1 DB cluster named %s, found %d", *dbID, len(out.DBClusters))
		}

		version = out.DBClusters[0].EngineVersion
	default:
		return "", fmt.Errorf("unexpected DB type %s", *dbType)
	}

	if version == nil || *version == "" {
		return "", fmt.Errorf("RDS returned no engine version for %s", *dbID)
	}

	return *version, nil
}

func (a *DatabaseStack) ClusterName() string {
	return strings.TrimPrefix(a.Parameters.ClusterStackName, fmt.Sprintf(clusterStackNameTmpl, ""))
}

func (a *DatabaseStack) UpdateFromFlags(flags *pflag.FlagSet) error {
	a.setFlags = map[string]bool{}
	flags.Visit(func(flag *pflag.Flag) {
		a.setFlags[flag.Name] = true
	})

	return ui.FlagsToStruct(a.Parameters, flags)
}

func (a *DatabaseStack) AskQuestions(cfg aws.Config) error {
	var err error

	if a.Stack == nil {
		if !a.flagWasSet("cluster") {
			err = AskForCluster(
				cfg,
				"Which cluster should this Database be installed in?",
				"A cluster represents an isolated network and its associated resources (Apps, Database, Redis, etc.).",
				&a.Parameters.ClusterStackName,
			)
			if err != nil {
				return err
			}
		}

		// The --engine flag accepts the fully-qualified engine name (including the
		// aurora- variants), so if it was provided we skip both the engine and
		// aurora prompts entirely.
		if a.flagWasSet("engine") {
			if err = validateDatabaseEngine(a.Parameters.Engine); err != nil {
				return err
			}
		} else {
			// Engine prompt
			engineForm, enginePtr := DatabaseEngineForm(a.Parameters.Engine)
			if err = engineForm.Run(); err != nil {
				return err
			}
			a.Parameters.Engine = *enginePtr

			// Aurora prompt
			auroraForm, auroraPtr := DatabaseAuroraForm(false)
			if err = auroraForm.Run(); err != nil {
				return err
			}
			aurora := ui.YesNoToBool(*auroraPtr)

			if aurora {
				a.Parameters.Engine, err = auroraEngineName(&a.Parameters.Engine)
			} else {
				a.Parameters.Engine, err = standardEngineName(&a.Parameters.Engine)
			}

			if err != nil {
				return err
			}
		}

		ui.StartSpinner()

		a.Parameters.Version, err = getLatestRdsVersion(cfg, &a.Parameters.Engine)
		if err != nil {
			return err
		}
	}

	// Instance class prompt
	if !a.flagWasSet("instance-class") {
		ui.StartSpinner()
		ui.Spinner.Suffix = " retrieving instance classes for " + a.Parameters.Engine

		instanceClasses, err := listRDSInstanceClasses(cfg, &a.Parameters.Engine, &a.Parameters.Version)
		if err != nil {
			return err
		}

		ui.Spinner.Stop()
		ui.Spinner.Suffix = ""

		instanceClassForm, instanceClassPtr := DatabaseInstanceClassForm(instanceClasses, a.Parameters.InstanceClass)
		if err = instanceClassForm.Run(); err != nil {
			return err
		}
		a.Parameters.InstanceClass = *instanceClassPtr
	}

	// Multi-AZ prompt
	if !a.flagWasSet("multi-az") {
		multiAZForm, multiAZPtr := DatabaseMultiAZForm(a.Parameters.MultiAZ)
		if err = multiAZForm.Run(); err != nil {
			return err
		}
		a.Parameters.MultiAZ = ui.YesNoToBool(*multiAZPtr)
	}

	return nil
}

// DatabaseEngineForm builds the interactive form for selecting the database engine.
// Returns the form and a pointer to the selected engine value.
func DatabaseEngineForm(defaultEngine string) (*huh.Form, *string) {
	if defaultEngine == "" {
		defaultEngine = "postgres"
	}
	selected := defaultEngine

	options := []huh.Option[string]{
		huh.NewOption("postgres", "postgres"),
		huh.NewOption("mysql", "mysql"),
	}

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewNote().
				Title("What engine should this Database use?"),
			huh.NewSelect[string]().
				Title("Type").
				Options(options...).
				Value(&selected),
		),
	)

	return form, &selected
}

// DatabaseAuroraForm builds the interactive form for selecting Aurora mode.
// Returns the form and a pointer to the selected "yes"/"no" value.
func DatabaseAuroraForm(defaultAurora bool) (*huh.Form, *string) {
	selected := ui.BooleanAsYesNo(defaultAurora)

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewNote().
				Title("Should this Database use the Aurora engine variant?").
				Description("Aurora provides many benefits over the standard engines, but is not available on very small\ninstance sizes. For more info see https://aws.amazon.com/rds/aurora/."),
			huh.NewSelect[string]().
				Title("Aurora").
				Options(ui.YesNoOptions()...).
				Value(&selected),
		),
	)

	return form, &selected
}

// DatabaseInstanceClassForm builds the interactive form for selecting a database instance class.
// Returns the form and a pointer to the selected instance class.
func DatabaseInstanceClassForm(instanceClasses []string, defaultClass string) (*huh.Form, *string) {
	selected := defaultClass

	options := make([]huh.Option[string], len(instanceClasses))
	for i, c := range instanceClasses {
		options[i] = huh.NewOption(c, c)
	}

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewNote().
				Title("What instance class should be used for this Database?").
				Description("Enter the Database instance class. For more info see https://aws.amazon.com/rds/pricing/."),
			huh.NewSelect[string]().
				Title("Instance Class").
				Options(options...).
				Value(&selected),
		),
	)

	return form, &selected
}

// DatabaseMultiAZForm builds the interactive form for selecting multi-AZ mode.
// Returns the form and a pointer to the selected "yes"/"no" value.
func DatabaseMultiAZForm(defaultMultiAZ bool) (*huh.Form, *string) {
	selected := ui.BooleanAsYesNo(defaultMultiAZ)

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewNote().
				Title("Should this Database be setup in multiple availability zones?").
				Description("Multiple availability zones (AZs) provide more resilience in the case of an AZ outage,\nbut double the cost at AWS. In the case of Aurora databases, enabling multiple availability\nzones will give you access to a read-replica. For more info see\nhttps://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/Concepts.MultiAZ.html."),
			huh.NewSelect[string]().
				Title("Multi AZ").
				Options(ui.YesNoOptions()...).
				Value(&selected),
		),
	)

	return form, &selected
}

func (*DatabaseStack) StackName(name *string) *string {
	stackName := fmt.Sprintf(databaseStackNameTmpl, *name)

	return &stackName
}

func (*DatabaseStack) StackType() string {
	return "database"
}

func (a *DatabaseStack) Tags(name *string) []types.Tag {
	return []types.Tag{
		{Key: aws.String("apppack:database"), Value: name},
		{Key: aws.String("apppack:cluster"), Value: aws.String(a.ClusterName())},
		{Key: aws.String("apppack"), Value: aws.String("true")},
	}
}

func (*DatabaseStack) Capabilities() []types.Capability {
	return []types.Capability{
		types.CapabilityCapabilityIam,
	}
}

func (*DatabaseStack) TemplateURL(release *string) *string {
	url := databaseFormationURL
	if release != nil && *release != "" {
		url = strings.Replace(url, "/latest/", fmt.Sprintf("/%s/", *release), 1)
	}

	return &url
}

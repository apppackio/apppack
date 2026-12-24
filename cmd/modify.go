/*
Copyright © 2020 NAME HERE <EMAIL ADDRESS>

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/apppackio/apppack/app"
	"github.com/apppackio/apppack/stacks"
	"github.com/apppackio/apppack/ui"
	"github.com/apppackio/apppack/utils"
	"github.com/aws/aws-sdk-go-v2/aws"
	codebuildtypes "github.com/aws/aws-sdk-go-v2/service/codebuild/types"
	"github.com/logrusorgru/aurora"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Seams so tests can exercise the rebuild flow without AWS calls.
var (
	applyModifyFn = applyModify
	initApp       = app.Init
	startBuild    = func(a *app.App) (*codebuildtypes.Build, error) { return a.StartBuild(false, "") }
	pollBuild     = pollBuildStatus
)

func modifyAppStack(cfg aws.Config, stack *stacks.AppStack, name string, flags *pflag.FlagSet) error {
	// Track which flags were actually provided
	providedFlags := make(map[string]bool)
	flags.Visit(func(f *pflag.Flag) {
		providedFlags[f.Name] = true
	})

	// If no modifiable flags provided, run interactive mode
	modifiable := hasModifiableFlags(providedFlags)
	oldArch := stack.Parameters.Architecture

	if !modifiable {
		// Interactive mode - ask questions with current values as defaults
		if err := askModifyQuestions(cfg, stack); err != nil {
			return err
		}
	} else {
		// Flag mode - update only provided values
		if providedFlags["repository"] {
			repo, _ := flags.GetString("repository")
			stack.Parameters.RepositoryURL = repo
			if err := stack.Parameters.SetRepositoryType(); err != nil {
				return err
			}
		}
		if providedFlags["branch"] && !stack.Pipeline {
			branch, _ := flags.GetString("branch")
			stack.Parameters.Branch = branch
		}
		if providedFlags["domains"] && !stack.Pipeline {
			domains, _ := flags.GetStringSlice("domains")
			stack.Parameters.Domains = domains
		}
		if providedFlags["healthcheck-path"] {
			path, _ := flags.GetString("healthcheck-path")
			stack.Parameters.HealthCheckPath = path
		}
		if providedFlags["arch"] {
			arch, _ := flags.GetString("arch")
			stack.Parameters.Architecture = arch
		}
	}

	if err := stacks.ValidateArchitecture(stack.Parameters.Architecture); err != nil {
		return err
	}

	if err := stack.CheckArchitectureSupported(name); err != nil {
		return err
	}

	// Verify repository credentials if repository was changed
	if providedFlags["repository"] || !modifiable {
		if err := stacks.VerifySourceCredentials(cfg, stack.Parameters.RepositoryType); err != nil {
			return err
		}
	}

	checked, err := applyModifyFn(cfg, stack, name)
	if err != nil || checked {
		return err
	}

	ui.PrintSuccess("modified app " + name)

	if stack.Parameters.Architecture != oldArch {
		return afterArchitectureChange(stack, name)
	}

	return nil
}

// hasModifiableFlags reports whether any flag that modify app can apply was provided.
func hasModifiableFlags(provided map[string]bool) bool {
	for _, name := range []string{"repository", "branch", "domains", "healthcheck-path", "arch"} {
		if provided[name] {
			return true
		}
	}

	return false
}

// afterArchitectureChange rebuilds an app so the deployed image matches the new
// architecture. Pipelines have no build of their own, so they only get a note.
func afterArchitectureChange(stack *stacks.AppStack, name string) error {
	if stack.Pipeline {
		fmt.Println("Review apps and the next pipeline build will use the new architecture.")

		return nil
	}

	ui.StartSpinner()
	defer ui.Spinner.Stop()

	a, err := initApp(name, UseAWSCredentials, SessionDurationSeconds)
	if err != nil {
		return fmt.Errorf("starting rebuild for new architecture: %w", err)
	}

	build, err := startBuild(a)
	if err != nil {
		return fmt.Errorf("starting rebuild for new architecture: %w", err)
	}

	ui.Spinner.Stop()
	printSuccess("build started to rebuild the app for " + stack.Parameters.Architecture)

	buildStatus, err := pollBuild(a, int(*build.BuildNumber), 10)
	if err != nil {
		return err
	}

	ui.Spinner.Stop()
	printBuild(buildStatus)
	fmt.Println(aurora.White(fmt.Sprintf("Follow the build with `apppack -a %s build watch`", name)))

	return nil
}

// applyModify runs ModifyStack, or with --check creates a change set and prints
// its URL instead. It reports whether it only created a change set.
func applyModify(cfg aws.Config, stack stacks.Stack, name string) (bool, error) {
	ui.StartSpinner()
	defer ui.Spinner.Stop()

	if createChangeSet {
		url, err := stacks.ModifyStackChangeset(cfg, stack, &name)
		if err != nil {
			return true, err
		}

		ui.Spinner.Stop()
		fmt.Println("View changeset at", aurora.White(url))

		return true, nil
	}

	return false, stacks.ModifyStack(cfg, stack, &name)
}

func askModifyQuestions(_ aws.Config, stack *stacks.AppStack) error {
	// Repository URL
	repoForm, repoPtr := stacks.AppRepositoryURLForm(stack.Parameters.RepositoryURL)
	if err := repoForm.Run(); err != nil {
		return err
	}

	stack.Parameters.RepositoryURL = *repoPtr

	if err := stack.Parameters.SetRepositoryType(); err != nil {
		return err
	}

	// Branch and Domains (only for non-pipeline apps)
	if !stack.Pipeline {
		branchForm, branchPtr := stacks.AppBranchForm(stack.Parameters.Branch)
		if err := branchForm.Run(); err != nil {
			return err
		}

		stack.Parameters.Branch = *branchPtr

		domainsForm, domainsPtr := stacks.AppDomainsForm(stack.Parameters.Domains)
		if err := domainsForm.Run(); err != nil {
			return err
		}

		stack.Parameters.Domains = strings.Split(*domainsPtr, "\n")
	}

	// Healthcheck path
	healthForm, healthPtr := stacks.AppHealthCheckPathForm(stack.Parameters.HealthCheckPath)
	if err := healthForm.Run(); err != nil {
		return err
	}

	stack.Parameters.HealthCheckPath = *healthPtr

	archForm, archPtr := stacks.AppArchitectureForm(stack.Parameters.Architecture)
	if err := archForm.Run(); err != nil {
		return err
	}

	stack.Parameters.Architecture = *archPtr

	return nil
}

// modifyCmd represents the modify command
var modifyCmd = &cobra.Command{
	Use:   "modify",
	Short: "modify AppPack resources",
	Long: `Use subcommands to modify AppPack resources.

These require administrator access.
`,
	DisableFlagsInUseLine: true,
}

// modifyAppCmd represents the modify app command
var modifyAppCmd = &cobra.Command{
	Use:   "app <name>",
	Short: "modify an AppPack application",
	Long: `*Requires admin permissions.*

Modify an existing AppPack application or pipeline.

If no flags are provided, an interactive prompt will be provided.`,
	Args:                  cobra.ExactArgs(1),
	DisableFlagsInUseLine: true,
	Example: `  # Interactive mode - prompts for all modifiable parameters
  apppack modify app my-app

  # Update specific parameters with flags
  apppack modify app my-app --branch develop
  apppack modify app my-app --repository https://github.com/org/new-repo.git --branch main
  apppack modify app my-app --domains example.com,www.example.com

  # Switch to Graviton (arm64); an app is rebuilt automatically
  apppack modify app my-app --arch arm64`,
	Run: func(cmd *cobra.Command, args []string) {
		name := args[0]

		if flags := cmd.Flags(); flags.Changed("arch") {
			arch, _ := flags.GetString("arch")
			checkErr(stacks.ValidateArchitecture(arch))
		}

		// Prevent modifying review apps - they should be managed at the pipeline level
		if stacks.IsReviewAppName(name) {
			checkErr(errors.New("cannot modify review app directly. Review apps are managed at the pipeline level. To change settings, modify the pipeline instead"))
		}

		ui.StartSpinner()
		cfg, err := adminSession(SessionDurationSeconds)
		checkErr(err)

		stack, err := appOrPipelineStack(cfg, name)
		checkErr(err)

		ui.Spinner.Stop()
		fmt.Print(aurora.Green(fmt.Sprintf("🔧 Modifying %s `%s`", stack.StackType(), name)).String())
		if CurrentAccountRole != nil {
			fmt.Print(aurora.Green(" on " + CurrentAccountRole.GetAccountName()).String())
		}
		fmt.Println()

		checkErr(modifyAppStack(cfg, stack, name, cmd.Flags()))
	},
}

// modifyClusterStack applies --tls-policy to a cluster stack loaded from CloudFormation.
func modifyClusterStack(cfg aws.Config, stack *stacks.ClusterStack, name string, flags *pflag.FlagSet) error {
	if !flags.Changed("tls-policy") {
		return errors.New("nothing to modify: pass --tls-policy")
	}

	raw, _ := flags.GetString("tls-policy")

	policy, err := stacks.NormalizeTLSPolicy(raw)
	if err != nil {
		return err
	}

	if !stack.SupportsTLSPolicy() {
		return stacks.ErrClusterTLSPolicyUnsupported
	}

	stack.Parameters.TLSPolicy = policy

	checked, err := applyModify(cfg, stack, name)
	if err != nil || checked {
		return err
	}

	if policy == "" {
		ui.PrintSuccess(fmt.Sprintf("cluster %s now uses AppPack's recommended TLS policy", name))
	} else {
		ui.PrintSuccess(fmt.Sprintf("cluster %s now uses TLS policy %s", name, policy))
	}

	return nil
}

// modifyClusterCmd represents the modify cluster command
var modifyClusterCmd = &cobra.Command{
	Use:   "cluster [<name>]",
	Short: "modify an AppPack cluster",
	Long: `*Requires admin permissions.*

Modify an existing AppPack cluster. ` + "If a `<name>` is not provided, the default name, `apppack` will be used." + `

` + "`--tls-policy`" + ` sets the security policy for the cluster's HTTPS load balancer. Pass an empty value to follow AppPack's recommended policy, which is updated when you run ` + "`apppack upgrade cluster`" + `. Any other value must be an Application Load Balancer security policy name. See https://docs.aws.amazon.com/elasticloadbalancing/latest/application/describe-ssl-policies.html`,
	Args:                  cobra.MaximumNArgs(1),
	DisableFlagsInUseLine: true,
	Example: `  # Allow older TLS 1.2 clients
  apppack modify cluster --tls-policy ELBSecurityPolicy-TLS13-1-2-2021-06

  # Go back to AppPack's recommended policy
  apppack modify cluster --tls-policy ""`,
	Run: func(cmd *cobra.Command, args []string) {
		name := "apppack"
		if len(args) > 0 {
			name = args[0]
		}

		// Validate before any AWS calls so a typo fails fast.
		if raw, err := cmd.Flags().GetString("tls-policy"); err == nil && cmd.Flags().Changed("tls-policy") {
			_, err := stacks.NormalizeTLSPolicy(raw)
			checkErr(err)
		}

		ui.StartSpinner()
		cfg, err := adminSession(SessionDurationSeconds)
		checkErr(err)

		stack := &stacks.ClusterStack{Parameters: &stacks.ClusterStackParameters{}}
		checkErr(stacks.LoadStackFromCloudformation(cfg, stack, &name))

		ui.Spinner.Stop()
		fmt.Print(aurora.Green(fmt.Sprintf("🔧 Modifying cluster `%s` in %s", name, cfg.Region)).String())
		if CurrentAccountRole != nil {
			fmt.Print(aurora.Green(" on " + CurrentAccountRole.GetAccountName()).String())
		}
		fmt.Println()

		checkErr(modifyClusterStack(cfg, stack, name, cmd.Flags()))
	},
}

func init() {
	rootCmd.AddCommand(modifyCmd)
	modifyCmd.PersistentFlags().BoolVar(&createChangeSet, "check", false, "check stack in Cloudformation before modifying")

	modifyCmd.AddCommand(modifyClusterCmd)
	modifyClusterCmd.Flags().String("tls-policy", "", "HTTPS load balancer security policy name, or empty for AppPack's recommended policy")
	modifyClusterCmd.Flags().StringVarP(
		&AccountIDorAlias,
		"account",
		"c",
		"",
		utils.AccountFlagHelpText,
	)

	modifyCmd.AddCommand(modifyAppCmd)
	modifyAppCmd.Flags().StringP("repository", "r", "", "repository URL")
	modifyAppCmd.Flags().StringP("branch", "b", "", "branch name")
	modifyAppCmd.Flags().StringSliceP("domains", "d", []string{}, "custom domains (comma-separated)")
	modifyAppCmd.Flags().String("healthcheck-path", "", "healthcheck path")
	modifyAppCmd.Flags().String("arch", "", "CPU architecture: x86_64 or arm64 (arm64 requires the heroku-24 builder or a Dockerfile)")
	modifyAppCmd.Flags().StringVarP(
		&AccountIDorAlias,
		"account",
		"c",
		"",
		utils.AccountFlagHelpText,
	)
}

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

	"github.com/apppackio/apppack/stacks"
	"github.com/apppackio/apppack/ui"
	"github.com/apppackio/apppack/utils"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/logrusorgru/aurora"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func modifyAppStack(cfg aws.Config, stack *stacks.AppStack, name string, flags *pflag.FlagSet) error {
	// Track which flags were actually provided
	providedFlags := make(map[string]bool)
	flags.Visit(func(f *pflag.Flag) {
		providedFlags[f.Name] = true
	})

	// If no modifiable flags provided, run interactive mode
	hasModifiableFlags := providedFlags["repository"] || providedFlags["branch"] ||
		providedFlags["domains"] || providedFlags["healthcheck-path"]

	if !hasModifiableFlags {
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
	}

	// Verify repository credentials if repository was changed
	if providedFlags["repository"] || !hasModifiableFlags {
		if err := stacks.VerifySourceCredentials(cfg, stack.Parameters.RepositoryType); err != nil {
			return err
		}
	}

	checked, err := applyModify(cfg, stack, name)
	if err != nil || checked {
		return err
	}

	ui.PrintSuccess("modified app " + name)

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
  apppack modify app my-app --domains example.com,www.example.com`,
	Run: func(cmd *cobra.Command, args []string) {
		name := args[0]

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
	modifyAppCmd.Flags().StringVarP(
		&AccountIDorAlias,
		"account",
		"c",
		"",
		utils.AccountFlagHelpText,
	)
}

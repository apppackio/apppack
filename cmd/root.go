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
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/apppackio/apppack/auth"
	"github.com/apppackio/apppack/state"
	"github.com/apppackio/apppack/ui"
	"github.com/apppackio/apppack/version"
	"github.com/cli/safeexec"
	"github.com/logrusorgru/aurora"
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
)

const timeFmt = "Jan 02, 2006 15:04:05 -0700"

var (
	// debug is the `--debug` flag
	debug bool
	// AppName is the `--app-name` flag
	AppName string
	// AsJSON is the `--json` flag
	AsJSON bool
	// AccountIDorAlias is the `--account` flag
	AccountIDorAlias          string
	UseAWSCredentials         = false
	SessionDurationSeconds    = 900
	MaxSessionDurationSeconds = 3600
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:                   "apppack",
	Short:                 "the CLI interface to AppPack.io",
	Long:                  `AppPack is a tool to manage applications deployed on AWS via AppPack.io`,
	DisableAutoGenTag:     true,
	DisableFlagsInUseLine: true,
	PersistentPreRun: func(_ *cobra.Command, _ []string) {
		if debug {
			logrus.SetOutput(os.Stdout)
			logrus.SetLevel(logrus.DebugLevel)
		} else {
			logrus.SetLevel(logrus.ErrorLevel)
		}
	},
}

// This code is partly cherry-picked from https://github.com/cli/cli/blob/82927b0cc2a831adda22b0a7bf43938bd15e1126/main.go
// It is licensed under the MIT license https://github.com/cli/cli/blob/82927b0cc2a831adda22b0a7bf43938bd15e1126/LICENSE
var repo = "apppackio/apppack"

func checkForUpdate(ctx context.Context, currentVersion string) (*version.ReleaseInfo, error) {
	userCacheDir, err := state.CacheDir()
	if err != nil {
		return nil, err
	}

	stateFilePath := filepath.Join(userCacheDir, "version.json")

	return version.CheckForUpdate(ctx, http.DefaultClient, stateFilePath, repo, currentVersion)
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	startUpdateCheck(context.Background())

	// run command
	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		finishUpdateCheck()
		os.Exit(1)
	}

	finishUpdateCheck()
}

// updateCheck is the background check for a newer release, started once per
// run by Execute.
var updateCheck struct {
	once   sync.Once
	cancel context.CancelFunc
	result chan *version.ReleaseInfo
}

func startUpdateCheck(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	result := make(chan *version.ReleaseInfo, 1)

	updateCheck.cancel = cancel
	updateCheck.result = result

	go func() {
		rel, err := checkForUpdate(ctx, version.Version)
		if err != nil {
			logrus.WithFields(logrus.Fields{"error": err}).Debug("checking for update failed")
		}
		result <- rel
	}()
}

// finishUpdateCheck stops the background check if it is still running and
// prints the update notice if there is a newer release. Call it before every
// exit, including error exits, so failing commands show the notice too. It
// only does anything the first time, and is a no-op if no check was started.
func finishUpdateCheck() {
	updateCheck.once.Do(func() {
		if updateCheck.result == nil {
			return
		}

		updateCheck.cancel() // if the update checker hasn't completed by now, abort it

		if rel := <-updateCheck.result; rel != nil {
			printUpdateMessage(rel)
		}
	})
}

func init() {
	rootCmd.PersistentFlags().BoolVar(&debug, "debug", false, "enable debug logging")
	rootCmd.PersistentFlags().BoolVar(&AsJSON, "json", false, "output as JSON")
}

func checkErr(err error) {
	if err == nil {
		return
	}

	ui.Spinner.Stop()

	if strings.HasPrefix(err.Error(), auth.TokenRefreshErr) {
		fmt.Println(
			aurora.Yellow("⚠  "+auth.TokenRefreshErr),
			aurora.Faint(strings.TrimPrefix(err.Error(), auth.TokenRefreshErr+": ")),
		)
		fmt.Printf("%s Reauthenticate this device by running: %s\n", aurora.Blue("ℹ"), aurora.White("apppack auth login"))
	} else {
		printError(err.Error())
	}

	finishUpdateCheck()
	os.Exit(1)
}

func printError(text string) {
	fmt.Println(aurora.Red("✖ " + text))
}

func printSuccess(text string) {
	fmt.Println(aurora.Green("✔ " + text))
}

func printWarning(text string) {
	fmt.Println(aurora.Yellow("⚠  " + text))
}

func printUpdateMessage(newRelease *version.ReleaseInfo) {
	// Don't use checkErr here: it calls finishUpdateCheck, which is what
	// prints this message. Without a path, just skip the Homebrew hint.
	appPath, err := exec.LookPath(os.Args[0])
	isHomebrew := err == nil && IsUnderHomebrew(appPath)

	fmt.Fprintf(os.Stderr, "\n\n%s %s → %s\n",
		aurora.Yellow("A new release of apppack is available:"),
		aurora.Cyan(strings.TrimPrefix(version.Version, "v")),
		aurora.Cyan(strings.TrimPrefix(newRelease.Version, "v")),
	)

	if isHomebrew {
		fmt.Fprintf(os.Stderr, "To upgrade, run: %s\n", "brew upgrade apppack")
	}

	fmt.Fprintf(os.Stderr, "%s\n\n", aurora.Yellow(newRelease.URL))
}

func confirmAction(message, text string) {
	printWarning(message + "\n   Are you sure you want to continue?")
	fmt.Printf("\nType %s to confirm.\n%s ", aurora.White(text), aurora.White(">"))

	var confirm string

	_, _ = fmt.Scanln(&confirm)

	if confirm != text {
		checkErr(errors.New("aborting due to user input"))
	}
}

// IsUnderHomebrew checks whether the apppack binary was found under the Homebrew prefix.
func IsUnderHomebrew(apppackBinary string) bool {
	brewExe, err := safeexec.LookPath("brew")
	if err != nil {
		return false
	}

	// #nosec G204 -- brewExe comes from safeexec.LookPath, which exists to
	// make this lookup safe; the argument is a literal.
	brewPrefixBytes, err := exec.CommandContext(context.Background(), brewExe, "--prefix").Output()
	if err != nil {
		return false
	}

	brewBinPrefix := filepath.Join(strings.TrimSpace(string(brewPrefixBytes)), "bin") + string(filepath.Separator)

	return strings.HasPrefix(apppackBinary, brewBinPrefix)
}

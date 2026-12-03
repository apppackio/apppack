package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/apppackio/apppack/stacks"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/spf13/pflag"
)

func clusterFlags(t *testing.T, args ...string) *pflag.FlagSet {
	t.Helper()

	flags := pflag.NewFlagSet("modify-cluster", pflag.ContinueOnError)
	flags.String("tls-policy", "", "")

	if err := flags.Parse(args); err != nil {
		t.Fatal(err)
	}

	return flags
}

func clusterStackWith(keys ...string) *stacks.ClusterStack {
	params := make([]types.Parameter, 0, len(keys))
	for _, k := range keys {
		params = append(params, types.Parameter{ParameterKey: aws.String(k), ParameterValue: aws.String("")})
	}

	return &stacks.ClusterStack{
		Stack:      &types.Stack{Parameters: params},
		Parameters: &stacks.ClusterStackParameters{},
	}
}

// These paths must fail before any AWS call, so an empty aws.Config is safe.
func TestModifyClusterStackRequiresFlag(t *testing.T) {
	err := modifyClusterStack(aws.Config{}, clusterStackWith("TlsPolicy"), "apppack", clusterFlags(t))
	if err == nil || !strings.Contains(err.Error(), "--tls-policy") {
		t.Fatalf("expected missing-flag error, got %v", err)
	}
}

func TestModifyClusterStackRejectsInvalidPolicy(t *testing.T) {
	err := modifyClusterStack(aws.Config{}, clusterStackWith("TlsPolicy"), "apppack", clusterFlags(t, "--tls-policy", "TLS13"))
	if err == nil || !strings.Contains(err.Error(), "invalid TLS policy") {
		t.Fatalf("expected invalid-policy error, got %v", err)
	}
}

func TestModifyClusterStackRequiresUpgradedStack(t *testing.T) {
	stack := clusterStackWith("Domain")

	err := modifyClusterStack(aws.Config{}, stack, "apppack", clusterFlags(t, "--tls-policy", ""))
	if !errors.Is(err, stacks.ErrClusterTLSPolicyUnsupported) {
		t.Fatalf("expected ErrClusterTLSPolicyUnsupported, got %v", err)
	}

	if stack.Parameters.TLSPolicy != "" {
		t.Errorf("TLSPolicy changed on an unsupported stack: %q", stack.Parameters.TLSPolicy)
	}
}

// Every modify subcommand must accept --check, like create and upgrade.
func TestModifySubcommandsAcceptCheck(t *testing.T) {
	if len(modifyCmd.Commands()) == 0 {
		t.Fatal("modify has no subcommands")
	}

	for _, sub := range modifyCmd.Commands() {
		if sub.Flags().Lookup("check") == nil && sub.InheritedFlags().Lookup("check") == nil {
			t.Errorf("modify %s does not accept --check", sub.Name())
		}
	}
}

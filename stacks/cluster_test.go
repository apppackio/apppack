package stacks

import (
	"testing"

	"github.com/apppackio/apppack/ui/uitest"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
)

func TestClusterDomainForm_EnterDomain(t *testing.T) {
	form, domainPtr := ClusterDomainForm("")
	tm := uitest.RunForm(t, form)
	uitest.TypeAndSubmit(tm, "example.com")
	uitest.WaitDone(t, tm)

	if *domainPtr != "example.com" {
		t.Errorf("expected 'example.com', got %q", *domainPtr)
	}
}

func TestClusterDomainForm_DefaultDomain(t *testing.T) {
	form, domainPtr := ClusterDomainForm("default.io")
	tm := uitest.RunForm(t, form)
	// Press Enter twice: once to pass the Note, once to accept the default Input
	uitest.SelectFirst(tm)
	uitest.SelectFirst(tm)
	uitest.WaitDone(t, tm)

	if *domainPtr != "default.io" {
		t.Errorf("expected 'default.io', got %q", *domainPtr)
	}
}

func TestNormalizeTLSPolicy(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "", want: ""},
		{in: "  ", want: ""},
		{in: "default", wantErr: true},
		{in: "  ELBSecurityPolicy-TLS13-1-2-2021-06 ", want: "ELBSecurityPolicy-TLS13-1-2-2021-06"},
		{in: "ELBSecurityPolicy-TLS13-1-2-Res-PQ-2025-09", want: "ELBSecurityPolicy-TLS13-1-2-Res-PQ-2025-09"},
		{in: "ELBSecurityPolicy-", wantErr: true},
		{in: "TLS13-1-2-2021-06", wantErr: true},
		{in: "elbsecuritypolicy-TLS13-1-2-2021-06", wantErr: true},
	}

	for _, tt := range tests {
		got, err := NormalizeTLSPolicy(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Errorf("NormalizeTLSPolicy(%q): expected error, got %q", tt.in, got)
			}

			continue
		}

		if err != nil {
			t.Errorf("NormalizeTLSPolicy(%q): unexpected error %v", tt.in, err)
		}

		if got != tt.want {
			t.Errorf("NormalizeTLSPolicy(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestClusterStackSupportsTLSPolicy(t *testing.T) {
	if (&ClusterStack{}).SupportsTLSPolicy() {
		t.Error("stack without CloudFormation data should not support TlsPolicy")
	}

	old := &ClusterStack{Stack: &types.Stack{Parameters: []types.Parameter{
		{ParameterKey: aws.String("Domain"), ParameterValue: aws.String("example.com")},
	}}}
	if old.SupportsTLSPolicy() {
		t.Error("stack without TlsPolicy parameter should not support it")
	}

	current := &ClusterStack{Stack: &types.Stack{Parameters: []types.Parameter{
		{ParameterKey: aws.String("TlsPolicy"), ParameterValue: aws.String("")},
	}}}
	if !current.SupportsTLSPolicy() {
		t.Error("stack with TlsPolicy parameter should support it")
	}
}

// TLSPolicy must round-trip under the CloudFormation name TlsPolicy, and blank
// must be sent as "" so the template resolves AppPack's default.
func TestClusterStackParametersTLSPolicyRoundTrip(t *testing.T) {
	p := &ClusterStackParameters{}
	if err := p.Import([]types.Parameter{
		{ParameterKey: aws.String("TlsPolicy"), ParameterValue: aws.String("ELBSecurityPolicy-TLS13-1-2-2021-06")},
	}); err != nil {
		t.Fatal(err)
	}

	if p.TLSPolicy != "ELBSecurityPolicy-TLS13-1-2-2021-06" {
		t.Fatalf("imported TLSPolicy = %q", p.TLSPolicy)
	}

	p.TLSPolicy = ""

	params, err := p.ToCloudFormationParameters()
	if err != nil {
		t.Fatal(err)
	}

	for _, param := range params {
		if *param.ParameterKey == "TlsPolicy" {
			if *param.ParameterValue != "" {
				t.Errorf("TlsPolicy exported as %q, want blank", *param.ParameterValue)
			}

			return
		}
	}

	t.Error("TlsPolicy parameter not exported")
}

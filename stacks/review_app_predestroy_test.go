package stacks_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/apppackio/apppack/stacks"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
)

const preDestroyArn = "arn:aws:lambda:us-east-1:123456789012:function:hook"

func pipelineStack(extra map[string]string) *types.Stack {
	outputs := map[string]string{
		"DatabaseManagerLambdaArn":           "~",
		"RedisUserGroupAssociationLambdaArn": "~",
		"PrivateS3Bucket":                    "~",
		"PublicS3Bucket":                     "~",
		"SesDomain":                          "~",
		"SQSQueueEnabled":                    "disabled",
		"CustomTaskPolicyArn":                "~",
	}
	for k, v := range extra {
		outputs[k] = v
	}

	stack := &types.Stack{}
	for k, v := range outputs {
		stack.Outputs = append(stack.Outputs, types.Output{OutputKey: aws.String(k), OutputValue: aws.String(v)})
	}

	return stack
}

func TestSetParametersFromPipelinePreDestroy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		outputs  map[string]string
		expected string
	}{
		{"pipeline exports the hook", map[string]string{"ReviewAppPreDestroyLambdaArn": preDestroyArn}, preDestroyArn},
		{"pipeline predates the hook", nil, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := &stacks.ReviewAppStackParameters{}
			if err := p.SetParametersFromPipeline(pipelineStack(tt.outputs)); err != nil {
				t.Fatal(err)
			}

			if p.PreDestroyLambdaArn != tt.expected {
				t.Errorf("PreDestroyLambdaArn = %q, expected %q", p.PreDestroyLambdaArn, tt.expected)
			}
		})
	}
}

func templateServer(t *testing.T, status int, body string) string {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return srv.URL + "/review-app.json"
}

func paramNames(params []types.Parameter) []string {
	names := make([]string, 0, len(params))
	for _, p := range params {
		names = append(names, *p.ParameterKey)
	}

	return names
}

func TestDropUnsupportedOptionalParameters(t *testing.T) {
	t.Parallel()

	params := []types.Parameter{
		{ParameterKey: aws.String("Name"), ParameterValue: aws.String("7")},
		{ParameterKey: aws.String("PreDestroyLambdaArn"), ParameterValue: aws.String(preDestroyArn)},
	}

	tests := []struct {
		name     string
		status   int
		body     string
		expected []string
	}{
		{"template declares it", http.StatusOK, `{"Parameters": {"Name": {}, "PreDestroyLambdaArn": {}}}`, []string{"Name", "PreDestroyLambdaArn"}},
		{"template predates it", http.StatusOK, `{"Parameters": {"Name": {}}}`, []string{"Name"}},
		{"template missing", http.StatusNotFound, "", []string{"Name"}},
		{"template unreadable", http.StatusOK, "not json", []string{"Name"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			url := templateServer(t, tt.status, tt.body)
			got := paramNames((&stacks.ReviewAppStack{}).DropUnsupportedOptionalParameters(context.Background(), url, params))

			if len(got) != len(tt.expected) {
				t.Fatalf("got %v, expected %v", got, tt.expected)
			}

			for i := range got {
				if got[i] != tt.expected[i] {
					t.Fatalf("got %v, expected %v", got, tt.expected)
				}
			}
		})
	}
}

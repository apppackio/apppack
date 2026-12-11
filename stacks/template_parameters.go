package stacks

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/sirupsen/logrus"
)

// optionalReviewAppParameters are sent only when the review app template
// declares them. That lets this CLI create review apps from templates that
// predate them (an older `latest`, or `--release`).
var optionalReviewAppParameters = map[string]bool{
	"PreDestroyLambdaArn": true,
}

var templateHTTPClient = &http.Client{Timeout: 30 * time.Second}

// templateParameterNames reads the parameter names a template declares. The
// templates are public, so this doesn't need cloudformation:GetTemplateSummary,
// which review app users may not be allowed to call.
func templateParameterNames(ctx context.Context, templateURL string) (map[string]bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, templateURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := templateHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching %s: %s", templateURL, resp.Status)
	}

	var template struct {
		Parameters map[string]json.RawMessage `json:"Parameters"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&template); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", templateURL, err)
	}

	names := make(map[string]bool, len(template.Parameters))
	for name := range template.Parameters {
		names[name] = true
	}

	return names, nil
}

// DropUnsupportedOptionalParameters removes optional review app parameters the
// template at templateURL doesn't declare. If the template can't be read, it
// drops all of them: a review app without the optional features beats a
// failed create.
func (*ReviewAppStack) DropUnsupportedOptionalParameters(ctx context.Context, templateURL string, params []types.Parameter) []types.Parameter {
	declared, err := templateParameterNames(ctx, templateURL)
	if err != nil {
		logrus.WithError(err).Warn("unable to read review app template parameters; skipping optional parameters")
	}

	kept := make([]types.Parameter, 0, len(params))
	for _, param := range params {
		if optionalReviewAppParameters[*param.ParameterKey] && !declared[*param.ParameterKey] {
			logrus.WithFields(logrus.Fields{"name": *param.ParameterKey}).Debug("parameter not supported by template")

			continue
		}

		kept = append(kept, param)
	}

	return kept
}

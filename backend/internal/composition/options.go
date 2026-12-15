// Package composition is the product composition root.
package composition

import (
	"crypto/rand"
	"errors"

	connector "github.com/domainry/domainry-connector-sdk"
	"github.com/domainry/domainry-foundation/modulehttp"
	"github.com/domainry/domainry-runtime/pkg/runtimeext"
	"github.com/domainry/domainry-runtime/pkg/runtimehost"

	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
	media "verdent.ai/verdent-recorder/backend/backend/internal/integrations/recording"
)

func Options(runtimeVersion string) runtimehost.Options {
	identityConfig := enterpriseIdentityFromEnvironment()
	audio, audioErr := media.FromEnvironment()
	inference, inferenceErr := media.InferenceFromEnvironment()
	noteModel, noteModelErr := media.NoteModelFromEnvironment()
	worker := rand.Text()
	tickets := &middleware.CaptureTickets{}
	options := runtimehost.Options{
		Identity: runtimehost.BuildIdentity{
			RuntimeVersion:            runtimeVersion,
			RuntimeextContractVersion: runtimeext.ContractVersion,
			ConnectorContractVersion:  connector.ContractVersion,
		},
		ProjectHTTPAdapters: func() []modulehttp.Adapter {
			return []modulehttp.Adapter{newBrowserIdentityAdapter(identityConfig.remote.Issuer, localIdentityEnabled())}
		},
		ModelFile:         "model.json",
		ProjectExtensions: projectExtensions(audio, inference, noteModel, worker),
		ProjectHTTP:       projectHTTP(audio, inference, noteModel, worker, tickets),
	}
	installOwnerModules(&options, tickets, identityConfig)
	var identityErr error
	if !localIdentityEnabled() {
		identityErr = identityConfig.validate()
	}
	if err := errors.Join(identityErr, audioErr, inferenceErr, noteModelErr); err != nil {
		options.ProjectExtensions = func(runtimehost.ConnectorGateway) (runtimeext.ProjectExtensions, error) {
			return runtimeext.ProjectExtensions{}, err
		}
		return options
	}
	return options
}

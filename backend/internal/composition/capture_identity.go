package composition

import (
	"context"
	"encoding/json"
	"fmt"

	identitysdk "github.com/domainry/domainry-identity-sdk"
	identityremote "github.com/domainry/domainry-identity-sdk/remote"

	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

type recorderIdentityFactory struct {
	*identityremote.Factory
	tickets *middleware.CaptureTickets
}

func (factory recorderIdentityFactory) Open(ctx context.Context, application identitysdk.ApplicationRef) (identitysdk.Binding, error) {
	return factory.attach(ctx, factory.Factory.Open, application)
}

func (factory recorderIdentityFactory) OpenExternalWithDatabase(ctx context.Context, application identitysdk.ApplicationRef, database identitysdk.DatabaseHandle) (identitysdk.Binding, error) {
	return factory.attach(ctx, func(ctx context.Context, application identitysdk.ApplicationRef) (identitysdk.Binding, error) {
		return factory.Factory.OpenExternalWithDatabase(ctx, application, database)
	}, application)
}

type remoteRecorderBinding interface {
	identitysdk.GlobalApplicationBinding
	identitysdk.BrowserSingleSignOn
	identitysdk.ApplicationServiceBinding
	identitysdk.ApplicationServiceVerificationBinding
	identitysdk.ChallengeAuthenticationBinding
	identitysdk.ActionAssuranceBinding
	identitysdk.ExternalAccountBinding
	identitysdk.WorkflowWorkloadIdentityBinding
	identitysdk.SystemSubjectBinding
	identitysdk.SubjectLifecyclePersistenceBinding
	identitysdk.ProjectRoleCatalogPublisher
}

type recorderRoleCatalog struct {
	remoteRecorderBinding
	identitysdk.RequestCredentialBinding
}

func (factory recorderIdentityFactory) attach(ctx context.Context, open func(context.Context, identitysdk.ApplicationRef) (identitysdk.Binding, error), application identitysdk.ApplicationRef) (identitysdk.Binding, error) {
	binding, err := open(ctx, application)
	if err != nil {
		return nil, err
	}
	remote, ok := binding.(remoteRecorderBinding)
	if !ok {
		_ = binding.Close(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("Enterprise Identity must expose the Recorder browser and role catalog capabilities")
	}
	return recorderRoleCatalog{remote, factory.tickets}, nil
}

func (binding recorderRoleCatalog) PublishProjectRoles(ctx context.Context, catalog identitysdk.ProjectRoleCatalog) (identitysdk.ProjectRoleCatalogReceipt, error) {
	if catalog.SourceOwner != "project:verdent_recorder" || len(catalog.Objects) == 0 {
		return binding.remoteRecorderBinding.PublishProjectRoles(ctx, catalog)
	}
	var objects []json.RawMessage
	if err := json.Unmarshal(catalog.Objects, &objects); err != nil {
		return identitysdk.ProjectRoleCatalogReceipt{}, fmt.Errorf("decode Recorder role catalog objects: %w", err)
	}
	projectObjects := make([]json.RawMessage, 0, len(objects))
	for _, object := range objects {
		var metadata struct {
			Config struct {
				RuntimeOwned bool `json:"runtime_owned"`
			} `json:"config"`
		}
		if err := json.Unmarshal(object, &metadata); err != nil {
			return identitysdk.ProjectRoleCatalogReceipt{}, fmt.Errorf("decode Recorder role catalog object: %w", err)
		}
		// Runtime materializes its internal objects locally. Their names repeat
		// across applications and they have no direct Recorder field grants.
		if !metadata.Config.RuntimeOwned {
			projectObjects = append(projectObjects, object)
		}
	}
	filtered, err := json.Marshal(projectObjects)
	if err != nil {
		return identitysdk.ProjectRoleCatalogReceipt{}, fmt.Errorf("encode Recorder role catalog objects: %w", err)
	}
	catalog.Objects = filtered
	return binding.remoteRecorderBinding.PublishProjectRoles(ctx, catalog)
}

var _ identitysdk.ExternalDatabaseFactory = recorderIdentityFactory{}
var _ identitysdk.GlobalApplicationFactory = recorderIdentityFactory{}

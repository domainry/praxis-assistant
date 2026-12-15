package composition

import (
	"os"
	"strconv"
	"strings"

	agentmodule "github.com/domainry/domainry-agent/module"
	auditmodule "github.com/domainry/domainry-audit/module"
	connectorscatalog "github.com/domainry/domainry-connectors/catalog"
	identitymodule "github.com/domainry/domainry-identity/module"
	identitysdk "github.com/domainry/domainry-identity-sdk"
	"github.com/domainry/domainry-identity-sdk/browsergateway"
	identityhttpapi "github.com/domainry/domainry-identity-sdk/httpapi"
	identityremote "github.com/domainry/domainry-identity-sdk/remote"
	integrationmodule "github.com/domainry/domainry-integration/module"
	lifecyclemodule "github.com/domainry/domainry-lifecycle/module"
	metadatamodule "github.com/domainry/domainry-metadata/module"
	notificationmodule "github.com/domainry/domainry-notification/module"
	reportmodule "github.com/domainry/domainry-report/module"
	"github.com/domainry/domainry-runtime/pkg/runtimehost"
	schedulermodule "github.com/domainry/domainry-scheduler/module"
	toolsmodule "github.com/domainry/domainry-tools/module"

	"verdent.ai/verdent-recorder/backend/backend/internal/httpapi/middleware"
)

func localIdentityEnabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "development") &&
		strings.EqualFold(strings.TrimSpace(os.Getenv("PRAXIS_LOCAL_IDENTITY")), "true")
}

func installOwnerModules(options *runtimehost.Options, tickets *middleware.CaptureTickets, identityConfig enterpriseIdentityConfig) {
	if localIdentityEnabled() {
		identityOptions := identitymodule.OptionsFromEnvironment()
		identityOptions.AuditFactory = auditmodule.NewFactory(auditmodule.Options{})
		identityOptions.MetadataFactory = metadatamodule.NewFactory()
		options.IdentityFactory = identitymodule.NewFactory(identityOptions)
		if credPath := strings.TrimSpace(os.Getenv("INITIAL_WORKSPACE_CREDENTIAL_FILE")); credPath != "" {
			if sink, err := runtimehost.NewInitialTenantCredentialFileDelivery(credPath); err == nil {
				options.InitialTenantCredentialDelivery = sink
			}
		}
	} else {
		options.IdentityFactory = recorderIdentityFactory{Factory: identityremote.NewFactory(identityConfig.remote), tickets: tickets}
		options.IdentityBrowserGatewayFactory = func(binding identitysdk.Binding) (identityhttpapi.Adapter, error) {
			if err := identityConfig.validate(); err != nil {
				return nil, err
			}

			return browsergateway.NewAdapter(binding, browsergateway.Config{
				AllowGlobalApplication: true,
				ApplicationKey:         identitysdk.ApplicationKey(identityConfig.remote.Audience),
				Cookie: browsergateway.CookieConfig{
					Name:   identityConfig.cookieName,
					Secure: identityConfig.cookieSecure,
				},
			})
		}
	}
	options.AuditFactory = recordAuditFactory{Factory: auditmodule.NewFactory(auditmodule.Options{})}
	options.MetadataFactory = metadatamodule.NewFactory()
	options.LifecycleFactory = lifecyclemodule.NewFactory(lifecyclemodule.OptionsFromEnvironment())
	options.ReportFactory = reportmodule.NewFactory()
	options.ConversationToolsFactory = toolsmodule.NewConversationToolFactory()
	options.AgentFactory = agentmodule.NewFactory(agentmodule.OptionsFromEnvironment())
	integrationOptions := integrationmodule.OptionsFromEnvironment()
	integrationOptions.ConnectorCatalog = connectorscatalog.Definitions
	options.IntegrationFactory = integrationmodule.NewFactory(integrationOptions)
	options.NotificationFactory = notificationmodule.NewFactory(notificationmodule.OptionsFromEnvironment())
	options.SchedulerFactory = schedulermodule.NewFactory(schedulermodule.OptionsFromEnvironment())

}

type enterpriseIdentityConfig struct {
	remote       identityremote.Config
	cookieName   string
	cookieSecure bool
}

func enterpriseIdentityFromEnvironment() enterpriseIdentityConfig {
	remote := identityremote.ConfigFromEnvironment()
	remote.TenantID = ""
	if strings.TrimSpace(remote.Audience) == "" {
		remote.Audience = "verdent-recorder"
	}
	secure := strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
	if raw := strings.TrimSpace(os.Getenv("IDENTITY_COOKIE_SECURE")); raw != "" {
		if value, err := strconv.ParseBool(raw); err == nil {
			secure = value
		}
	}
	cookieName := strings.TrimSpace(os.Getenv("IDENTITY_COOKIE_NAME"))
	if cookieName == "" {
		cookieName = "verdent_recorder_refresh"
	}
	return enterpriseIdentityConfig{remote: remote, cookieName: cookieName, cookieSecure: secure}
}

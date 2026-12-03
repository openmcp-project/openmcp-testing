package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/openmcp-project/openmcp-testing/pkg/conditions"
	"github.com/openmcp-project/openmcp-testing/pkg/setup/dns"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/e2e-framework/klient/wait"
	"sigs.k8s.io/e2e-framework/pkg/envconf"
	"sigs.k8s.io/e2e-framework/pkg/features"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/openmcp-project/controller-utils/pkg/clusters"
	discoverypkg "github.com/openmcp-project/extensibility-utils/pkg/discovery"
	discoveryv1alpha1 "github.com/openmcp-project/extensibility-utils/pkg/discovery/api/v1alpha1"
	"github.com/openmcp-project/openmcp-testing/pkg/clusterutils"
	"github.com/openmcp-project/openmcp-testing/pkg/providers"
	"github.com/stretchr/testify/require"
	ocmv1alpha1 "ocm.software/open-component-model/bindings/go/kubernetes/controller/api/v1alpha1"
)

func TestServiceProvider(t *testing.T) {
	basicProviderTest := features.New("provider test").
		Setup(dns.CreateExternalService()).
		Setup(providers.CreateMCP("test-mcp", wait.WithTimeout(2*time.Minute))).
		Setup(providers.ImportServiceProviderAPIs("serviceproviderobjects", wait.WithTimeout(time.Minute))).
		Setup(providers.ImportDomainAPIs("test-mcp", "domainobjects", wait.WithTimeout(time.Minute))).
		Assess("verify onboarding cluster objects", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			cfg, err := clusterutils.OnboardingConfig()
			if err != nil {
				t.Error(err)
				return ctx
			}
			assertDummyConfigMap(ctx, t, cfg)
			return ctx
		}).
		Assess("verify mcp cluster objects", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			cfg, err := clusterutils.MCPConfig(ctx, c, "test-mcp")
			if err != nil {
				t.Error(err)
				return ctx
			}
			assertDummyConfigMap(ctx, t, cfg)
			return ctx
		}).
		Assess("verify default gateway", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			if installErr := gatewayv1.Install(c.Client().Resources().GetScheme()); installErr != nil {
				t.Error(installErr)
			}

			gateway := &gatewayv1.Gateway{}
			gateway.SetName("default")
			gateway.SetNamespace("openmcp-system")

			if err := wait.For(conditions.Match(gateway, c, "Accepted", corev1.ConditionTrue), wait.WithTimeout(time.Minute)); err != nil {
				t.Error(err)
			}
			return ctx
		}).
		Teardown(providers.DeleteMCP("test-mcp", wait.WithTimeout(time.Minute)))
	testenv.Test(t, basicProviderTest.Feature())
}

func TestDiscovery(t *testing.T) {
	crossplaneDiscName := "sp-crossplane-crossplane"
	providersDiscName := "sp-crossplane-providers"

	discoveryTest := features.New("discovery test").
		Assess("crossplane discovery object with component and resources is created and resolvable", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			if err := ocmv1alpha1.AddToScheme(c.Client().Resources().GetScheme()); err != nil {
				t.Fatalf("register ocm scheme: %v", err)
			}

			crossplaneDisc := &ocmv1alpha1.Discovery{}
			if err := c.Client().Resources().Get(ctx, crossplaneDiscName, c.Namespace(), crossplaneDisc); err != nil {
				t.Fatalf("get discovery %s/%s: %v", c.Namespace(), crossplaneDiscName, err)
			}

			providerDisc := &ocmv1alpha1.Discovery{}
			if err := c.Client().Resources().Get(ctx, providersDiscName, c.Namespace(), providerDisc); err != nil {
				t.Fatalf("get discovery %s/%s: %v", c.Namespace(), providersDiscName, err)
			}

			res := discoverypkg.NewResolver(discoverypkg.Config{
				ServiceProvider:  "crossplane",
				Namespace:        c.Namespace(),
				BaseComponent:    "releasechannel",
				DiscoveryConfigs: map[string]discoveryv1alpha1.DiscoveryConfig{"crossplane": {}, "providers": {}},
			}, clusters.NewTestClusterFromClient("platform", c.Client().Resources().GetControllerRuntimeClient()))

			versions, err := res.ListComponentVersions(ctx, "crossplane")
			if err != nil {
				t.Fatalf("list component versions: %v", err)
			}
			require.Equal(t, []string{"v1.0.0"}, versions)

			image, err := res.AccessURL(ctx, "crossplane", discoverypkg.TypeImage, "v1.0.0")
			if err != nil {
				t.Fatalf("resolve default image access url: %v", err)
			}
			require.Equal(t, "ghcr.io/openmcp-project/crossplane/image:v1.0.0", image)

			chart, err := res.AccessURL(ctx, "crossplane", discoverypkg.TypeChart, "v1.0.0")
			if err != nil {
				t.Fatalf("resolve default chart access url: %v", err)
			}
			require.Equal(t, "ghcr.io/openmcp-project/crossplane/helmchart:v1.0.0", chart)

			providerImage, err := res.AccessURL(ctx, "providers", discoverypkg.TypeImage, "v1.4.1", discoverypkg.WithComponentLabel("provider-kubernetes"))
			require.NoError(t, err)
			require.Equal(t, "ghcr.io/crossplane-contrib/provider-kubernetes:v1.4.1", providerImage)

			return ctx
		}).
		Assess("flux discovery object with component and resources is created and resolvable", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			fluxDiscName := "sp-flux-flux"
			if err := ocmv1alpha1.AddToScheme(c.Client().Resources().GetScheme()); err != nil {
				t.Fatalf("register ocm scheme: %v", err)
			}

			fluxDisc := &ocmv1alpha1.Discovery{}
			if err := c.Client().Resources().Get(ctx, fluxDiscName, c.Namespace(), fluxDisc); err != nil {
				t.Fatalf("get discovery %s/%s: %v", c.Namespace(), fluxDiscName, err)
			}
			res := discoverypkg.NewResolver(discoverypkg.Config{
				ServiceProvider:  "flux",
				Namespace:        c.Namespace(),
				BaseComponent:    "releasechannel",
				DiscoveryConfigs: map[string]discoveryv1alpha1.DiscoveryConfig{"flux": {}},
			}, clusters.NewTestClusterFromClient("platform", c.Client().Resources().GetControllerRuntimeClient()))

			fluxImage, err := res.AccessURL(ctx, "flux", discoverypkg.TypeImage, "v2.0.0")
			require.NoError(t, err)
			require.Equal(t, "ghcr.io/openmcp-project/flux/image:v2.0.0", fluxImage)
			return ctx
		}).
		Feature()
	testenv.Test(t, discoveryTest)
}

func assertDummyConfigMap(ctx context.Context, t *testing.T, cfg *envconf.Config) {
	cm := &corev1.ConfigMap{}
	if err := cfg.Client().Resources().Get(ctx, "dummy", corev1.NamespaceDefault, cm); err != nil {
		t.Error(err)
		return
	}
	v, ok := cm.Data["foo"]
	if !ok || v != "bar" {
		t.Errorf("expected foo:bar; got: %t %v", ok, v)
	}
}

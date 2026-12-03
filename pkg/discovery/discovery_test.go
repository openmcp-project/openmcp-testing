package discovery

import (
	"context"
	"testing"

	"github.com/openmcp-project/controller-utils/pkg/clusters"
	discoveryvpkg "github.com/openmcp-project/extensibility-utils/pkg/discovery"
	discoveryv1alpha1 "github.com/openmcp-project/extensibility-utils/pkg/discovery/api/v1alpha1"
	"github.com/stretchr/testify/require"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ocmv1alpha1 "ocm.software/open-component-model/bindings/go/kubernetes/controller/api/v1alpha1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

const testNamespace = "openmcp-system"

// TestComponentResolves verifies that a ComponentInput with ImageAccessURL/ChartAccessURL set gets
// an "image" and a "helmChart" resource which can be resolved by the real extensibility-utils resolver.
func TestComponentResolves(t *testing.T) {
	ctx := context.Background()
	setup := DiscoverySetup{
		Provider: "crossplane",
		Discoveries: map[string]DiscoveryEntry{
			"crossplane": {
				Components: []ComponentInput{{
					Version:        "v1.0.0",
					ImageAccessURL: "ghcr.io/openmcp-project/crossplane-image:2.4.2",
					ChartAccessURL: "ghcr.io/openmcp-project/crossplane-chart:2.4.2",
				}},
			},
		},
	}
	setup.applyDefaults()

	cl := fakeClient(t, buildObjects(t, setup)...)
	res := discoveryvpkg.NewResolver(discoveryvpkg.Config{
		ServiceProvider:  setup.Provider,
		Namespace:        testNamespace,
		BaseComponent:    setup.BaseComponent,
		DiscoveryConfigs: configs(t, setup.Discoveries),
	}, clusters.NewTestClusterFromClient("platform", cl))

	versions, err := res.ListComponentVersions(ctx, "crossplane")
	require.NoError(t, err)
	require.Equal(t, []string{"v1.0.0"}, versions)

	image, err := res.AccessURL(ctx, "crossplane", discoveryvpkg.TypeImage, "v1.0.0")
	require.NoError(t, err)
	require.Equal(t, "ghcr.io/openmcp-project/crossplane-image:2.4.2", image)

	chart, err := res.AccessURL(ctx, "crossplane", discoveryvpkg.TypeChart, "v1.0.0")
	require.NoError(t, err)
	require.Equal(t, "ghcr.io/openmcp-project/crossplane-chart:2.4.2", chart)
}

// TestAdditionalResourcesResolve verifies that components built with additional resources
// can be resolved by the real extensibility-utils resolver.
func TestAdditionalResourcesResolve(t *testing.T) {
	ctx := context.Background()
	setup := DiscoverySetup{
		Provider: "crossplane",
		Discoveries: map[string]DiscoveryEntry{
			"providers": {
				Components: []ComponentInput{
					{
						Name:                "provider-btp",
						Version:             "v2.3.2",
						AdditionalResources: []ResourceInput{{Type: discoveryvpkg.TypeImage, URL: "ghcr.io/sap/crossplane-provider-btp:v2.3.2"}},
					},
					{
						Name:                "provider-kubernetes",
						Version:             "v1.4.1",
						AdditionalResources: []ResourceInput{{Type: discoveryvpkg.TypeImage, URL: "ghcr.io/crossplane-contrib/provider-kubernetes:v1.4.1"}},
					},
				},
			},
		},
	}
	setup.applyDefaults()

	cl := fakeClient(t, buildObjects(t, setup)...)
	res := discoveryvpkg.NewResolver(discoveryvpkg.Config{
		ServiceProvider:  setup.Provider,
		Namespace:        testNamespace,
		BaseComponent:    setup.BaseComponent,
		DiscoveryConfigs: configs(t, setup.Discoveries),
	}, clusters.NewTestClusterFromClient("platform", cl))

	// all provider versions, oldest first
	versions, err := res.ListComponentVersions(ctx, "providers")
	require.NoError(t, err)
	require.Equal(t, []string{"v1.4.1", "v2.3.2"}, versions)

	// restricted to a single component via its component label
	btp, err := res.ListComponentVersions(ctx, "providers", discoveryvpkg.WithComponentLabel("provider-btp"))
	require.NoError(t, err)
	require.Equal(t, []string{"v2.3.2"}, btp)

	// resolve a provider image URL
	url, err := res.AccessURL(ctx, "providers", discoveryvpkg.TypeImage, "v1.4.1", discoveryvpkg.WithComponentLabel("provider-kubernetes"))
	require.NoError(t, err)
	require.Equal(t, "ghcr.io/crossplane-contrib/provider-kubernetes:v1.4.1", url)
}

// TestDiscoveryWithoutComponentsIsEmpty verifies that a discovery ID with no Components
// entry yields a Discovery with no components.
func TestDiscoveryWithoutComponentsIsEmpty(t *testing.T) {
	setup := DiscoverySetup{
		Provider: "crossplane",
		Discoveries: map[string]DiscoveryEntry{
			"crossplane": {},
		},
	}
	setup.applyDefaults()

	disc, err := discoveryObject(setup, "crossplane", testNamespace)
	require.NoError(t, err)
	require.Empty(t, disc.Status.Components)
}

func buildObjects(t *testing.T, s DiscoverySetup) []client.Object {
	t.Helper()
	s.applyDefaults()
	comp, err := baseComponentObject(s, testNamespace)
	require.NoError(t, err)
	objs := []client.Object{comp}
	for _, discID := range discoveryIDs(s) {
		disc, err := discoveryObject(s, discID, testNamespace)
		require.NoError(t, err)
		objs = append(objs, disc)
	}
	return objs
}

func fakeClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	scheme := k8sruntime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, ocmv1alpha1.AddToScheme(scheme))
	return fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(objs...).
		WithStatusSubresource(&ocmv1alpha1.Discovery{}, &ocmv1alpha1.Component{}).
		Build()
}

func configs(t *testing.T, discoveries map[string]DiscoveryEntry) map[string]discoveryv1alpha1.DiscoveryConfig {
	t.Helper()
	out := make(map[string]discoveryv1alpha1.DiscoveryConfig, len(discoveries))
	for id, e := range discoveries {
		out[id] = e.Config
	}
	return out
}

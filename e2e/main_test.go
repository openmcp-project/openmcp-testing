package e2e

import (
	"flag"
	"os"
	"testing"

	discoveryvpkg "github.com/openmcp-project/extensibility-utils/pkg/discovery"
	"github.com/openmcp-project/openmcp-operator/api/clusters/v1alpha1"
	"github.com/openmcp-project/openmcp-testing/pkg/discovery"
	"github.com/openmcp-project/openmcp-testing/pkg/platformservices"
	"github.com/openmcp-project/openmcp-testing/pkg/providers"
	"github.com/openmcp-project/openmcp-testing/pkg/setup"
	"github.com/openmcp-project/openmcp-testing/pkg/setup/extensions"
	"github.com/openmcp-project/openmcp-testing/pkg/setup/extensions/fluxcd"
	"k8s.io/klog/v2"
	"sigs.k8s.io/e2e-framework/pkg/env"
	"sigs.k8s.io/e2e-framework/pkg/envconf"
)

var testenv env.Environment

func TestMain(m *testing.M) {
	initLogging()
	openmcp := setup.OpenMCPSetup{
		Namespace: "openmcp-system",
		Operator: setup.OpenMCPOperatorSetup{
			Name:         "openmcp-operator",
			Image:        "ghcr.io/openmcp-project/images/openmcp-operator:v1.3.0",
			Environment:  "debug",
			PlatformName: "platform",
			ExtraClusterPurposeMapping: []providers.ClusterPurposeMapping{
				{
					Purpose: "dns",
					Profile: "kind",
					Tenancy: v1alpha1.TENANCY_SHARED,
				},
			},
		},
		ClusterProviders: []providers.ClusterProviderSetup{
			{
				Name:  "kind",
				Image: "ghcr.io/openmcp-project/images/cluster-provider-kind:v0.6.0",
			},
		},
		ServiceProviders: []providers.ServiceProviderSetup{
			{
				Name:  "crossplane",
				Image: "ghcr.io/openmcp-project/images/service-provider-crossplane:v1.2.0",
			},
		},
		PlatformServices: []platformservices.PlatformServiceSetup{
			{
				Name:                      "gateway",
				Image:                     "ghcr.io/openmcp-project/images/platform-service-gateway:v0.0.10",
				PlatformServiceConfigsDir: "platformservice-gateway",
			},
		},
		Discovery: []discovery.DiscoverySetup{
			{
				Provider: "crossplane",
				Discoveries: map[string]discovery.DiscoveryEntry{
					"crossplane": {
						Components: []discovery.ComponentInput{{
							Version:        "v1.0.0",
							ImageAccessURL: "ghcr.io/openmcp-project/crossplane/image:v1.0.0",
							ChartAccessURL: "ghcr.io/openmcp-project/crossplane/helmchart:v1.0.0",
						}},
					},
					"providers": {
						Components: []discovery.ComponentInput{
							{
								Name:                "provider-btp",
								Version:             "v2.3.2",
								AdditionalResources: []discovery.ResourceInput{{Type: discoveryvpkg.TypeImage, URL: "ghcr.io/sap/crossplane-provider-btp:v2.3.2"}},
							},
							{
								Name:                "provider-kubernetes",
								Version:             "v1.4.1",
								AdditionalResources: []discovery.ResourceInput{{Type: discoveryvpkg.TypeImage, URL: "ghcr.io/crossplane-contrib/provider-kubernetes:v1.4.1"}},
							},
						},
					},
				},
			},
			{
				Provider: "flux",
				Discoveries: map[string]discovery.DiscoveryEntry{
					"flux": {
						Components: []discovery.ComponentInput{{
							Version:        "v2.0.0",
							ImageAccessURL: "ghcr.io/openmcp-project/flux/image:v2.0.0",
						}},
					},
				},
			},
		},
		Extensions: []extensions.Extension{
			&fluxcd.FluxCD{},
		},
	}

	testenv = env.NewWithConfig(envconf.New().WithNamespace(openmcp.Namespace))
	openmcp.Bootstrap(testenv)
	os.Exit(testenv.Run(m))
}

func initLogging() {
	klog.InitFlags(nil)
	if err := flag.Set("v", "2"); err != nil {
		panic(err)
	}
	flag.Parse()
}

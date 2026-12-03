package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
	"sigs.k8s.io/e2e-framework/klient/wait"
	"sigs.k8s.io/e2e-framework/pkg/envconf"

	discoverypkg "github.com/openmcp-project/extensibility-utils/pkg/discovery"
	discoveryv1alpha1 "github.com/openmcp-project/extensibility-utils/pkg/discovery/api/v1alpha1"
	v2 "ocm.software/open-component-model/bindings/go/descriptor/v2"
	ocmv1alpha1 "ocm.software/open-component-model/bindings/go/kubernetes/controller/api/v1alpha1"
	"ocm.software/open-component-model/bindings/go/runtime"

	"github.com/openmcp-project/openmcp-testing/pkg/resources"
)

const (
	defaultBaseComponent     = "releasechannel"
	defaultRepositoryBaseURL = "ghcr.io/openmcp-project"
	baseComponentVersion     = "v1.0.0"
	labelDomain              = "services.open-control-plane.io"
)

// ComponentInput is a single component version to seed into a Discovery.
type ComponentInput struct {
	// Name is the component name and the value stamped on the component-match label. Defaults to the discoveryID/map key of the DiscoveryEntry.
	Name string
	// Version is the component version.
	Version string
	// ImageAccessURL when set adds an "image" resource with this access URL.
	ImageAccessURL string
	// ChartAccessURL when set adds a "helmChart" resource with this access URL.
	ChartAccessURL string
	// AdditionalResources are additional resources resolvable from this component.
	AdditionalResources []ResourceInput
}

// ResourceInput is a single resource of a component.
type ResourceInput struct {
	// Name is the resource name. Defaults to the component name.
	Name string
	// Type is the OCM resource type, e.g. "image" or "helmChart".
	Type discoverypkg.ResourceIdentifier
	// URL is the OCI image reference returned as the resource's access URL.
	URL string
	// Labels are optional resource labels.
	Labels map[string]string
}

// DiscoveryEntry describes one Discovery object with its config and the components to seed into its status.components.
type DiscoveryEntry struct {
	// Config is the provider's DiscoveryConfig for this discovery ID. Used to derive the component-match label keys and selectors.
	Config discoveryv1alpha1.DiscoveryConfig
	// Components are seeded into the Discovery's status.components. Empty means a Discovery with no components.
	Components []ComponentInput
}

// DiscoverySetup describes the OCM base component and Discovery objects to pre-populate so a service providers can resolve them.
type DiscoverySetup struct {
	// Provider is the service provider name.
	Provider string
	// Discoveries maps each discovery ID to its config and components.
	Discoveries map[string]DiscoveryEntry
	// BaseComponent is the base component name referenced by every Discovery. Defaults to "releasechannel".
	BaseComponent string
	// WaitOpts are passed to wait operations during deletion.
	WaitOpts []wait.Option
}

func (s *DiscoverySetup) applyDefaults() {
	if s.BaseComponent == "" {
		s.BaseComponent = defaultBaseComponent
	}
}

// SetupDiscovery registers the OCM scheme, creates the base component and creates one Discovery object
// per discovery ID (the keys of Discoveries) with its status pre-populated.
func SetupDiscovery(ctx context.Context, c *envconf.Config, s DiscoverySetup) error {
	s.applyDefaults()
	if err := ocmv1alpha1.AddToScheme(c.Client().Resources().GetScheme()); err != nil {
		return fmt.Errorf("register ocm scheme: %w", err)
	}
	if err := createBaseComponent(ctx, c, s); err != nil {
		return fmt.Errorf("create base component %q: %w", s.BaseComponent, err)
	}
	for _, discID := range discoveryIDs(s) {
		if err := createDiscovery(ctx, c, s, discID); err != nil {
			return fmt.Errorf("create discovery %q: %w", discID, err)
		}
	}
	return nil
}

// Delete removes the Discovery objects and the base component.
func Delete(ctx context.Context, c *envconf.Config, s DiscoverySetup, opts ...wait.Option) error {
	s.applyDefaults()
	if err := ocmv1alpha1.AddToScheme(c.Client().Resources().GetScheme()); err != nil {
		return fmt.Errorf("register ocm scheme: %w", err)
	}
	for _, discID := range discoveryIDs(s) {
		ref := &ocmv1alpha1.Discovery{ObjectMeta: metav1.ObjectMeta{
			Name:      discoveryObjectName(s.Provider, discID),
			Namespace: c.Namespace(),
		}}
		if err := resources.DeleteObject(ctx, c, ref, opts...); err != nil {
			return fmt.Errorf("delete discovery %q: %w", discID, err)
		}
	}
	compRef := &ocmv1alpha1.Component{ObjectMeta: metav1.ObjectMeta{
		Name:      s.BaseComponent,
		Namespace: c.Namespace(),
	}}
	return resources.DeleteObject(ctx, c, compRef, opts...)
}

func createBaseComponent(ctx context.Context, c *envconf.Config, s DiscoverySetup) error {
	comp, err := baseComponentObject(s, c.Namespace())
	if err != nil {
		return err
	}
	desiredStatus := comp.Status
	klog.Infof("create base component: %s/%s", c.Namespace(), s.BaseComponent)
	if err := c.Client().Resources().Create(ctx, comp); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			return err
		}
		if err := c.Client().Resources().Get(ctx, s.BaseComponent, c.Namespace(), comp); err != nil {
			return err
		}
	}
	comp.Status = desiredStatus
	return c.Client().Resources().UpdateStatus(ctx, comp)
}

func baseComponentObject(s DiscoverySetup, namespace string) (*ocmv1alpha1.Component, error) {
	repoSpec, err := json.Marshal(map[string]any{"type": "OCIRepository", "baseUrl": defaultRepositoryBaseURL})
	if err != nil {
		return nil, fmt.Errorf("marshal repositorySpec: %w", err)
	}
	return &ocmv1alpha1.Component{
		ObjectMeta: metav1.ObjectMeta{Name: s.BaseComponent, Namespace: namespace},
		Spec: ocmv1alpha1.ComponentSpec{
			RepositoryRef: corev1.LocalObjectReference{Name: s.BaseComponent},
			Component:     s.BaseComponent,
			Semver:        baseComponentVersion,
			Interval:      metav1.Duration{Duration: time.Hour},
		},
		Status: ocmv1alpha1.ComponentStatus{
			Component: ocmv1alpha1.ComponentInfo{
				RepositorySpec: &apiextensionsv1.JSON{Raw: repoSpec},
				Component:      s.BaseComponent,
				Version:        baseComponentVersion,
			},
		},
	}, nil
}

func discoveryIDs(s DiscoverySetup) []string {
	ids := make([]string, 0, len(s.Discoveries))
	for id := range s.Discoveries {
		ids = append(ids, id)
	}
	return ids
}

func createDiscovery(ctx context.Context, c *envconf.Config, s DiscoverySetup, discID string) error {
	disc, err := discoveryObject(s, discID, c.Namespace())
	if err != nil {
		return err
	}
	desiredStatus := disc.Status
	klog.Infof("create discovery: %s/%s", c.Namespace(), disc.Name)
	if err := c.Client().Resources().Create(ctx, disc); err != nil {
		return err
	}
	desiredStatus.ObservedGeneration = disc.GetGeneration()
	disc.Status = desiredStatus
	return c.Client().Resources().UpdateStatus(ctx, disc)
}

func discoveryObject(s DiscoverySetup, discID string, namespace string) (*ocmv1alpha1.Discovery, error) {
	discEntry := s.Discoveries[discID]
	spec := ocmv1alpha1.DiscoverySpec{
		ComponentRef:      corev1.LocalObjectReference{Name: s.BaseComponent},
		ComponentSelector: defaultComponentSelector(s.Provider, discID),
	}
	if sc := discEntry.Config.SelectorConfig; sc != nil {
		if sc.ComponentSelector != nil {
			spec.ComponentSelector = sc.ComponentSelector
		}
		spec.ResourceSelector = sc.ResourceSelector
	}
	components, err := buildComponents(s, discID, discEntry.Components)
	if err != nil {
		return nil, err
	}
	disc := &ocmv1alpha1.Discovery{
		ObjectMeta: metav1.ObjectMeta{
			Name:      discoveryObjectName(s.Provider, discID),
			Namespace: namespace,
		},
		Spec: spec,
	}
	disc.Status.Components = components
	meta.SetStatusCondition(&disc.Status.Conditions, metav1.Condition{
		Type:    "Ready",
		Status:  metav1.ConditionTrue,
		Reason:  "DiscoveryReady",
		Message: "discovery populated by openmcp-testing",
	})
	return disc, nil
}

func buildComponents(s DiscoverySetup, discID string, inputs []ComponentInput) ([]apiextensionsv1.JSON, error) {
	matchKey := componentMatchKey(s, discID)
	out := make([]apiextensionsv1.JSON, 0, len(inputs))
	for _, in := range inputs {
		if in.Version == "" {
			return nil, fmt.Errorf("component for discovery %q requires a version", discID)
		}
		name := in.Name
		if name == "" {
			name = discID
		}
		desc, err := buildDescriptor(s, discID, matchKey, name, in)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(desc)
		if err != nil {
			return nil, fmt.Errorf("marshal descriptor %q: %w", name, err)
		}
		out = append(out, apiextensionsv1.JSON{Raw: raw})
	}
	return out, nil
}

func componentResources(in ComponentInput) []ResourceInput {
	var res []ResourceInput
	if in.ImageAccessURL != "" {
		res = append(res, ResourceInput{
			Name: string(discoverypkg.TypeImage),
			Type: discoverypkg.TypeImage,
			URL:  in.ImageAccessURL,
		})
	}
	if in.ChartAccessURL != "" {
		res = append(res, ResourceInput{
			Name: string(discoverypkg.TypeChart),
			Type: discoverypkg.TypeChart,
			URL:  in.ChartAccessURL,
		})
	}
	return append(res, in.AdditionalResources...)
}

func buildDescriptor(s DiscoverySetup, discID, matchKey, name string, in ComponentInput) (v2.Descriptor, error) {
	typeLabel, err := stringLabel(componentTypeKey(s.Provider), discID)
	if err != nil {
		return v2.Descriptor{}, err
	}
	matchLabel, err := stringLabel(matchKey, name)
	if err != nil {
		return v2.Descriptor{}, err
	}
	resInputs := componentResources(in)
	res := make([]v2.Resource, 0, len(resInputs))
	for _, r := range resInputs {
		rname := r.Name
		if rname == "" {
			rname = name
		}
		access, err := ociImageAccess(r.URL)
		if err != nil {
			return v2.Descriptor{}, err
		}
		labels, err := stringLabels(r.Labels)
		if err != nil {
			return v2.Descriptor{}, err
		}
		res = append(res, v2.Resource{
			ElementMeta: v2.ElementMeta{ObjectMeta: v2.ObjectMeta{Name: rname, Version: in.Version, Labels: labels}},
			Type:        string(r.Type),
			Access:      access,
		})
	}
	return v2.Descriptor{
		Meta: v2.Meta{Version: "v2"},
		Component: v2.Component{
			ComponentMeta: v2.ComponentMeta{ObjectMeta: v2.ObjectMeta{
				Name:    name,
				Version: in.Version,
				Labels:  []v2.Label{typeLabel, matchLabel},
			}},
			Resources: res,
		},
	}, nil
}

func ociImageAccess(url string) (*runtime.Raw, error) {
	data, err := json.Marshal(map[string]string{"type": "OCIImage", "imageReference": url})
	if err != nil {
		return nil, err
	}
	return &runtime.Raw{
		Type: runtime.NewUnversionedType("OCIImage"),
		Data: data,
	}, nil
}

func stringLabel(key, value string) (v2.Label, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return v2.Label{}, err
	}
	return v2.Label{Name: key, Value: raw}, nil
}

func stringLabels(m map[string]string) ([]v2.Label, error) {
	if len(m) == 0 {
		return nil, nil
	}
	labels := make([]v2.Label, 0, len(m))
	for k, v := range m {
		l, err := stringLabel(k, v)
		if err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}
	return labels, nil
}

func componentTypeKey(provider string) string {
	return fmt.Sprintf("%s.%s/componentType", provider, labelDomain)
}

func defaultComponentMatchKey(provider string) string {
	return fmt.Sprintf("%s.%s/component", provider, labelDomain)
}

func componentMatchKey(s DiscoverySetup, discID string) string {
	if key := s.Discoveries[discID].Config.ComponentMatchLabelKey; key != "" {
		return key
	}
	return defaultComponentMatchKey(s.Provider)
}

func defaultComponentSelector(provider, discID string) *ocmv1alpha1.Selector {
	return &ocmv1alpha1.Selector{MatchLabels: map[string]string{componentTypeKey(provider): discID}}
}

func discoveryObjectName(provider, discID string) string {
	return fmt.Sprintf("sp-%s-%s", provider, discID)
}

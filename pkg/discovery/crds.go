package discovery

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/klog/v2"
	"sigs.k8s.io/e2e-framework/klient/decoder"
	"sigs.k8s.io/e2e-framework/klient/k8s"
	"sigs.k8s.io/e2e-framework/klient/wait"
	"sigs.k8s.io/e2e-framework/klient/wait/conditions"
	"sigs.k8s.io/e2e-framework/pkg/envconf"
)

const (
	// renovate: datasource=github-releases depName=open-component-model/open-component-model
	ocmVersion    = "v0.25.0"
	ocmCRDBaseURL = "https://raw.githubusercontent.com/open-component-model/open-component-model/refs/tags/" + ocmVersion + "/bindings/go/kubernetes/controller/config/crd/bases"
)

var ocmCRDURLs = []string{
	ocmCRDBaseURL + "/delivery.ocm.software_components.yaml",
	ocmCRDBaseURL + "/delivery.ocm.software_discoveries.yaml",
}

// InstallOCMCRDs fetches the OCM Component and Discovery CRDs at the pinned version and applies them, waiting until each is established.
func InstallOCMCRDs(ctx context.Context, c *envconf.Config, opts ...wait.Option) error {
	if err := apiextensionsv1.AddToScheme(c.Client().Resources().GetScheme()); err != nil {
		return fmt.Errorf("register apiextensions scheme: %w", err)
	}
	for _, url := range ocmCRDURLs {
		if err := installCRDFromURL(ctx, c, url, opts...); err != nil {
			return fmt.Errorf("install crd %s: %w", url, err)
		}
	}
	return nil
}

func installCRDFromURL(ctx context.Context, c *envconf.Config, url string, opts ...wait.Option) error {
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}
	manifest, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	crd := &apiextensionsv1.CustomResourceDefinition{}
	if err := decoder.Decode(bytes.NewReader(manifest), crd); err != nil {
		return fmt.Errorf("decode crd: %w", err)
	}
	klog.Infof("install ocm crd: %s", crd.GetName())
	if err := decoder.CreateIgnoreAlreadyExists(c.Client().Resources())(ctx, crd); err != nil {
		return err
	}
	return wait.For(conditions.New(c.Client().Resources()).ResourceMatch(crd, crdEstablished), opts...)
}

func crdEstablished(object k8s.Object) bool {
	crd, ok := object.(*apiextensionsv1.CustomResourceDefinition)
	if !ok {
		return false
	}
	for _, cond := range crd.Status.Conditions {
		if cond.Type == apiextensionsv1.Established && cond.Status == apiextensionsv1.ConditionTrue {
			return true
		}
	}
	return false
}

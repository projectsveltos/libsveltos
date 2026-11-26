/*
Copyright 2026. projectsveltos.io. All rights reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package clusterproxy_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/clusterproxy"
)

var _ = Describe("WorkloadIdentity scope of OIDC secret and allowed hosts", func() {
	const (
		scopeNS          = "tenant-a"
		otherNS          = "tenant-b"
		scopeClusterName = "scope-test-cluster"
		//nolint:gosec // test fixture name, not a credential
		scopeSecretName = "oidc-creds"
		tokenResponse   = `{"access_token":"test-access-token","token_type":"Bearer","expires_in":3600}`
		// tokenServerHost is the host of the httptest token server.
		tokenServerHost = "127.0.0.1"
		exampleDomain   = "example.com"
		apiHost         = "api.example.com"
	)

	var tokenRequests atomic.Int32
	var tokenServer *httptest.Server

	AfterEach(func() {
		clusterproxy.SetWorkloadIdentityAllowedHosts(nil)
		clusterproxy.SetOIDCSecretSameNamespaceOnly(false)
		clusterproxy.EvictWorkloadIdentityCache(scopeNS, scopeClusterName)
		if tokenServer != nil {
			tokenServer.Close()
			tokenServer = nil
		}
	})

	startTokenServer := func() {
		tokenRequests.Store(0)
		tokenServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			tokenRequests.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(tokenResponse))
		}))
	}

	credentialsSecret := func(namespace string) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: scopeSecretName},
			Data: map[string][]byte{
				"client_id":     []byte("test-client-id"),
				"client_secret": []byte("test-client-secret"),
			},
		}
	}

	oidcCluster := func(endpoint string, secretRef corev1.SecretReference) *libsveltosv1beta1.SveltosCluster {
		return &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{Namespace: scopeNS, Name: scopeClusterName},
			Spec: libsveltosv1beta1.SveltosClusterSpec{
				WorkloadIdentity: &libsveltosv1beta1.WorkloadIdentityConfig{
					Provider: libsveltosv1beta1.WorkloadIdentityProviderOIDC,
					Endpoint: endpoint,
					OIDC: &libsveltosv1beta1.OIDCWorkloadIdentityConfig{
						TokenURL:  tokenServer.URL,
						SecretRef: secretRef,
					},
				},
			},
		}
	}

	getRestConfig := func(objects ...client.Object) (*rest.Config, error) {
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
		return clusterproxy.GetSveltosKubernetesRestConfig(ctx, logr.Discard(), c, scopeNS, scopeClusterName)
	}

	It("reads an OIDC credentials Secret from another namespace by default", func() {
		startTokenServer()

		cluster := oidcCluster(wiTestEndpoint, corev1.SecretReference{Name: scopeSecretName, Namespace: otherNS})

		got, err := getRestConfig(cluster, credentialsSecret(otherNS))
		Expect(err).To(BeNil())
		Expect(got.BearerToken).To(Equal("test-access-token"))
		Expect(tokenRequests.Load()).To(Equal(int32(1)))
	})

	It("refuses an OIDC credentials Secret in another namespace when same namespace is enforced "+
		"and sends nothing to the token URL", func() {

		startTokenServer()
		clusterproxy.SetOIDCSecretSameNamespaceOnly(true)

		cluster := oidcCluster(wiTestEndpoint, corev1.SecretReference{Name: scopeSecretName, Namespace: otherNS})

		// The Secret exists and has valid keys: only its namespace must make it unreadable.
		got, err := getRestConfig(cluster, credentialsSecret(otherNS))
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring("must be in the SveltosCluster namespace"))
		Expect(got).To(BeNil())
		Expect(tokenRequests.Load()).To(BeZero())
	})

	It("accepts an OIDC credentials Secret in the cluster's own namespace when same namespace is enforced", func() {
		startTokenServer()
		clusterproxy.SetOIDCSecretSameNamespaceOnly(true)

		cluster := oidcCluster(wiTestEndpoint, corev1.SecretReference{Name: scopeSecretName, Namespace: scopeNS})

		got, err := getRestConfig(cluster, credentialsSecret(scopeNS))
		Expect(err).To(BeNil())
		Expect(got.BearerToken).To(Equal("test-access-token"))
		Expect(tokenRequests.Load()).To(Equal(int32(1)))
	})

	It("does not restrict hosts when no allow-list is set", func() {
		startTokenServer()

		cluster := oidcCluster("https://anywhere.example.org", corev1.SecretReference{Name: scopeSecretName})

		got, err := getRestConfig(cluster, credentialsSecret(scopeNS))
		Expect(err).To(BeNil())
		Expect(got.Host).To(Equal("https://anywhere.example.org"))
	})

	It("refuses an endpoint that is not in the allow-list before any token is requested", func() {
		startTokenServer()
		// 127.0.0.1 is allowed (the token server) so that only the endpoint is at fault.
		clusterproxy.SetWorkloadIdentityAllowedHosts([]string{tokenServerHost, apiHost})

		cluster := oidcCluster("https://attacker.example.org", corev1.SecretReference{Name: scopeSecretName})

		got, err := getRestConfig(cluster, credentialsSecret(scopeNS))
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring("workloadIdentity.endpoint"))
		Expect(got).To(BeNil())
		Expect(tokenRequests.Load()).To(BeZero())
	})

	It("refuses an OIDC token URL that is not in the allow-list", func() {
		startTokenServer()
		// The token server runs on 127.0.0.1, which is deliberately not allowed.
		clusterproxy.SetWorkloadIdentityAllowedHosts([]string{apiHost, exampleDomain})

		cluster := oidcCluster(wiTestEndpoint, corev1.SecretReference{Name: scopeSecretName})

		got, err := getRestConfig(cluster, credentialsSecret(scopeNS))
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring("workloadIdentity.oidc.tokenURL"))
		Expect(got).To(BeNil())
		Expect(tokenRequests.Load()).To(BeZero())
	})

	It("accepts an endpoint and token URL that are in the allow-list", func() {
		startTokenServer()
		clusterproxy.SetWorkloadIdentityAllowedHosts([]string{"EXAMPLE.com", tokenServerHost})

		cluster := oidcCluster(wiTestEndpoint, corev1.SecretReference{Name: scopeSecretName})

		got, err := getRestConfig(cluster, credentialsSecret(scopeNS))
		Expect(err).To(BeNil())
		Expect(got.Host).To(Equal(wiTestEndpoint))
	})

	It("matches a wildcard entry against subdomains only", func() {
		startTokenServer()
		clusterproxy.SetWorkloadIdentityAllowedHosts([]string{"*.example.com", tokenServerHost})

		allowed := oidcCluster("https://api.example.com:6443", corev1.SecretReference{Name: scopeSecretName})
		_, err := getRestConfig(allowed, credentialsSecret(scopeNS))
		Expect(err).To(BeNil())
		clusterproxy.EvictWorkloadIdentityCache(scopeNS, scopeClusterName)

		// Neither the bare domain nor a host that merely ends with the same text matches.
		for _, endpoint := range []string{"https://example.com", "https://notexample.com"} {
			refused := oidcCluster(endpoint, corev1.SecretReference{Name: scopeSecretName})
			_, err = getRestConfig(refused, credentialsSecret(scopeNS))
			Expect(err).ToNot(BeNil(), endpoint)
		}
	})

	It("matches host and port entries on that exact port", func() {
		startTokenServer()
		clusterproxy.SetWorkloadIdentityAllowedHosts([]string{"api.example.com:6443", tokenServerHost})

		allowed := oidcCluster("https://api.example.com:6443", corev1.SecretReference{Name: scopeSecretName})
		_, err := getRestConfig(allowed, credentialsSecret(scopeNS))
		Expect(err).To(BeNil())
		clusterproxy.EvictWorkloadIdentityCache(scopeNS, scopeClusterName)

		refused := oidcCluster("https://api.example.com:8443", corev1.SecretReference{Name: scopeSecretName})
		_, err = getRestConfig(refused, credentialsSecret(scopeNS))
		Expect(err).ToNot(BeNil())
	})

	It("refuses an endpoint that is not a URL with a host", func() {
		startTokenServer()
		clusterproxy.SetWorkloadIdentityAllowedHosts([]string{exampleDomain, tokenServerHost})

		cluster := oidcCluster("not-a-url", corev1.SecretReference{Name: scopeSecretName})

		_, err := getRestConfig(cluster, credentialsSecret(scopeNS))
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring("not a valid URL"))
	})

	It("refuses a cloud provider endpoint that is not in the allow-list, even when a config is cached", func() {
		clusterproxy.SetWorkloadIdentityAllowedHosts([]string{"api.example.com"})

		wi := &libsveltosv1beta1.WorkloadIdentityConfig{
			Provider: libsveltosv1beta1.WorkloadIdentityProviderGCP,
			Endpoint: "https://attacker.example.org",
			GCP: &libsveltosv1beta1.GCPWorkloadIdentityConfig{
				ProjectID:   wiTestGCPProjectID,
				ClusterName: wiTestGCPCluster,
				Location:    wiTestGCPLocation,
			},
		}
		cluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{Namespace: scopeNS, Name: scopeClusterName},
			Spec:       libsveltosv1beta1.SveltosClusterSpec{WorkloadIdentity: wi},
		}

		// A valid, unexpired entry for exactly this spec: the allow-list must still win.
		clusterproxy.StoreTestWiCache(scopeNS, scopeClusterName,
			&rest.Config{Host: wi.Endpoint, BearerToken: "cached-token"}, time.Now().Add(time.Hour), wi)

		got, err := getRestConfig(cluster)
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring("workloadIdentity.endpoint"))
		Expect(got).To(BeNil())
	})
})

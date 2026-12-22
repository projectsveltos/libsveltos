/*
Copyright 2024. projectsveltos.io. All rights reserved.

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

package clustercache_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2/textlogger"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/clustercache"
	"github.com/projectsveltos/libsveltos/lib/k8s_utils"
)

const (
	sveltosKubeconfigPostfix = "-sveltos-kubeconfig"
	kubeconfigSecretDataKey  = "value"

	widgetCRDTemplate = `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.%s
spec:
  group: %s
  scope: Cluster
  names:
    kind: Widget
    listKind: WidgetList
    plural: widgets
    singular: widget
  versions:
  - name: v1
    served: true
    storage: true
    schema:
      openAPIV3Schema:
        type: object
        x-kubernetes-preserve-unknown-fields: true
`
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

var _ = Describe("Clustercache", func() {
	var logger logr.Logger
	var cluster *libsveltosv1beta1.SveltosCluster

	BeforeEach(func() {
		logger = textlogger.NewLogger(textlogger.NewConfig())
		cluster = &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "cache" + randomString(),
				Namespace: "cache" + randomString(),
			},
		}
	})

	It("GetKubernetesRestConfig stores in memory first time. RemoveCluster removes any entry associated to cluster",
		func() {
			secret := createClusterResources(cluster)

			cacheMgr := clustercache.GetManager()
			_, err := cacheMgr.GetKubernetesRestConfig(context.TODO(), testEnv.Client, cluster.Namespace,
				cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
			Expect(err).To(BeNil())

			clusterObj := &corev1.ObjectReference{
				Namespace:  cluster.Namespace,
				Name:       cluster.Name,
				Kind:       libsveltosv1beta1.SveltosClusterKind,
				APIVersion: libsveltosv1beta1.GroupVersion.String(),
			}
			Expect(cacheMgr.GetConfigFromMap(clusterObj)).ToNot(BeNil())

			storedSecret := cacheMgr.GetSecretForCluster(clusterObj)
			Expect(storedSecret).ToNot(BeNil())
			Expect(storedSecret.Namespace).To(Equal(secret.Namespace))
			Expect(storedSecret.Name).To(Equal(secret.Name))

			secretObj := &corev1.ObjectReference{
				Namespace:  secret.Namespace,
				Name:       secret.Name,
				Kind:       testKindSecret,
				APIVersion: corev1.SchemeGroupVersion.String(),
			}
			storedCluster := cacheMgr.GetClusterFromSecret(secretObj)
			Expect(storedCluster).ToNot(BeNil())
			Expect(storedCluster.Namespace).To(Equal(cluster.Namespace))
			Expect(storedCluster.Name).To(Equal(cluster.Name))

			cacheMgr.RemoveCluster(cluster.Namespace, clusterObj.Name, libsveltosv1beta1.ClusterTypeSveltos)
			Expect(cacheMgr.GetConfigFromMap(clusterObj)).To(BeNil())
			Expect(cacheMgr.GetSecretForCluster(clusterObj)).To(BeNil())
			Expect(cacheMgr.GetClusterFromSecret(secretObj)).To(BeNil())
		})

	It("RemoveSecret removes entries for all clusters using the modified secret", func() {
		secret := createClusterResources(cluster)

		cacheMgr := clustercache.GetManager()
		_, err := cacheMgr.GetKubernetesRestConfig(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())

		clusterObj := &corev1.ObjectReference{
			Namespace:  cluster.Namespace,
			Name:       cluster.Name,
			Kind:       libsveltosv1beta1.SveltosClusterKind,
			APIVersion: libsveltosv1beta1.GroupVersion.String(),
		}
		Expect(cacheMgr.GetConfigFromMap(clusterObj)).ToNot(BeNil())

		secretObj := &corev1.ObjectReference{
			Namespace:  secret.Namespace,
			Name:       secret.Name,
			Kind:       testKindSecret,
			APIVersion: corev1.SchemeGroupVersion.String(),
		}
		cacheMgr.RemoveSecret(secretObj)
		Expect(cacheMgr.GetConfigFromMap(clusterObj)).To(BeNil())
	})

	It("InvalidateOnAuthError is a no-op and returns false when err is nil", func() {
		createClusterResources(cluster)

		cacheMgr := clustercache.GetManager()
		_, err := cacheMgr.GetKubernetesRestConfig(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())

		clusterObj := &corev1.ObjectReference{
			Namespace:  cluster.Namespace,
			Name:       cluster.Name,
			Kind:       libsveltosv1beta1.SveltosClusterKind,
			APIVersion: libsveltosv1beta1.GroupVersion.String(),
		}

		Expect(cacheMgr.InvalidateOnAuthError(cluster.Namespace, cluster.Name,
			libsveltosv1beta1.ClusterTypeSveltos, nil)).To(BeFalse())
		Expect(cacheMgr.GetConfigFromMap(clusterObj)).ToNot(BeNil())
	})

	It("InvalidateOnAuthError is a no-op and returns false for errors that are not Unauthorized/Forbidden", func() {
		createClusterResources(cluster)

		cacheMgr := clustercache.GetManager()
		_, err := cacheMgr.GetKubernetesRestConfig(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())

		clusterObj := &corev1.ObjectReference{
			Namespace:  cluster.Namespace,
			Name:       cluster.Name,
			Kind:       libsveltosv1beta1.SveltosClusterKind,
			APIVersion: libsveltosv1beta1.GroupVersion.String(),
		}

		notFoundErr := apierrors.NewNotFound(corev1.Resource("secrets"), "foo")
		Expect(cacheMgr.InvalidateOnAuthError(cluster.Namespace, cluster.Name,
			libsveltosv1beta1.ClusterTypeSveltos, notFoundErr)).To(BeFalse())
		Expect(cacheMgr.GetConfigFromMap(clusterObj)).ToNot(BeNil())
	})

	It("InvalidateOnAuthError evicts the cache and returns true on Unauthorized", func() {
		createClusterResources(cluster)

		cacheMgr := clustercache.GetManager()
		_, err := cacheMgr.GetKubernetesRestConfig(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())

		clusterObj := &corev1.ObjectReference{
			Namespace:  cluster.Namespace,
			Name:       cluster.Name,
			Kind:       libsveltosv1beta1.SveltosClusterKind,
			APIVersion: libsveltosv1beta1.GroupVersion.String(),
		}
		Expect(cacheMgr.GetConfigFromMap(clusterObj)).ToNot(BeNil())

		unauthorizedErr := apierrors.NewUnauthorized("credentials rejected")
		Expect(cacheMgr.InvalidateOnAuthError(cluster.Namespace, cluster.Name,
			libsveltosv1beta1.ClusterTypeSveltos, unauthorizedErr)).To(BeTrue())
		Expect(cacheMgr.GetConfigFromMap(clusterObj)).To(BeNil())
	})

	It("InvalidateOnAuthError evicts the cache and returns true on Forbidden", func() {
		createClusterResources(cluster)

		cacheMgr := clustercache.GetManager()
		_, err := cacheMgr.GetKubernetesRestConfig(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())

		clusterObj := &corev1.ObjectReference{
			Namespace:  cluster.Namespace,
			Name:       cluster.Name,
			Kind:       libsveltosv1beta1.SveltosClusterKind,
			APIVersion: libsveltosv1beta1.GroupVersion.String(),
		}
		Expect(cacheMgr.GetConfigFromMap(clusterObj)).ToNot(BeNil())

		forbiddenErr := apierrors.NewForbidden(corev1.Resource("secrets"), "foo", nil)
		Expect(cacheMgr.InvalidateOnAuthError(cluster.Namespace, cluster.Name,
			libsveltosv1beta1.ClusterTypeSveltos, forbiddenErr)).To(BeTrue())
		Expect(cacheMgr.GetConfigFromMap(clusterObj)).To(BeNil())
	})

	It("self-evicts the cache when a request through the returned config gets a 401, with no explicit InvalidateOnAuthError call",
		func() {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer server.Close()

			createClusterResourcesWithServer(cluster, server.URL)

			cacheMgr := clustercache.GetManager()
			restConfig, err := cacheMgr.GetKubernetesRestConfig(context.TODO(), testEnv.Client, cluster.Namespace,
				cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
			Expect(err).To(BeNil())
			Expect(restConfig).ToNot(BeNil())

			clusterObj := &corev1.ObjectReference{
				Namespace:  cluster.Namespace,
				Name:       cluster.Name,
				Kind:       libsveltosv1beta1.SveltosClusterKind,
				APIVersion: libsveltosv1beta1.GroupVersion.String(),
			}
			Expect(cacheMgr.GetConfigFromMap(clusterObj)).ToNot(BeNil())

			// Issue one request through the returned config. The mock server always answers 401 -
			// nothing here calls InvalidateOnAuthError; eviction must happen as a side effect of
			// the transport wrapping GetKubernetesRestConfig installed.
			httpClient, err := rest.HTTPClientFor(restConfig)
			Expect(err).To(BeNil())
			resp, err := httpClient.Get(server.URL + "/api")
			Expect(err).To(BeNil())
			Expect(resp.StatusCode).To(Equal(http.StatusUnauthorized))
			Expect(resp.Body.Close()).To(Succeed())

			Expect(cacheMgr.GetConfigFromMap(clusterObj)).To(BeNil())
		})

	It("does not evict the cache when requests through the returned config succeed", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		createClusterResourcesWithServer(cluster, server.URL)

		cacheMgr := clustercache.GetManager()
		restConfig, err := cacheMgr.GetKubernetesRestConfig(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())
		Expect(restConfig).ToNot(BeNil())

		httpClient, err := rest.HTTPClientFor(restConfig)
		Expect(err).To(BeNil())
		resp, err := httpClient.Get(server.URL + "/api")
		Expect(err).To(BeNil())
		Expect(resp.StatusCode).To(Equal(http.StatusOK))
		Expect(resp.Body.Close()).To(Succeed())

		clusterObj := &corev1.ObjectReference{
			Namespace:  cluster.Namespace,
			Name:       cluster.Name,
			Kind:       libsveltosv1beta1.SveltosClusterKind,
			APIVersion: libsveltosv1beta1.GroupVersion.String(),
		}
		Expect(cacheMgr.GetConfigFromMap(clusterObj)).ToNot(BeNil())
	})

	Context("SetTransportWrapper", func() {
		AfterEach(func() {
			clustercache.SetTransportWrapper(nil)
		})

		getConfig := func(serverURL string) *rest.Config {
			createClusterResourcesWithServer(cluster, serverURL)
			restConfig, err := clustercache.GetManager().GetKubernetesRestConfig(context.TODO(), testEnv.Client,
				cluster.Namespace, cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
			Expect(err).To(BeNil())
			Expect(restConfig).ToNot(BeNil())
			return restConfig
		}

		get := func(restConfig *rest.Config, url string) int {
			httpClient, err := rest.HTTPClientFor(restConfig)
			Expect(err).To(BeNil())
			resp, err := httpClient.Get(url + "/api")
			Expect(err).To(BeNil())
			Expect(resp.Body.Close()).To(Succeed())
			return resp.StatusCode
		}

		It("applies the registered wrapper to requests made through the returned config", func() {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			var requests atomic.Int32
			clustercache.SetTransportWrapper(func(rt http.RoundTripper) http.RoundTripper {
				return roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					requests.Add(1)
					return rt.RoundTrip(req)
				})
			})

			restConfig := getConfig(server.URL)
			Expect(get(restConfig, server.URL)).To(Equal(http.StatusOK))
			Expect(requests.Load()).To(Equal(int32(1)))
		})

		It("does not change anything when no wrapper is registered", func() {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			restConfig := getConfig(server.URL)
			Expect(get(restConfig, server.URL)).To(Equal(http.StatusOK))
		})

		It("still evicts the cache on a 401 when a wrapper is registered", func() {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer server.Close()

			var statuses []int
			var mux sync.Mutex
			clustercache.SetTransportWrapper(func(rt http.RoundTripper) http.RoundTripper {
				return roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					resp, err := rt.RoundTrip(req)
					if resp != nil {
						mux.Lock()
						statuses = append(statuses, resp.StatusCode)
						mux.Unlock()
					}
					return resp, err
				})
			})

			restConfig := getConfig(server.URL)
			clusterObj := &corev1.ObjectReference{
				Namespace:  cluster.Namespace,
				Name:       cluster.Name,
				Kind:       libsveltosv1beta1.SveltosClusterKind,
				APIVersion: libsveltosv1beta1.GroupVersion.String(),
			}
			Expect(clustercache.GetManager().GetConfigFromMap(clusterObj)).ToNot(BeNil())

			Expect(get(restConfig, server.URL)).To(Equal(http.StatusUnauthorized))

			mux.Lock()
			Expect(statuses).To(Equal([]int{http.StatusUnauthorized}))
			mux.Unlock()
			Expect(clustercache.GetManager().GetConfigFromMap(clusterObj)).To(BeNil())
		})
	})

	It("GetKubernetesClient returns the cached client until the cluster is removed", func() {
		createClusterResources(cluster)

		cacheMgr := clustercache.GetManager()
		first, err := cacheMgr.GetKubernetesClient(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())
		Expect(first).ToNot(BeNil())

		second, err := cacheMgr.GetKubernetesClient(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())
		Expect(second).To(BeIdenticalTo(first))

		cacheMgr.RemoveCluster(cluster.Namespace, cluster.Name, libsveltosv1beta1.ClusterTypeSveltos)

		third, err := cacheMgr.GetKubernetesClient(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())
		Expect(third).ToNot(BeIdenticalTo(first))
	})

	It("GetKubernetesClient cached client resolves a kind whose CRD was installed after its first use", func() {
		createClusterResources(cluster)

		cacheMgr := clustercache.GetManager()
		remoteClient, err := cacheMgr.GetKubernetesClient(context.TODO(), testEnv.Client, cluster.Namespace,
			cluster.Name, "", "", libsveltosv1beta1.ClusterTypeSveltos, logger)
		Expect(err).To(BeNil())
		Expect(remoteClient.List(context.TODO(), &corev1.NamespaceList{})).To(Succeed())

		group := randomString() + ".example.com"
		crd, err := k8s_utils.GetUnstructured([]byte(fmt.Sprintf(widgetCRDTemplate, group, group)))
		Expect(err).To(BeNil())
		Expect(testEnv.Create(context.TODO(), crd)).To(Succeed())

		widget := &unstructured.Unstructured{}
		widget.SetAPIVersion(group + "/v1")
		widget.SetKind("Widget")
		widget.SetName(randomString())
		Eventually(func() error {
			return remoteClient.Create(context.TODO(), widget)
		}, 20*time.Second, time.Second).Should(Succeed())
	})
})

func createClusterResources(cluster *libsveltosv1beta1.SveltosCluster) *corev1.Secret {
	By("Create the cluster's namespace")
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: cluster.Namespace,
		},
	}

	By("Create the secret with cluster kubeconfig")
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: cluster.Namespace,
			Name:      cluster.Name + sveltosKubeconfigPostfix,
		},
		Data: map[string][]byte{
			kubeconfigSecretDataKey: testEnv.Kubeconfig,
		},
	}

	Expect(testEnv.Create(context.TODO(), ns)).To(Succeed())
	Expect(waitForObject(context.TODO(), testEnv.Client, ns)).To(Succeed())

	Expect(testEnv.Create(context.TODO(), cluster)).To(Succeed())
	Expect(testEnv.Create(context.TODO(), secret)).To(Succeed())

	Expect(waitForObject(context.TODO(), testEnv.Client, cluster)).To(Succeed())
	Expect(waitForObject(context.TODO(), testEnv.Client, secret)).To(Succeed())
	return secret
}

// createClusterResourcesWithServer is createClusterResources, but the Secret holds a kubeconfig
// pointing at serverURL (an httptest server) instead of testEnv's own API server. For tests that
// need to control what a request through the resulting rest.Config gets back.
func createClusterResourcesWithServer(cluster *libsveltosv1beta1.SveltosCluster, serverURL string) {
	By("Create the cluster's namespace")
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: cluster.Namespace,
		},
	}

	kubeconfig := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- cluster:
    server: %s
  name: test
contexts:
- context:
    cluster: test
    user: test
  name: test
current-context: test
users:
- name: test
  user:
    token: fake-token
`, serverURL)

	By("Create the secret with a kubeconfig pointing at the test server")
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: cluster.Namespace,
			Name:      cluster.Name + sveltosKubeconfigPostfix,
		},
		Data: map[string][]byte{
			kubeconfigSecretDataKey: []byte(kubeconfig),
		},
	}

	Expect(testEnv.Create(context.TODO(), ns)).To(Succeed())
	Expect(waitForObject(context.TODO(), testEnv.Client, ns)).To(Succeed())

	Expect(testEnv.Create(context.TODO(), cluster)).To(Succeed())
	Expect(testEnv.Create(context.TODO(), secret)).To(Succeed())

	Expect(waitForObject(context.TODO(), testEnv.Client, cluster)).To(Succeed())
	Expect(waitForObject(context.TODO(), testEnv.Client, secret)).To(Succeed())
}

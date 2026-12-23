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

package clustercache

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	memory "k8s.io/client-go/discovery/cached"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"k8s.io/klog/v2/textlogger"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/util/secret"
	"sigs.k8s.io/controller-runtime/pkg/client"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/clusterproxy"
	"github.com/projectsveltos/libsveltos/lib/k8s_utils"
	logs "github.com/projectsveltos/libsveltos/lib/logsettings"
	libsveltosset "github.com/projectsveltos/libsveltos/lib/set"
)

var (
	managerInstance *clusterCache
	lock            = &sync.Mutex{}

	transportWrapper atomic.Pointer[TransportWrapper]
)

// TransportWrapper wraps the http.RoundTripper of the rest.Config handed out by GetKubernetesRestConfig.
type TransportWrapper func(rt http.RoundTripper) http.RoundTripper

// SetTransportWrapper registers a function applied to the transport of every managed cluster
// rest.Config handed out by GetKubernetesRestConfig (and of the clients GetKubernetesClient builds
// from it). It lets a binary add behavior such as tracing or metrics to all requests sent to managed
// clusters without touching each call site.
//
// The wrapper sits between the base transport and the one evicting the cache on 401/403, so it sees
// every request and the response before eviction. Call it once at startup, before the first config
// is requested: clients already built keep the wrapper they were created with. Passing nil removes it.
// Configs for admins (adminNamespace/adminName set) are not cached and are not wrapped.
func SetTransportWrapper(wrapper TransportWrapper) {
	if wrapper == nil {
		transportWrapper.Store(nil)
		return
	}
	transportWrapper.Store(&wrapper)
}

type clusterCache struct {
	rwMux sync.RWMutex
	// Keeps cache of rest.Config for existing clusters
	configs map[corev1.ObjectReference]*rest.Config
	// Keeps cache of clients built from configs
	clients map[corev1.ObjectReference]client.Client
	// Keeps cache of dynamic clients built from configs
	dynamicClients map[corev1.ObjectReference]dynamic.Interface

	mappers               map[corev1.ObjectReference]*restmapper.DeferredDiscoveryRESTMapper
	cachedDiscoveryClient map[corev1.ObjectReference]discovery.CachedDiscoveryInterface
	discoveryStates       map[corev1.ObjectReference]*clusterDiscoveryState
	knownNamespaces       map[corev1.ObjectReference]*namespaceCache

	// key: cluster, value: Secret with kubeconfig
	clusters map[corev1.ObjectReference]*corev1.ObjectReference

	// key: secret, value: set of clusters
	// A secret can potentially contain kubeconfig for one or more clusters
	secrets map[corev1.ObjectReference]*libsveltosset.Set
}

// GetManager return manager instance
func GetManager() *clusterCache {
	if managerInstance == nil {
		lock.Lock()
		defer lock.Unlock()
		if managerInstance == nil {
			managerInstance = &clusterCache{
				configs:               make(map[corev1.ObjectReference]*rest.Config),
				clients:               make(map[corev1.ObjectReference]client.Client),
				dynamicClients:        make(map[corev1.ObjectReference]dynamic.Interface),
				clusters:              make(map[corev1.ObjectReference]*corev1.ObjectReference),
				mappers:               make(map[corev1.ObjectReference]*restmapper.DeferredDiscoveryRESTMapper),
				cachedDiscoveryClient: make(map[corev1.ObjectReference]discovery.CachedDiscoveryInterface),
				discoveryStates:       make(map[corev1.ObjectReference]*clusterDiscoveryState),
				knownNamespaces:       make(map[corev1.ObjectReference]*namespaceCache),
				secrets:               make(map[corev1.ObjectReference]*libsveltosset.Set),
				rwMux:                 sync.RWMutex{},
			}
		}
	}

	return managerInstance
}

// RemoveCluster removes restConfig cached data for the cluster
func (m *clusterCache) RemoveCluster(clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType) {

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	m.rwMux.Lock()
	defer m.rwMux.Unlock()

	// Remove from cache the restConfig for this cluster
	delete(m.configs, *cluster)
	delete(m.clients, *cluster)
	delete(m.dynamicClients, *cluster)

	if sec, ok := m.clusters[*cluster]; ok {
		m.updateSecretMap(sec, cluster)
	}

	// Do not track this cluster anymore
	delete(m.clusters, *cluster)

	delete(m.mappers, *cluster)
	delete(m.cachedDiscoveryClient, *cluster)
	delete(m.discoveryStates, *cluster)
	delete(m.knownNamespaces, *cluster)
}

// RemoveSecret removes any in-memory data related to secret
func (m *clusterCache) RemoveSecret(sec *corev1.ObjectReference) {
	m.rwMux.Lock()
	defer m.rwMux.Unlock()

	v, ok := m.secrets[*sec]
	if !ok {
		return
	}

	clusters := v.Items()
	for i := range clusters {
		delete(m.configs, clusters[i])
		delete(m.clients, clusters[i])
		delete(m.dynamicClients, clusters[i])
		delete(m.clusters, clusters[i])
		delete(m.cachedDiscoveryClient, clusters[i])
		delete(m.mappers, clusters[i])
		delete(m.discoveryStates, clusters[i])
		delete(m.knownNamespaces, clusters[i])
	}
}

// InvalidateOnAuthError evicts all cached data (rest.Config, mapper, discovery client) for
// a cluster, plus the underlying workload-identity cache entry, if err indicates the API
// server rejected the current credentials (401/403). Returns true if anything was evicted.
//
// Kept for callers that already have a typed error in hand (e.g. from a deployer job
// result) and want to check it directly. New code does not need to call this: the rest.Config
// returned by GetKubernetesRestConfig/GetKubernetesClient self-evicts on the same condition,
// read straight off the HTTP response status rather than relying on a typed error surviving
// whatever a caller (or an SDK like Helm) wraps it in. Calling this after that self-eviction
// has already run is harmless: RemoveCluster on an already-absent entry is a no-op.
func (m *clusterCache) InvalidateOnAuthError(clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType, err error) bool {

	if err == nil || (!apierrors.IsUnauthorized(err) && !apierrors.IsForbidden(err)) {
		return false
	}

	m.evictAuth(clusterNamespace, clusterName, clusterType)
	return true
}

// evictAuth is the shared eviction routine behind both InvalidateOnAuthError and the
// self-evicting transport wrapWithAuthInvalidation installs on every rest.Config it hands out.
func (m *clusterCache) evictAuth(clusterNamespace, clusterName string, clusterType libsveltosv1beta1.ClusterType) {
	m.RemoveCluster(clusterNamespace, clusterName, clusterType)
	clusterproxy.EvictWorkloadIdentityCache(clusterNamespace, clusterName)
}

// authInvalidatingTransport wraps a cluster's http.RoundTripper so that any 401/403 response
// evicts this cluster's cache entry as a side effect. This applies to any request, issued by
// any client built from this rest.Config, including Helm's own discovery/REST clients when
// Sveltos hands this same config to its SDK. This is what makes eviction automatic instead of
// something every caller has to remember to trigger after the fact.
//
// Reading resp.StatusCode directly, rather than decoding the response into an error first, is
// deliberate: it does not depend on whatever wraps that error afterwards (Helm's IsReachable
// wraps with fmt.Errorf's %w, other paths may not) preserving the APIStatus type
// apierrors.IsUnauthorized/IsForbidden need to recognize it.
type authInvalidatingTransport struct {
	base             http.RoundTripper
	clusterNamespace string
	clusterName      string
	clusterType      libsveltosv1beta1.ClusterType
	onAuthError      func(clusterNamespace, clusterName string, clusterType libsveltosv1beta1.ClusterType)
}

func (t *authInvalidatingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
		t.onAuthError(t.clusterNamespace, t.clusterName, t.clusterType)
	}
	return resp, err
}

// wrapWithAuthInvalidation returns a copy of cfg whose transport evicts this cluster's cache
// entry on any 401/403. Preserves whatever WrapTransport cfg already carried.
func (m *clusterCache) wrapWithAuthInvalidation(cfg *rest.Config, clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType) *rest.Config {

	cfg = rest.CopyConfig(cfg)
	base := cfg.WrapTransport
	cfg.WrapTransport = func(rt http.RoundTripper) http.RoundTripper {
		if base != nil {
			rt = base(rt)
		}
		if wrapper := transportWrapper.Load(); wrapper != nil {
			rt = (*wrapper)(rt)
		}
		return &authInvalidatingTransport{
			base:             rt,
			clusterNamespace: clusterNamespace,
			clusterName:      clusterName,
			clusterType:      clusterType,
			onAuthError:      m.evictAuth,
		}
	}
	return cfg
}

// GetKubernetesRestConfig returns managed cluster restConfig.
// If result is cached, it will be returned immediately. Otherwise it will be built
// by fetching the Secret containing the cluster kubeconfig.
// Admins restConfig are never cached.
//
// The returned config's transport self-evicts this cluster's cache entry (and the
// underlying workload-identity cache entry) the moment any request made through it, by any
// caller, using any client built from this config, including Helm's own SDK, gets a
// 401/403 back. Callers no longer need to remember to call InvalidateOnAuthError themselves;
// several call sites did not, and each was a stale-credential loop that only recovered when
// some unrelated request against the same cluster happened to hit the cache-invalidating
// path. See https://github.com/projectsveltos/addon-controller/issues/1941.
func (m *clusterCache) GetKubernetesRestConfig(ctx context.Context, mgmtClient client.Client,
	clusterNamespace, clusterName, adminNamespace, adminName string,
	clusterType libsveltosv1beta1.ClusterType, logger logr.Logger) (*rest.Config, error) {

	if adminNamespace != "" || adminName != "" {
		// cluster configs for admins are not cached
		return clusterproxy.GetKubernetesRestConfig(ctx, mgmtClient, clusterNamespace, clusterName,
			adminNamespace, adminName, clusterType, logger)
	}

	m.rwMux.Lock()
	defer m.rwMux.Unlock()

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	config, ok := m.configs[*cluster]
	if ok {
		if config != nil {
			logger.V(logs.LogDebug).Info("remote restConfig cache hit")
		} else {
			logger.V(logs.LogDebug).Info("remote restConfig cache hit: cluster in pull mode")
		}
		return config, nil
	}

	logger.V(logs.LogDebug).Info("remote restConfig cache miss")
	remoteRestConfig, err := clusterproxy.GetKubernetesRestConfig(ctx, mgmtClient, clusterNamespace, clusterName,
		adminNamespace, adminName, clusterType, logger)
	if err != nil {
		return nil, err
	}

	if remoteRestConfig != nil {
		remoteRestConfig = m.wrapWithAuthInvalidation(remoteRestConfig, clusterNamespace, clusterName, clusterType)
	}

	var cachedDiscoveryClient discovery.CachedDiscoveryInterface
	var mapper *restmapper.DeferredDiscoveryRESTMapper
	if remoteRestConfig != nil {
		dc, err := discovery.NewDiscoveryClientForConfig(remoteRestConfig)
		if err != nil {
			return nil, err
		}

		cachedDiscoveryClient = memory.NewMemCacheClient(dc)
		mapper = restmapper.NewDeferredDiscoveryRESTMapper(cachedDiscoveryClient)
	}

	secretInfo, err := getSecretObjectReference(ctx, mgmtClient, clusterNamespace, clusterName, clusterType)
	if err == nil {
		// Either all internal structures are updated or none is
		m.configs[*cluster] = remoteRestConfig
		m.clusters[*cluster] = secretInfo
		m.cachedDiscoveryClient[*cluster] = cachedDiscoveryClient
		m.mappers[*cluster] = mapper
		if remoteRestConfig != nil {
			m.discoveryStates[*cluster] = &clusterDiscoveryState{}
		}
		v, ok := m.secrets[*secretInfo]
		if !ok {
			v = &libsveltosset.Set{}
		}
		v.Insert(cluster)
		m.secrets[*secretInfo] = v
	}

	return remoteRestConfig, nil
}

func (m *clusterCache) GetMapper(ctx context.Context, mgmtClient client.Client,
	clusterNamespace, clusterName string, clusterType libsveltosv1beta1.ClusterType,
	logger logr.Logger) (*restmapper.DeferredDiscoveryRESTMapper, error) {

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	// 1. Use a Read Lock to check if it's already cached
	m.rwMux.RLock()
	mapper, ok := m.mappers[*cluster]
	m.rwMux.RUnlock()

	if ok {
		return mapper, nil
	}

	// 2. Cache Miss: initialize the cluster config, mapper and discovery client.
	logger.V(logs.LogInfo).Info("mapper cache miss, initializing cluster config")
	bundle, err := m.getDynamicAndDiscovery(ctx, mgmtClient, clusterNamespace, clusterName, clusterType, logger)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize cluster config for mapper: %w", err)
	}
	if bundle == nil {
		return nil, nil
	}
	return bundle.mapper, nil
}

func (m *clusterCache) GetCachedDiscoveryClient(ctx context.Context, mgmtClient client.Client,
	clusterNamespace, clusterName string, clusterType libsveltosv1beta1.ClusterType,
	logger logr.Logger) (discovery.CachedDiscoveryInterface, error) {

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	// 1. Thread-safe check for existing cached client
	m.rwMux.RLock()
	dc, ok := m.cachedDiscoveryClient[*cluster]
	m.rwMux.RUnlock()

	if ok {
		return dc, nil
	}

	// 2. Cache Miss: initialize the cluster config, mapper and discovery client.
	logger.V(logs.LogInfo).Info("discovery client cache miss, initializing cluster config")
	bundle, err := m.getDynamicAndDiscovery(ctx, mgmtClient, clusterNamespace, clusterName, clusterType, logger)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize cluster config for discovery client: %w", err)
	}
	if bundle == nil {
		return nil, nil
	}
	return bundle.dc, nil
}

func (m *clusterCache) ResetMapper(clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType) {

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	// Reset waits for any discovery request in flight, which on 401/403 needs rwMux to evict.
	m.rwMux.RLock()
	mapper := m.mappers[*cluster]
	m.rwMux.RUnlock()

	if mapper != nil {
		mapper.Reset()
	}
}

func (m *clusterCache) InvalidateDiscoveryClient(clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType) {

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	// Invalidate waits for any discovery request in flight, which on 401/403 needs rwMux to evict.
	m.rwMux.RLock()
	dc := m.cachedDiscoveryClient[*cluster]
	state := m.discoveryStates[*cluster]
	m.rwMux.RUnlock()

	if dc != nil {
		dc.Invalidate()
	}
	if state != nil {
		state.resetRefreshed()
	}
}

func (m *clusterCache) GetKubernetesClient(ctx context.Context, mgmtClient client.Client,
	clusterNamespace, clusterName, adminNamespace, adminName string,
	clusterType libsveltosv1beta1.ClusterType, logger logr.Logger) (client.Client, error) {

	if adminNamespace != "" || adminName != "" {
		// cluster configs for admins are not cached
		return clusterproxy.GetKubernetesClient(ctx, mgmtClient, clusterNamespace, clusterName,
			adminNamespace, adminName, clusterType, logger)
	}

	config, err := m.GetKubernetesRestConfig(ctx, mgmtClient, clusterNamespace, clusterName,
		adminNamespace, adminName, clusterType, logger)
	if err != nil {
		return nil, err
	}

	if config == nil {
		// Cluster is in pull mode: the management cluster has no direct network access to it,
		// so there is no rest.Config to build a client from. Preserve the nil, nil contract
		// GetKubernetesRestConfig/clusterproxy.GetKubernetesClient already use for this case -
		// client.New would otherwise error on a nil config, turning "this cluster is in pull
		// mode, skip" into a hard failure for every caller that already handles a nil client.
		return nil, nil
	}

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	m.rwMux.Lock()
	defer m.rwMux.Unlock()

	if c, ok := m.clients[*cluster]; ok {
		logger.V(logs.LogVerbose).Info("remote client cache hit")
		return c, nil
	}

	logger.V(logs.LogDebug).Info("remote client cache miss")
	c, err := client.New(config, client.Options{Scheme: mgmtClient.Scheme()})
	if err != nil {
		return nil, err
	}

	// config may have been evicted or replaced since GetKubernetesRestConfig returned it
	if m.configs[*cluster] == config {
		m.clients[*cluster] = c
	}

	return c, nil
}

// GetDynamicClient returns a cached dynamic.Interface for the cluster.
// Tenant (admin) configs are never cached.
func (m *clusterCache) GetDynamicClient(ctx context.Context, mgmtClient client.Client,
	clusterNamespace, clusterName, adminNamespace, adminName string,
	clusterType libsveltosv1beta1.ClusterType, logger logr.Logger) (dynamic.Interface, error) {

	if adminNamespace != "" || adminName != "" {
		// cluster configs for admins are not cached
		config, err := clusterproxy.GetKubernetesRestConfig(ctx, mgmtClient, clusterNamespace, clusterName,
			adminNamespace, adminName, clusterType, logger)
		if err != nil || config == nil {
			return nil, err
		}
		return dynamic.NewForConfig(config)
	}

	bundle, err := m.getDynamicAndDiscovery(ctx, mgmtClient, clusterNamespace, clusterName, clusterType, logger)
	if err != nil || bundle == nil {
		return nil, err
	}
	return bundle.dynClient, nil
}

// GetDynamicResourceInterface returns a dynamic.ResourceInterface for gvk using the cluster's
// cached dynamic client and discovery RESTMapper. NoMatch errors and type-level 404 responses
// trigger a coalesced discovery refresh, and discovery entries expire after discoveryCacheMaxAge.
// Tenant (admin) configs are never cached.
func (m *clusterCache) GetDynamicResourceInterface(ctx context.Context, mgmtClient client.Client,
	clusterNamespace, clusterName, adminNamespace, adminName string,
	clusterType libsveltosv1beta1.ClusterType, gvk schema.GroupVersionKind,
	namespace string, logger logr.Logger) (dynamic.ResourceInterface, error) {

	if adminNamespace != "" || adminName != "" {
		config, err := clusterproxy.GetKubernetesRestConfig(ctx, mgmtClient, clusterNamespace, clusterName,
			adminNamespace, adminName, clusterType, logger)
		if err != nil {
			return nil, err
		}
		return k8s_utils.GetDynamicResourceInterface(config, gvk, namespace)
	}

	bundle, err := m.getDynamicAndDiscovery(ctx, mgmtClient, clusterNamespace, clusterName,
		clusterType, logger)
	if err != nil {
		return nil, err
	}
	if bundle == nil || bundle.dynClient == nil {
		return nil, fmt.Errorf("rest.Config is nil")
	}

	mapping, resolvedGen, err := resolveRESTMapping(bundle.mapper, bundle.dc, bundle.state, gvk)
	if err != nil {
		return nil, err
	}

	var dr dynamic.ResourceInterface
	if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
		dr = bundle.dynClient.Resource(mapping.Resource).Namespace(namespace)
	} else {
		dr = bundle.dynClient.Resource(mapping.Resource)
	}

	return &refreshingResourceInterface{
		ResourceInterface: dr,
		onTypeNotFound: func() {
			_ = refreshDiscovery(bundle.state, bundle.dc, bundle.mapper, resolvedGen)
		},
	}, nil
}

type dynamicClusterBundle struct {
	dynClient dynamic.Interface
	mapper    *restmapper.DeferredDiscoveryRESTMapper
	dc        discovery.CachedDiscoveryInterface
	state     *clusterDiscoveryState
}

func (m *clusterCache) getDynamicAndDiscovery(ctx context.Context, mgmtClient client.Client,
	clusterNamespace, clusterName string, clusterType libsveltosv1beta1.ClusterType,
	logger logr.Logger) (*dynamicClusterBundle, error) {

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	m.rwMux.RLock()
	dynClient := m.dynamicClients[*cluster]
	mapper := m.mappers[*cluster]
	dc := m.cachedDiscoveryClient[*cluster]
	state := m.discoveryStates[*cluster]
	m.rwMux.RUnlock()

	if dynClient != nil && mapper != nil && dc != nil && state != nil {
		return &dynamicClusterBundle{dynClient: dynClient, mapper: mapper, dc: dc, state: state}, nil
	}

	config, err := m.GetKubernetesRestConfig(ctx, mgmtClient, clusterNamespace, clusterName,
		"", "", clusterType, logger)
	if err != nil || config == nil {
		return nil, err
	}

	m.rwMux.Lock()
	defer m.rwMux.Unlock()

	if m.configs[*cluster] != config {
		return m.buildUncachedDynamicAndDiscovery(config)
	}

	if m.cachedDiscoveryClient[*cluster] == nil || m.mappers[*cluster] == nil {
		rawDC, dcErr := discovery.NewDiscoveryClientForConfig(config)
		if dcErr != nil {
			return nil, dcErr
		}
		cachedDC := memory.NewMemCacheClient(rawDC)
		m.cachedDiscoveryClient[*cluster] = cachedDC
		m.mappers[*cluster] = restmapper.NewDeferredDiscoveryRESTMapper(cachedDC)
	}
	if m.discoveryStates[*cluster] == nil {
		m.discoveryStates[*cluster] = &clusterDiscoveryState{}
	}
	if m.dynamicClients[*cluster] == nil {
		d, dErr := dynamic.NewForConfig(config)
		if dErr != nil {
			return nil, dErr
		}
		m.dynamicClients[*cluster] = d
	}

	return &dynamicClusterBundle{
		dynClient: m.dynamicClients[*cluster],
		mapper:    m.mappers[*cluster],
		dc:        m.cachedDiscoveryClient[*cluster],
		state:     m.discoveryStates[*cluster],
	}, nil
}

func (m *clusterCache) buildUncachedDynamicAndDiscovery(config *rest.Config) (*dynamicClusterBundle, error) {
	d, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, err
	}
	rawDC, err := discovery.NewDiscoveryClientForConfig(config)
	if err != nil {
		return nil, err
	}
	cachedDC := memory.NewMemCacheClient(rawDC)
	return &dynamicClusterBundle{
		dynClient: d,
		mapper:    restmapper.NewDeferredDiscoveryRESTMapper(cachedDC),
		dc:        cachedDC,
		state:     &clusterDiscoveryState{},
	}, nil
}

func (m *clusterCache) StoreRestConfig(clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType, config *rest.Config) {

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	m.rwMux.Lock()
	defer m.rwMux.Unlock()

	m.configs[*cluster] = config
	delete(m.clients, *cluster)
	delete(m.dynamicClients, *cluster)
	delete(m.mappers, *cluster)
	delete(m.cachedDiscoveryClient, *cluster)
	delete(m.discoveryStates, *cluster)
	delete(m.knownNamespaces, *cluster)
}

func (m *clusterCache) updateSecretMap(sec, cluster *corev1.ObjectReference) {
	set, ok := m.secrets[*sec]
	if ok {
		set.Erase(cluster)
		if set.Len() == 0 {
			delete(m.secrets, *sec)
		}
	}
}

func getClusterObjectReference(clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType) *corev1.ObjectReference {

	cluster := &corev1.ObjectReference{
		Namespace:  clusterNamespace,
		Name:       clusterName,
		Kind:       clusterv1.ClusterKind,
		APIVersion: clusterv1.GroupVersion.String(),
	}
	if clusterType == libsveltosv1beta1.ClusterTypeSveltos {
		cluster.Kind = libsveltosv1beta1.SveltosClusterKind
		cluster.APIVersion = libsveltosv1beta1.GroupVersion.String()
	}

	return cluster
}

func getSecretObjectReference(ctx context.Context, mgmtClient client.Client,
	clusterNamespace, clusterName string, clusterType libsveltosv1beta1.ClusterType) (*corev1.ObjectReference, error) {

	secretKind := "Secret"
	if clusterType == libsveltosv1beta1.ClusterTypeCapi {
		return &corev1.ObjectReference{
			Namespace:  clusterNamespace,
			Name:       getClusterAPISecretName(clusterName),
			Kind:       secretKind,
			APIVersion: corev1.SchemeGroupVersion.String(),
		}, nil
	}

	logger := textlogger.NewLogger(textlogger.NewConfig())
	secretName, _, err := clusterproxy.GetSveltosSecretNameAndKey(ctx, logger, mgmtClient, clusterNamespace, clusterName)
	if err != nil {
		return nil, err
	}
	return &corev1.ObjectReference{
		Namespace:  clusterNamespace,
		Name:       secretName,
		Kind:       secretKind,
		APIVersion: corev1.SchemeGroupVersion.String(),
	}, nil
}

func getClusterAPISecretName(clusterName string) string {
	return fmt.Sprintf("%s-%s", clusterName, secret.Kubeconfig)
}

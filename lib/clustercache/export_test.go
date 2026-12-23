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
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

func (m *clusterCache) GetConfigFromMap(cluster *corev1.ObjectReference) *rest.Config {
	return m.configs[*cluster]
}

func (m *clusterCache) GetDynamicClientFromMap(cluster *corev1.ObjectReference) dynamic.Interface {
	m.rwMux.RLock()
	defer m.rwMux.RUnlock()
	return m.dynamicClients[*cluster]
}

func (m *clusterCache) DiscoveryRefreshedAt(cluster *corev1.ObjectReference) time.Time {
	m.rwMux.RLock()
	state := m.discoveryStates[*cluster]
	m.rwMux.RUnlock()
	if state == nil {
		return time.Time{}
	}
	return state.lastRefreshed()
}

func SetDiscoveryCacheMaxAgeForTest(d time.Duration) func() {
	prev := discoveryCacheMaxAgeNanos.Swap(int64(d))
	return func() {
		discoveryCacheMaxAgeNanos.Store(prev)
	}
}

func SetNamespaceCacheTTLForTest(d time.Duration) func() {
	prev := namespaceCacheTTLNanos.Swap(int64(d))
	return func() {
		namespaceCacheTTLNanos.Store(prev)
	}
}

func (m *clusterCache) GetSecretForCluster(cluster *corev1.ObjectReference) *corev1.ObjectReference {
	return m.clusters[*cluster]
}

func (m *clusterCache) GetClusterFromSecret(secret *corev1.ObjectReference) *corev1.ObjectReference {
	set := m.secrets[*secret]
	if set == nil {
		return nil
	}

	if set.Len() == 0 {
		return nil
	}

	items := set.Items()
	return &items[0]
}

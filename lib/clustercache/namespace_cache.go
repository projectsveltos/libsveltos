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

package clustercache

import (
	"sync"
	"sync/atomic"
	"time"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
)

const (
	defaultNamespaceCacheTTL = 5 * time.Minute
	maxKnownNamespaces       = 512
)

var (
	namespaceCacheTTLNanos atomic.Int64
)

func getNamespaceCacheTTL() time.Duration {
	if d := namespaceCacheTTLNanos.Load(); d > 0 {
		return time.Duration(d)
	}
	return defaultNamespaceCacheTTL
}

// namespaceCache tracks namespaces known to exist on a single managed cluster
// with a bounded size and TTL so callers can skip redundant Namespace GETs.
type namespaceCache struct {
	mu      sync.RWMutex
	entries map[string]time.Time
}

func (c *namespaceCache) isKnown(namespace string) bool {
	c.mu.RLock()
	expiresAt, ok := c.entries[namespace]
	c.mu.RUnlock()
	return ok && time.Now().Before(expiresAt)
}

func (c *namespaceCache) markKnown(namespace string) {
	now := time.Now()
	expiresAt := now.Add(getNamespaceCacheTTL())

	c.mu.Lock()
	if len(c.entries) >= maxKnownNamespaces {
		for ns, exp := range c.entries {
			if !now.Before(exp) {
				delete(c.entries, ns)
			}
		}
		if len(c.entries) >= maxKnownNamespaces {
			clear(c.entries)
		}
	}
	c.entries[namespace] = expiresAt
	c.mu.Unlock()
}

func (c *namespaceCache) forget(namespace string) {
	c.mu.Lock()
	delete(c.entries, namespace)
	c.mu.Unlock()
}

// IsNamespaceKnown reports whether namespace was recently confirmed to exist on the
// managed cluster. Entries expire after the cache TTL and are cleared when the
// cluster or its kubeconfig Secret is evicted.
func (m *clusterCache) IsNamespaceKnown(clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType, namespace string) bool {

	if namespace == "" {
		return true
	}

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	m.rwMux.RLock()
	nc := m.knownNamespaces[*cluster]
	m.rwMux.RUnlock()
	if nc == nil {
		return false
	}
	return nc.isKnown(namespace)
}

// MarkNamespaceKnown records that namespace exists on the managed cluster until the
// cache TTL elapses or the cluster is evicted.
func (m *clusterCache) MarkNamespaceKnown(clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType, namespace string) {

	if namespace == "" {
		return
	}

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	m.rwMux.RLock()
	nc := m.knownNamespaces[*cluster]
	m.rwMux.RUnlock()

	if nc == nil {
		m.rwMux.Lock()
		nc = m.knownNamespaces[*cluster]
		if nc == nil {
			nc = &namespaceCache{entries: make(map[string]time.Time)}
			m.knownNamespaces[*cluster] = nc
		}
		m.rwMux.Unlock()
	}

	nc.markKnown(namespace)
}

// ForgetNamespace removes namespace from the managed cluster's known-namespace cache,
// e.g. when a subsequent apply receives a NotFound error for the namespace.
func (m *clusterCache) ForgetNamespace(clusterNamespace, clusterName string,
	clusterType libsveltosv1beta1.ClusterType, namespace string) {

	if namespace == "" {
		return
	}

	cluster := getClusterObjectReference(clusterNamespace, clusterName, clusterType)

	m.rwMux.RLock()
	nc := m.knownNamespaces[*cluster]
	m.rwMux.RUnlock()
	if nc == nil {
		return
	}
	nc.forget(namespace)
}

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
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/restmapper"
)

const (
	defaultDiscoveryCacheMaxAge = 5 * time.Minute
)

var (
	discoveryCacheMaxAgeNanos atomic.Int64
)

func getDiscoveryCacheMaxAge() time.Duration {
	if d := discoveryCacheMaxAgeNanos.Load(); d > 0 {
		return time.Duration(d)
	}
	return defaultDiscoveryCacheMaxAge
}

// clusterDiscoveryState tracks discovery freshness and coalesces concurrent
// discovery refreshes for a single cached cluster.
type clusterDiscoveryState struct {
	// lookupMu keeps lookups from observing the window in which a refresh has
	// invalidated the discovery cache but not yet re-warmed it. In that window
	// client-go's DeferredDiscoveryRESTMapper sees a stale cache, resets it and
	// fetches discovery on its own, outside the singleflight below. Lookups hold
	// the read lock, a refresh holds the write lock.
	lookupMu  sync.RWMutex
	mu        sync.RWMutex
	gen       uint64
	refreshed time.Time
	sf        singleflight.Group
}

func (s *clusterDiscoveryState) snapshot() (uint64, time.Time) {
	s.mu.RLock()
	gen := s.gen
	t := s.refreshed
	s.mu.RUnlock()
	return gen, t
}

func (s *clusterDiscoveryState) lastRefreshed() time.Time {
	s.mu.RLock()
	t := s.refreshed
	s.mu.RUnlock()
	return t
}

func (s *clusterDiscoveryState) markRefreshed(t time.Time) {
	s.mu.Lock()
	s.gen++
	s.refreshed = t
	s.mu.Unlock()
}

func (s *clusterDiscoveryState) resetRefreshed() {
	s.mu.Lock()
	s.refreshed = time.Time{}
	s.mu.Unlock()
}

// refreshDiscovery invalidates and re-warms cached discovery at most once per
// discovery generation so concurrent callers sharing the same stale generation
// coalesce into a single /api + /apis refresh.
func refreshDiscovery(state *clusterDiscoveryState, dc discovery.CachedDiscoveryInterface,
	mapper *restmapper.DeferredDiscoveryRESTMapper, seenGen uint64) error {

	_, err, _ := state.sf.Do("refresh", func() (any, error) {
		curGen, _ := state.snapshot()
		if curGen > seenGen {
			return nil, nil
		}

		state.lookupMu.Lock()
		defer state.lookupMu.Unlock()

		// mapper.Reset() also calls dc.Invalidate(); run it before warming dc so the
		// freshly populated discovery cache is not immediately wiped again.
		mapper.Reset()
		groups, _, err := dc.ServerGroupsAndResources()
		if err != nil && len(groups) == 0 {
			return nil, err
		}
		state.markRefreshed(time.Now())
		return nil, nil
	})
	return err
}

// restMapping resolves gvk via mapper while no discovery refresh is in progress.
func restMapping(mapper *restmapper.DeferredDiscoveryRESTMapper, state *clusterDiscoveryState,
	gvk schema.GroupVersionKind) (*meta.RESTMapping, error) {

	state.lookupMu.RLock()
	defer state.lookupMu.RUnlock()
	return mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
}

// resolveRESTMapping resolves gvk via mapper, refreshing discovery when the cache
// has exceeded its max age or when a NoMatchError is returned. It also returns the
// discovery generation from which the mapping was resolved.
func resolveRESTMapping(mapper *restmapper.DeferredDiscoveryRESTMapper,
	dc discovery.CachedDiscoveryInterface, state *clusterDiscoveryState,
	gvk schema.GroupVersionKind) (*meta.RESTMapping, uint64, error) {

	gen, last := state.snapshot()
	if last.IsZero() || time.Since(last) >= getDiscoveryCacheMaxAge() {
		if err := refreshDiscovery(state, dc, mapper, gen); err != nil {
			return nil, gen, err
		}
		gen, _ = state.snapshot()
	}

	mapping, err := restMapping(mapper, state, gvk)
	if err != nil && meta.IsNoMatchError(err) {
		if err := refreshDiscovery(state, dc, mapper, gen); err != nil {
			return nil, gen, err
		}
		gen, _ = state.snapshot()
		mapping, err = restMapping(mapper, state, gvk)
	}
	return mapping, gen, err
}

// isTypeNotFoundError reports whether err is a Kubernetes 404 for an unknown
// resource type (e.g. a deleted CRD) rather than a missing object or namespace.
func isTypeNotFoundError(err error) bool {
	if !apierrors.IsNotFound(err) {
		return false
	}
	var statusErr *apierrors.StatusError
	if !errors.As(err, &statusErr) {
		return false
	}
	details := statusErr.ErrStatus.Details
	return details == nil || (details.Name == "" && details.Kind == "")
}

// refreshingResourceInterface wraps dynamic.ResourceInterface so a type-level 404
// (indicating a deleted CRD or stale resource mapping) triggers a coalesced discovery
// refresh while leaving object-level 404s untouched.
type refreshingResourceInterface struct {
	dynamic.ResourceInterface
	onTypeNotFound func()
}

func (r *refreshingResourceInterface) maybeRefresh(err error) {
	if isTypeNotFoundError(err) {
		r.onTypeNotFound()
	}
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) Create(ctx context.Context, obj *unstructured.Unstructured,
	options metav1.CreateOptions, subresources ...string) (*unstructured.Unstructured, error) {

	res, err := r.ResourceInterface.Create(ctx, obj, options, subresources...)
	r.maybeRefresh(err)
	return res, err
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) Update(ctx context.Context, obj *unstructured.Unstructured,
	options metav1.UpdateOptions, subresources ...string) (*unstructured.Unstructured, error) {

	res, err := r.ResourceInterface.Update(ctx, obj, options, subresources...)
	r.maybeRefresh(err)
	return res, err
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) UpdateStatus(ctx context.Context, obj *unstructured.Unstructured,
	options metav1.UpdateOptions) (*unstructured.Unstructured, error) {

	res, err := r.ResourceInterface.UpdateStatus(ctx, obj, options)
	r.maybeRefresh(err)
	return res, err
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) Delete(ctx context.Context, name string,
	options metav1.DeleteOptions, subresources ...string) error {

	err := r.ResourceInterface.Delete(ctx, name, options, subresources...)
	r.maybeRefresh(err)
	return err
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) DeleteCollection(ctx context.Context,
	options metav1.DeleteOptions, listOptions metav1.ListOptions) error {

	err := r.ResourceInterface.DeleteCollection(ctx, options, listOptions)
	r.maybeRefresh(err)
	return err
}

func (r *refreshingResourceInterface) Get(ctx context.Context, name string,
	options metav1.GetOptions, subresources ...string) (*unstructured.Unstructured, error) {

	res, err := r.ResourceInterface.Get(ctx, name, options, subresources...)
	r.maybeRefresh(err)
	return res, err
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) List(ctx context.Context,
	opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {

	res, err := r.ResourceInterface.List(ctx, opts)
	r.maybeRefresh(err)
	return res, err
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) Watch(ctx context.Context,
	opts metav1.ListOptions) (watch.Interface, error) {

	res, err := r.ResourceInterface.Watch(ctx, opts)
	r.maybeRefresh(err)
	return res, err
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) Patch(ctx context.Context, name string, pt types.PatchType,
	data []byte, options metav1.PatchOptions, subresources ...string) (*unstructured.Unstructured, error) {

	res, err := r.ResourceInterface.Patch(ctx, name, pt, data, options, subresources...)
	r.maybeRefresh(err)
	return res, err
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) Apply(ctx context.Context, name string,
	obj *unstructured.Unstructured, options metav1.ApplyOptions,
	subresources ...string) (*unstructured.Unstructured, error) {

	res, err := r.ResourceInterface.Apply(ctx, name, obj, options, subresources...)
	r.maybeRefresh(err)
	return res, err
}

//nolint:gocritic // signature required by dynamic.ResourceInterface
func (r *refreshingResourceInterface) ApplyStatus(ctx context.Context, name string,
	obj *unstructured.Unstructured, options metav1.ApplyOptions) (*unstructured.Unstructured, error) {

	res, err := r.ResourceInterface.ApplyStatus(ctx, name, obj, options)
	r.maybeRefresh(err)
	return res, err
}

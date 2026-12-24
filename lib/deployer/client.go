/*
Copyright 2022. projectsveltos.io. All rights reserved.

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

package deployer

import (
	"context"
	"fmt"
	"sync"

	"github.com/go-logr/logr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	sveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	logs "github.com/projectsveltos/libsveltos/lib/logsettings"
)

var (
	getClientLock    = &sync.Mutex{}
	deployerInstance *deployer
)

// deployer represents a client implementing the DeployerInterface
type deployer struct {
	log logr.Logger
	client.Client

	mu *sync.Mutex

	// A request represents a request to deploy a feature in a CAPI cluster.

	// dirty contains all requests that have requested to configure a feature
	// and are currently waiting to be served.
	dirty []string

	// dirtyParams stores the latest request parameters for keys marked dirty while inProgress.
	dirtyParams map[string]requestParams

	// inProgress contains all request that are currently being served.
	inProgress []string

	// jobQueue contains all requests that needs to be served
	jobQueue []requestParams

	// results contains results for processed request
	results map[string]error

	// features contains currently registered feature ID
	features map[string]bool

	// notifyCh signals idle workers when work is added to jobQueue
	notifyCh chan struct{}
}

// GetClient return a deployer client, implementing the DeployerInterface
func GetClient(ctx context.Context, l logr.Logger, c client.Client, numOfWorker int) *deployer {
	if deployerInstance == nil {
		getClientLock.Lock()
		defer getClientLock.Unlock()
		if deployerInstance == nil {
			l.V(logs.LogInfo).Info(fmt.Sprintf("Creating instance now. Number of workers: %d", numOfWorker))
			deployerInstance = &deployer{log: l, Client: c}
			deployerInstance.startWorkloadWorkers(ctx, numOfWorker, l)
		}
	}

	return deployerInstance
}

func (d *deployer) RegisterFeatureID(
	featureID string,
) error {

	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.features[featureID]; ok {
		return fmt.Errorf("featureID %s is already registered", featureID)
	}

	d.features[featureID] = true
	return nil
}

type Options struct {
	HandlerOptions map[string]any

	// OnComplete is an optional callback invoked after this request finishes and its
	// final result has been stored. Leave nil to opt out. It is invoked for both deploy
	// and cleanup requests and on both success and failure (event.Err != nil), without
	// holding internal deployer locks, and must be fast and non-blocking.
	OnComplete CompletionCallback
}

func (d *deployer) Deploy(
	ctx context.Context,
	clusterNamespace, clusterName, applicant, featureID string,
	clusterType sveltosv1beta1.ClusterType,
	cleanup bool,
	f RequestHandler,
	m MetricHandler,
	o Options,
) error {

	key := GetKey(clusterNamespace, clusterName, applicant, featureID, clusterType, cleanup)

	d.mu.Lock()
	defer d.mu.Unlock()

	if _, ok := d.features[featureID]; !ok {
		return fmt.Errorf("featureID %s is not registered", featureID)
	}

	// Search if request is in dirty. Drop it if already there
	for i := range d.dirty {
		if d.dirty[i] == key {
			d.log.V(logs.LogVerbose).Info("request is already present in dirty")
			// Update JobQueue and dirtyParams as handler/options might have changed
			d.updateJobQueue(key, f, m, o)
			d.dirtyParams[key] = requestParams{key: key, handler: f, metric: m, handlerOptions: o}
			return nil
		}
	}

	// Search if request is already in jobQueue. Drop it if already there.
	// A key is in jobQueue and not in dirty when a request arrived while the key was in progress and the worker
	// completed since. Queuing the key again would let two workers process the same key concurrently.
	for i := range d.jobQueue {
		if d.jobQueue[i].key == key {
			d.log.V(logs.LogVerbose).Info("request is already present in jobQueue")
			// Update JobQueue has options might have changed
			d.updateJobQueue(key, f, m, o)
			return nil
		}
	}

	// Since we got a new request, if a result was saved, clear it.
	d.log.V(logs.LogVerbose).Info("removing result from previous request if any")
	delete(d.results, key)

	d.log.V(logs.LogVerbose).Info("request added to dirty")
	d.dirty = append(d.dirty, key)

	// Push to queue if not already in progress
	for i := range d.inProgress {
		if d.inProgress[i] == key {
			d.log.V(logs.LogVerbose).Info("request is already in inProgress")
			d.dirtyParams[key] = requestParams{key: key, handler: f, metric: m, handlerOptions: o}
			return nil
		}
	}

	d.log.V(logs.LogVerbose).Info("request added to jobQueue")
	req := requestParams{key: key, handler: f, metric: m, handlerOptions: o}
	d.jobQueue = append(d.jobQueue, req)
	d.signalWorker()

	return nil
}

func (d *deployer) signalWorker() {
	if d.notifyCh == nil {
		return
	}
	select {
	case d.notifyCh <- struct{}{}:
	default:
	}
}

func (d *deployer) updateJobQueue(key string, f RequestHandler,
	m MetricHandler, o Options) {

	req := requestParams{key: key, handler: f, metric: m, handlerOptions: o}
	for i := range d.jobQueue {
		if d.jobQueue[i].key == key {
			d.jobQueue[i] = req
		}
	}
}

func (d *deployer) GetResult(
	ctx context.Context,
	clusterNamespace, clusterName, applicant, featureID string,
	clusterType sveltosv1beta1.ClusterType,
	cleanup bool,
) Result {

	responseParam, err := getRequestStatus(d, clusterNamespace, clusterName, applicant, featureID, clusterType, cleanup)
	if err != nil {
		return Result{
			ResultStatus: Unavailable,
			Err:          nil,
		}
	}

	if responseParam == nil {
		return Result{
			ResultStatus: InProgress,
			Err:          nil,
		}
	}

	if responseParam.err != nil {
		return Result{
			ResultStatus: Failed,
			Err:          responseParam.err,
		}
	}

	if cleanup {
		return Result{
			ResultStatus: Removed,
		}
	}

	return Result{
		ResultStatus: Deployed,
	}
}

func (d *deployer) IsInProgress(
	clusterNamespace, clusterName, applicant, featureID string,
	clusterType sveltosv1beta1.ClusterType,
	cleanup bool,
) bool {

	key := GetKey(clusterNamespace, clusterName, applicant, featureID, clusterType, cleanup)

	d.mu.Lock()
	defer d.mu.Unlock()

	for i := range d.inProgress {
		if d.inProgress[i] == key {
			d.log.V(logs.LogVerbose).Info("request is already in inProgress")
			return true
		}
	}

	return false
}

func (d *deployer) CleanupEntries(
	clusterNamespace, clusterName, applicant, featureID string,
	clusterType sveltosv1beta1.ClusterType,
	cleanup bool) {

	key := GetKey(clusterNamespace, clusterName, applicant, featureID, clusterType, cleanup)

	// Remove any entry we might have for this cluster/feature

	d.mu.Lock()
	defer d.mu.Unlock()

	for i := range d.dirty {
		if d.dirty[i] != key {
			continue
		}
		if i < len(d.dirty) {
			d.dirty = append(d.dirty[:i], d.dirty[i+1:]...)
		} else {
			d.dirty = d.dirty[:i]
		}
		break
	}

	for i := range d.jobQueue {
		if d.jobQueue[i].key != key {
			continue
		}
		if i < len(d.jobQueue) {
			d.jobQueue = append(d.jobQueue[:i], d.jobQueue[i+1:]...)
		} else {
			d.jobQueue = d.jobQueue[:i]
		}
		break
	}

	delete(d.dirtyParams, key)
	delete(d.results, key)
}

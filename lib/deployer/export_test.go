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

	"github.com/go-logr/logr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var (
	GetClusterFromKey               = getClusterFromKey
	GetApplicatantAndFeatureFromKey = getApplicatantAndFeatureFromKey
	GetIsCleanupFromKey             = getIsCleanupFromKey
	RemoveFromSlice                 = removeFromSlice

	StoreResult      = storeResult
	GetRequestStatus = getRequestStatus
	ProcessRequests  = processRequests

	HandleResourceDelete = handleResourceDelete
	CanDelete            = canDelete

	DeployResourceSummaryInstance = deployResourceSummaryInstance

	RequiresRecreate = requiresRecreate
)

// NewTestDeployer creates an isolated deployer instance for tests with numOfWorker workers.
// Passing 0 lets unit tests inspect internal queue state without background workers racing.
func NewTestDeployer(ctx context.Context, l logr.Logger, c client.Client, numOfWorker int) *deployer {
	d := &deployer{log: l, Client: c}
	d.startWorkloadWorkers(ctx, numOfWorker, l)
	return d
}

func (d *deployer) SetInProgress(inProgress []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.inProgress = inProgress
}

func (d *deployer) GetInProgress() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]string, len(d.inProgress))
	copy(out, d.inProgress)
	return out
}

func (d *deployer) SetDirty(dirty []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dirty = dirty
}

func (d *deployer) GetDirty() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]string, len(d.dirty))
	copy(out, d.dirty)
	return out
}

func (d *deployer) SetJobQueue(key string, handler RequestHandler, metricHandler MetricHandler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	reqParam := requestParams{
		key:     key,
		handler: handler,
		metric:  metricHandler,
	}
	d.jobQueue = []requestParams{reqParam}
}

func (d *deployer) GetJobQueue() []requestParams {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]requestParams, len(d.jobQueue))
	copy(out, d.jobQueue)
	return out
}

func (d *deployer) SetResults(results map[string]error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.results = results
}

func (d *deployer) ClearInternalStruct() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dirty = make([]string, 0)
	d.dirtyParams = make(map[string]requestParams)
	d.inProgress = make([]string, 0)
	d.jobQueue = make([]requestParams, 0)
	d.results = make(map[string]error)
	d.features = make(map[string]bool)
}

func (d *deployer) GetResults() map[string]error {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make(map[string]error, len(d.results))
	for k, v := range d.results {
		out[k] = v
	}
	return out
}

func IsResponseDeployed(resp *responseParams) bool {
	return resp != nil && resp.err == nil
}

func IsResponseFailed(resp *responseParams) bool {
	return resp != nil && resp.err != nil
}

func GetResponseError(resp *responseParams) error {
	return resp.err
}

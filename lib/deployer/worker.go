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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-logr/logr"

	sveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	logs "github.com/projectsveltos/libsveltos/lib/logsettings"
)

// A "request" represents the need to deploy a feature in a cluster.
//
// When a request arrives, the flow is following:
// - when a request to configure feature in a cluster arrives,
// it is first added to the dirty set or dropped if it already present in the
// dirty set;
// - pushed to the jobQueue only if it is not presented in inProgress.
//
// When a worker is ready to serve a request, it gets the request from the
// front of the jobQueue.
// The request is also added to the inProgress set and removed from the dirty set.
//
// If a request, currently in the inProgress arrives again, such request is only added
// to the dirty set, not to the queue. This guarantees that a request to deploy a feature
// in a cluster is never process more than once in parallel.
//
// When worker is done, the request is removed from the inProgress set.
// If the same request is also present in the dirty set, it is added back to the back of the jobQueue.

const (
	separator = ":::"
)

type requestParams struct {
	key            string
	handler        RequestHandler
	metric         MetricHandler
	handlerOptions Options
}

type responseParams struct {
	requestParams
	err error
}

// startWorkloadWorkers initializes all internal structures and starts
// pool of workers
// - numWorker is number of requested workers
// - c is the kubernetes client to access control cluster
func (d *deployer) startWorkloadWorkers(ctx context.Context, numOfWorker int, logger logr.Logger) {
	d.mu = &sync.Mutex{}
	d.dirty = make([]string, 0)
	d.dirtyParams = make(map[string]requestParams)
	d.inProgress = make([]string, 0)
	d.jobQueue = make([]requestParams, 0)
	d.results = make(map[string]error)
	d.features = make(map[string]bool)
	d.notifyCh = make(chan struct{}, 1)

	for i := 0; i < numOfWorker; i++ {
		go processRequests(ctx, d, i, logger.WithValues("worker", fmt.Sprintf("%d", i)))
	}
}

// GetKey returns a unique ID for a request provided:
// - clusterNamespace and clusterName which are the namespace/name of the
// cluster where feature needs to be deployed;
// - featureID is a unique identifier for the feature that needs to be deployed.
func GetKey(clusterNamespace, clusterName, applicant, featureID string, clusterType sveltosv1beta1.ClusterType, cleanup bool) string {
	return clusterNamespace + separator + clusterName + separator + string(clusterType) + separator +
		applicant + separator + featureID + separator + strconv.FormatBool(cleanup)
}

// getClusterFromKey given a unique request key, returns:
// - clusterNamespace and clusterName which are the namespace/name of the
// cluster where feature needs to be deployed;
func getClusterFromKey(key string) (namespace, name string, err error) {
	info := strings.Split(key, separator)
	const length = 6
	if len(info) != length {
		err = fmt.Errorf("key: %s is malformed", key)
		return
	}
	namespace = info[0]
	name = info[1]
	return
}

// getClusterTypeFromKey given a unique request key, returns:
// - clusterType of the cluster where features need to be deployed
func getClusterTypeFromKey(key string) (clusterType sveltosv1beta1.ClusterType, err error) {
	info := strings.Split(key, separator)
	const length = 6
	if len(info) != length {
		err = fmt.Errorf("key: %s is malformed", key)
		return
	}
	currentClusterType := info[2]
	clusterType = sveltosv1beta1.ClusterType(currentClusterType)
	return
}

// getApplicatantAndFeatureFromKey given a unique request key, returns:
// - featureID is a unique identifier for the feature that needs to be deployed;
func getApplicatantAndFeatureFromKey(key string) (applicant, featureID string, err error) {
	info := strings.Split(key, separator)
	const length = 6
	if len(info) != length {
		err = fmt.Errorf("key: %s is malformed", key)
		return
	}
	applicant = info[3]
	featureID = info[4]
	return
}

// getIsCleanupFromKey returns true if the request was for cleanup
func getIsCleanupFromKey(key string) (cleanup bool, err error) {
	info := strings.Split(key, separator)
	const length = 6
	if len(info) != length {
		err = fmt.Errorf("key: %s is malformed", key)
		return
	}
	cleanup, err = strconv.ParseBool(info[5])
	return
}

func popNextJob(d *deployer, logger logr.Logger) *requestParams {
	d.mu.Lock()
	defer d.mu.Unlock()

	if len(d.jobQueue) == 0 {
		return nil
	}

	// take a request from queue and remove it from queue
	params := &requestParams{
		key:            d.jobQueue[0].key,
		handler:        d.jobQueue[0].handler,
		handlerOptions: d.jobQueue[0].handlerOptions,
		metric:         d.jobQueue[0].metric,
	}
	d.jobQueue = d.jobQueue[1:]
	l := logger.WithValues("key", params.key)
	l.V(logs.LogVerbose).Info("take from jobQueue")
	// Add to inProgress
	l.V(logs.LogVerbose).Info("add to inProgress")
	d.inProgress = append(d.inProgress, params.key)
	// If present remove from dirty
	for i := range d.dirty {
		if d.dirty[i] == params.key {
			l.V(logs.LogVerbose).Info("remove from dirty")
			d.dirty = removeFromSlice(d.dirty, i)
			delete(d.dirtyParams, params.key)
			break
		}
	}
	if len(d.jobQueue) > 0 {
		d.signalWorker()
	}
	return params
}

func processRequests(ctx context.Context, d *deployer, i int, logger logr.Logger) {
	id := i

	logger.V(logs.LogInfo).Info(fmt.Sprintf("started worker %d", id))

	for {
		params := popNextJob(d, logger)
		if params == nil {
			select {
			case <-d.notifyCh:
				continue
			case <-ctx.Done():
				logger.V(logs.LogInfo).Info("context canceled")
				return
			}
		}

		l := logger.WithValues("key", params.key)
		// Get error only from getIsCleanupFromKey as same key is always used
		ns, name, _ := getClusterFromKey(params.key)
		clusterType, _ := getClusterTypeFromKey(params.key)
		applicant, featureID, _ := getApplicatantAndFeatureFromKey(params.key)
		cleanup, err := getIsCleanupFromKey(params.key)
		if err != nil {
			cb := storeResult(d, params.key, err, params.handlerOptions, params.handler, params.metric, logger)
			invokeOnComplete(cb, l, ns, name, applicant, featureID, clusterType, cleanup, err)
		} else {
			l.Info(fmt.Sprintf("worker: %d processing request. cleanup: %t", id, cleanup))
			start := time.Now()
			l.V(logs.LogDebug).Info("invoking handler")
			err = params.handler(ctx, d.Client,
				ns, name, applicant, featureID, clusterType, params.handlerOptions,
				l)
			cb := storeResult(d, params.key, err, params.handlerOptions, params.handler, params.metric, logger)
			invokeOnComplete(cb, l, ns, name, applicant, featureID, clusterType, cleanup, err)
			elapsed := time.Since(start)
			if params.metric != nil {
				params.metric(elapsed, ns, name, featureID, clusterType, l)
			}
		}
	}
}

func invokeOnComplete(cb CompletionCallback, logger logr.Logger, ns, name, applicant, featureID string,
	clusterType sveltosv1beta1.ClusterType, cleanup bool, err error) {

	if cb == nil {
		return
	}
	// The callback is caller code running on a shared worker. A panic in it must not stop the worker.
	defer func() {
		if r := recover(); r != nil {
			logger.Error(fmt.Errorf("%v", r), "completion callback panicked")
		}
	}()
	cb(CompletionEvent{
		ClusterNamespace: ns,
		ClusterName:      name,
		Applicant:        applicant,
		FeatureID:        featureID,
		ClusterType:      clusterType,
		Cleanup:          cleanup,
		Err:              err,
	})
}

// doneProcessing does following:
// - set results for further in time lookup
// - remove key from inProgress
// - if key is in dirty, remove it from there and add it to the back of the jobQueue
// Returns the CompletionCallback to invoke (outside d.mu) when a final result was stored.
func storeResult(d *deployer, key string, err error, handlerOptions Options,
	handler RequestHandler, metricHandler MetricHandler, logger logr.Logger) CompletionCallback {

	d.mu.Lock()
	defer d.mu.Unlock()

	l := logger.WithValues("key", key)

	// Remove from inProgress
	for i := range d.inProgress {
		if d.inProgress[i] != key {
			continue
		}
		logger.V(logs.LogVerbose).Info("remove from inProgress")
		d.inProgress = removeFromSlice(d.inProgress, i)
		break
	}

	if err != nil {
		l.V(logs.LogDebug).Info(fmt.Sprintf("got result with error %s", err.Error()))
	} else {
		l.V(logs.LogDebug).Info("got result with no error")
	}

	// if key is in dirty, remove from there and push to jobQueue
	// do not store result.
	for i := range d.dirty {
		if d.dirty[i] != key {
			continue
		}
		l.V(logs.LogVerbose).Info("add to jobQueue")
		nextParams, ok := d.dirtyParams[key]
		if ok {
			delete(d.dirtyParams, key)
		} else {
			nextParams = requestParams{
				key:            d.dirty[i],
				handler:        handler,
				metric:         metricHandler,
				handlerOptions: handlerOptions,
			}
		}
		d.jobQueue = append(d.jobQueue, nextParams)
		l.V(logs.LogVerbose).Info("remove from dirty")
		d.dirty = removeFromSlice(d.dirty, i)
		l.V(logs.LogDebug).Info("found in dirty. Ignore result")
		delete(d.results, key)
		d.signalWorker()
		return nil
	}

	d.results[key] = err
	return handlerOptions.OnComplete
}

// getRequestStatus gets requests status.
// If result is available it returns the result.
// If request is still queued, responseParams is nil and an error is nil.
// If result is not available and request is neither queued nor already processed, it returns an error to indicate that.
func getRequestStatus(d *deployer, clusterNamespace, clusterName, applicant, featureID string, clusterType sveltosv1beta1.ClusterType,
	cleanup bool) (*responseParams, error) {

	key := GetKey(clusterNamespace, clusterName, applicant, featureID, clusterType, cleanup)

	logger := d.log.WithValues("key", key)

	d.mu.Lock()
	defer d.mu.Unlock()

	logger.V(logs.LogDebug).Info("searching result")
	if _, ok := d.results[key]; ok {
		logger.V(logs.LogDebug).Info("request already processed, result present. returning result.")
		if d.results[key] != nil {
			logger.V(logs.LogDebug).Info("returning a response with an error")
		}
		resp := responseParams{
			requestParams: requestParams{
				key: key,
			},
			err: d.results[key],
		}
		logger.V(logs.LogDebug).Info("removing result")
		delete(d.results, key)
		return &resp, nil
	}

	for i := range d.inProgress {
		if d.inProgress[i] == key {
			logger.V(logs.LogDebug).Info("request is still in inProgress, so being processed")
			return nil, nil
		}
	}

	for i := range d.jobQueue {
		if d.jobQueue[i].key == key {
			logger.V(logs.LogDebug).Info("request is still in jobQueue, so waiting to be processed.")
			return nil, nil
		}
	}

	// if we get here it means, we have no response for this workload cluster, nor the
	// request is queued or being processed
	logger.V(logs.LogDebug).Info("request has not been processed nor is currently queued.")
	return nil, fmt.Errorf("request has not been processed nor is currently queued")
}

func removeFromSlice(s []string, i int) []string {
	s[i] = s[len(s)-1]
	return s[:len(s)-1]
}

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

package deployer_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/go-logr/logr"
	"k8s.io/klog/v2/textlogger"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	sveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/deployer"
)

var messages chan string

func writeToChannelHandler(ctx context.Context, c client.Client,
	namespace, name, applicant, featureID string, clusterType sveltosv1beta1.ClusterType,
	o deployer.Options, logger logr.Logger) error {

	By("writeToChannelHandler: writing to channel")
	messages <- "done deploying"
	return nil
}

func metricHandler(elapsed time.Duration,
	clusterNamespace, clusterName, featureID string,
	clusterType sveltosv1beta1.ClusterType,
	logger logr.Logger) {

	By("metricHandler: storing metrics")
}

func doNothingHandler(ctx context.Context, c client.Client,
	namespace, name, applicant, featureID string, clusterType sveltosv1beta1.ClusterType,
	o deployer.Options, logger logr.Logger) error {

	return nil
}

var _ = Describe("Worker", func() {
	It("getKey and all get FromKey return correct values", func() {
		ns := namespacePrefix + randomString()
		name := namespacePrefix + randomString()
		applicant := randomString()
		featureID := randomString()
		cleanup := true
		key := deployer.GetKey(ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, cleanup)

		outNs, outName, err := deployer.GetClusterFromKey(key)
		Expect(err).To(BeNil())
		outApplicant, outFeatureID, err := deployer.GetApplicatantAndFeatureFromKey(key)
		Expect(err).To(BeNil())
		outCleanup, err := deployer.GetIsCleanupFromKey(key)
		Expect(err).To(BeNil())
		Expect(outNs).To(Equal(ns))
		Expect(outName).To(Equal(name))
		Expect(outApplicant).To(Equal(applicant))
		Expect(outFeatureID).To(Equal(featureID))
		Expect(outCleanup).To(Equal(cleanup))
	})

	It("getKey and get FromKey return correct values (applicant is empty)", func() {
		ns := namespacePrefix + randomString()
		name := namespacePrefix + randomString()
		applicant := ""
		featureID := randomString()
		cleanup := false
		key := deployer.GetKey(ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, false)

		outNs, outName, err := deployer.GetClusterFromKey(key)
		Expect(err).To(BeNil())
		outApplicant, outFeatureID, err := deployer.GetApplicatantAndFeatureFromKey(key)
		Expect(err).To(BeNil())
		outCleanup, err := deployer.GetIsCleanupFromKey(key)
		Expect(err).To(BeNil())
		Expect(outNs).To(Equal(ns))
		Expect(outName).To(Equal(name))
		Expect(outApplicant).To(Equal(applicant))
		Expect(outFeatureID).To(Equal(featureID))
		Expect(outCleanup).To(Equal(cleanup))
	})

	It("removeFromSlice should remove element from slice", func() {
		tmp := []string{"eng", "sale", "hr"}
		tmp = deployer.RemoveFromSlice(tmp, 1)
		Expect(len(tmp)).To(Equal(2))
		Expect(tmp[0]).To(Equal("eng"))
		Expect(tmp[1]).To(Equal("hr"))

		tmp = deployer.RemoveFromSlice(tmp, 1)
		Expect(len(tmp)).To(Equal(1))

		tmp = deployer.RemoveFromSlice(tmp, 0)
		Expect(len(tmp)).To(Equal(0))
	})

	It("storeResult saves results and removes key from inProgress", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		d := deployer.GetClient(context.TODO(),
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))), c, 10)
		defer d.ClearInternalStruct()

		ns := namespacePrefix + randomString()
		name := namespacePrefix + randomString()
		applicant := randomString()
		featureID := randomString()
		cleanup := false
		key := deployer.GetKey(ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, cleanup)
		d.SetInProgress([]string{key})
		Expect(len(d.GetInProgress())).To(Equal(1))

		deployer.StoreResult(d, key, nil, deployer.Options{}, doNothingHandler, metricHandler,
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))))
		Expect(len(d.GetInProgress())).To(Equal(0))
	})

	It("storeResult ignores result and removes key from dirty and adds to jobQueue", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		d := deployer.NewTestDeployer(context.TODO(),
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))), c, 0)
		defer d.ClearInternalStruct()

		ns := namespacePrefix + randomString()
		name := namespacePrefix + randomString()
		applicant := randomString()
		featureID := randomString()
		cleanup := false
		key := deployer.GetKey(ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, cleanup)
		d.SetInProgress([]string{key})
		Expect(len(d.GetInProgress())).To(Equal(1))

		d.SetDirty([]string{key})
		Expect(len(d.GetDirty())).To(Equal(1))

		deployer.StoreResult(d, key, nil, deployer.Options{}, doNothingHandler, metricHandler,
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))))
		Expect(len(d.GetInProgress())).To(Equal(0))
		Expect(len(d.GetDirty())).To(Equal(0))
		Expect(len(d.GetJobQueue())).To(Equal(1))
	})

	It("getRequestStatus returns result when available", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		d := deployer.GetClient(context.TODO(),
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))), c, 10)
		defer d.ClearInternalStruct()

		ns := namespacePrefix + randomString()
		name := namespacePrefix + randomString()
		applicant := randomString()
		featureID := randomString()
		cleanup := true
		key := deployer.GetKey(ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, cleanup)

		r := map[string]error{key: nil}
		d.SetResults(r)
		Expect(len(d.GetResults())).To(Equal(1))

		resp, err := deployer.GetRequestStatus(d, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, cleanup)
		Expect(err).To(BeNil())
		Expect(resp).ToNot(BeNil())
		Expect(deployer.IsResponseDeployed(resp)).To(BeTrue())
	})

	It("getRequestStatus returns result when available and reports error", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		d := deployer.GetClient(context.TODO(),
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))), c, 10)
		defer d.ClearInternalStruct()

		ns := namespacePrefix + randomString()
		name := namespacePrefix + randomString()
		applicant := randomString()
		featureID := randomString()
		cleanup := true
		key := deployer.GetKey(ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, cleanup)

		resultErr := errors.New("failed to deploy")
		r := map[string]error{key: resultErr}
		d.SetResults(r)
		Expect(len(d.GetResults())).To(Equal(1))

		resp, err := deployer.GetRequestStatus(d, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, cleanup)
		Expect(err).To(BeNil())
		Expect(resp).ToNot(BeNil())
		Expect(deployer.IsResponseFailed(resp)).To(BeTrue())
		Expect(deployer.GetResponseError(resp)).To(Equal(resultErr))
	})

	It("getRequestStatus returns nil response when request is still queued (currently in progress)", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		d := deployer.GetClient(context.TODO(),
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))), c, 10)
		defer d.ClearInternalStruct()

		ns := namespacePrefix + randomString()
		name := namespacePrefix + randomString()
		applicant := randomString()
		featureID := randomString()
		cleanup := false
		key := deployer.GetKey(ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, cleanup)

		d.SetInProgress([]string{key})
		Expect(len(d.GetInProgress())).To(Equal(1))

		resp, err := deployer.GetRequestStatus(d, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, cleanup)
		Expect(err).To(BeNil())
		Expect(resp).To(BeNil())
	})

	It("getRequestStatus returns nil response when request is still queued (currently queued)", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		d := deployer.GetClient(context.TODO(),
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))), c, 10)
		defer d.ClearInternalStruct()

		ns := namespacePrefix + randomString()
		name := namespacePrefix + randomString()
		applicant := randomString()
		featureID := randomString()
		cleanup := false
		key := deployer.GetKey(ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, cleanup)

		d.SetJobQueue(key, nil, nil)
		Expect(len(d.GetJobQueue())).To(Equal(1))

		resp, err := deployer.GetRequestStatus(d, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, cleanup)
		Expect(err).To(BeNil())
		Expect(resp).To(BeNil())
	})

	It("processRequests process request and stores results", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		ctx, cancel := context.WithCancel(context.TODO())
		d := deployer.GetClient(ctx,
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))), c, 10)
		defer d.ClearInternalStruct()

		ns := namespacePrefix + randomString()
		name := namespacePrefix + randomString()
		applicant := randomString()
		featureID := randomString()
		cleanup := true
		key := deployer.GetKey(ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, cleanup)
		d.SetJobQueue(key, writeToChannelHandler, metricHandler)
		Expect(len(d.GetJobQueue())).To(Equal(1))
		messages = make(chan string)

		go deployer.ProcessRequests(ctx, d, 1,
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))))
		var gotResult atomic.Bool
		go func() {
			<-messages
			By("read from channel. Request is processed")
			gotResult.Store(true)
			cancel()
		}()
		// wait for result to be available
		Eventually(gotResult.Load, 20*time.Second, 100*time.Millisecond).Should(BeTrue())

		Eventually(func() bool {
			resp, err := deployer.GetRequestStatus(d, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, cleanup)
			return err == nil && deployer.IsResponseDeployed(resp)
		}, 5*time.Second, 10*time.Millisecond).Should(BeTrue())
	})

	It("wakes idle workers immediately on Deploy without waiting for a polling interval", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		logger := textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1)))
		d := deployer.NewTestDeployer(ctx, logger, c, 2)

		featureID := randomString()
		Expect(d.RegisterFeatureID(featureID)).To(Succeed())

		// Give workers a brief moment to settle into the idle select before enqueuing.
		time.Sleep(20 * time.Millisecond)

		started := make(chan struct{})
		enqueueAt := time.Now()
		err := d.Deploy(ctx, namespacePrefix+randomString(), randomString(), randomString(), featureID,
			sveltosv1beta1.ClusterTypeCapi, false,
			func(_ context.Context, _ client.Client, _, _, _, _ string, _ sveltosv1beta1.ClusterType,
				_ deployer.Options, _ logr.Logger) error {
				close(started)
				return nil
			}, nil, deployer.Options{})
		Expect(err).To(BeNil())

		Eventually(started, 500*time.Millisecond).Should(BeClosed())
		Expect(time.Since(enqueueAt)).To(BeNumerically("<", 500*time.Millisecond))
	})

	It("fans out burst jobs concurrently across multiple workers", func() {
		const numWorkers = 4
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		logger := textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1)))
		d := deployer.NewTestDeployer(ctx, logger, c, numWorkers)

		featureID := randomString()
		Expect(d.RegisterFeatureID(featureID)).To(Succeed())

		time.Sleep(20 * time.Millisecond)

		entered := make(chan struct{}, numWorkers)
		release := make(chan struct{})
		var done atomic.Int32
		handler := func(_ context.Context, _ client.Client, _, _, _, _ string, _ sveltosv1beta1.ClusterType,
			_ deployer.Options, _ logr.Logger) error {
			entered <- struct{}{}
			<-release
			done.Add(1)
			return nil
		}

		for i := range numWorkers {
			Expect(d.Deploy(ctx, namespacePrefix+randomString(), fmt.Sprintf("cluster-%d", i), randomString(),
				featureID, sveltosv1beta1.ClusterTypeSveltos, false, handler, nil, deployer.Options{})).To(Succeed())
		}

		// All workers must enter concurrently before any job finishes.
		for range numWorkers {
			Eventually(entered, 500*time.Millisecond).Should(Receive())
		}
		close(release)
		Eventually(done.Load, 500*time.Millisecond, 10*time.Millisecond).Should(Equal(int32(numWorkers)))
	})

	It("wakes a worker immediately when a dirty key is re-queued on completion", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		logger := textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1)))
		d := deployer.NewTestDeployer(ctx, logger, c, 1)

		ns := namespacePrefix + randomString()
		name := randomString()
		applicant := randomString()
		featureID := randomString()
		Expect(d.RegisterFeatureID(featureID)).To(Succeed())

		firstStarted := make(chan struct{})
		releaseFirst := make(chan struct{})
		secondDone := make(chan struct{})
		var calls atomic.Int32

		handler := func(_ context.Context, _ client.Client, _, _, _, _ string, _ sveltosv1beta1.ClusterType,
			_ deployer.Options, _ logr.Logger) error {
			switch calls.Add(1) {
			case 1:
				close(firstStarted)
				<-releaseFirst
			case 2:
				close(secondDone)
			}
			return nil
		}

		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, false,
			handler, nil, deployer.Options{})).To(Succeed())
		Eventually(firstStarted, 500*time.Millisecond).Should(BeClosed())

		// Enqueue again while in-progress to mark the key dirty.
		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, false,
			handler, nil, deployer.Options{})).To(Succeed())

		releaseAt := time.Now()
		close(releaseFirst)
		Eventually(secondDone, 500*time.Millisecond).Should(BeClosed())
		Expect(time.Since(releaseAt)).To(BeNumerically("<", 500*time.Millisecond))
	})

	It("stops idle workers cleanly when context is canceled", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		ctx, cancel := context.WithCancel(context.Background())
		logger := textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1)))
		d := deployer.NewTestDeployer(ctx, logger, c, 0)

		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			deployer.ProcessRequests(ctx, d, 0, logger)
		}()

		time.Sleep(20 * time.Millisecond)
		cancel()

		exited := make(chan struct{})
		go func() {
			wg.Wait()
			close(exited)
		}()
		Eventually(exited, 500*time.Millisecond).Should(BeClosed())
	})

	It("invokes Options.OnComplete after storing the result without holding locks", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		logger := textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1)))
		d := deployer.NewTestDeployer(ctx, logger, c, 2)

		ns := namespacePrefix + randomString()
		name := randomString()
		applicant := randomString()
		featureID := randomString()
		Expect(d.RegisterFeatureID(featureID)).To(Succeed())

		events := make(chan deployer.CompletionEvent, 2)
		resultStatusCh := make(chan deployer.ResultStatus, 2)
		onComplete := func(ev deployer.CompletionEvent) {
			// Calling GetResult inside the callback proves d.mu is not held and
			// that the result is already stored before OnComplete fires.
			res := d.GetResult(ctx, ev.ClusterNamespace, ev.ClusterName, ev.Applicant,
				ev.FeatureID, ev.ClusterType, ev.Cleanup)
			resultStatusCh <- res.ResultStatus
			events <- ev
		}

		// Deploy request returning an error.
		handlerErr := errors.New("boom")
		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, false,
			func(_ context.Context, _ client.Client, _, _, _, _ string, _ sveltosv1beta1.ClusterType,
				_ deployer.Options, _ logr.Logger) error {
				return handlerErr
			}, nil, deployer.Options{OnComplete: onComplete})).To(Succeed())

		var ev deployer.CompletionEvent
		Eventually(events, time.Second).Should(Receive(&ev))
		Expect(ev.ClusterNamespace).To(Equal(ns))
		Expect(ev.ClusterName).To(Equal(name))
		Expect(ev.Applicant).To(Equal(applicant))
		Expect(ev.FeatureID).To(Equal(featureID))
		Expect(ev.ClusterType).To(Equal(sveltosv1beta1.ClusterTypeSveltos))
		Expect(ev.Cleanup).To(BeFalse())
		Expect(ev.Err).To(MatchError(handlerErr))
		Eventually(resultStatusCh, time.Second).Should(Receive(Equal(deployer.Failed)))

		// Cleanup request succeeding.
		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, true,
			doNothingHandler, nil, deployer.Options{OnComplete: onComplete})).To(Succeed())

		Eventually(events, time.Second).Should(Receive(&ev))
		Expect(ev.Cleanup).To(BeTrue())
		Expect(ev.Err).To(BeNil())
		Eventually(resultStatusCh, time.Second).Should(Receive(Equal(deployer.Removed)))

		// Nil OnComplete opts out without failing.
		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, false,
			doNothingHandler, nil, deployer.Options{})).To(Succeed())
		Eventually(func() deployer.ResultStatus {
			return d.GetResult(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, false).ResultStatus
		}, time.Second, 10*time.Millisecond).Should(Equal(deployer.Deployed))
		Consistently(events, 50*time.Millisecond, 10*time.Millisecond).ShouldNot(Receive())
	})

	It("uses the latest handler, options, and OnComplete when re-enqueued while in progress", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		logger := textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1)))
		d := deployer.NewTestDeployer(ctx, logger, c, 1)

		ns := namespacePrefix + randomString()
		name := randomString()
		applicant := randomString()
		featureID := randomString()
		Expect(d.RegisterFeatureID(featureID)).To(Succeed())

		firstStarted := make(chan struct{})
		releaseFirst := make(chan struct{})
		var firstCbCount, secondCbCount, thirdCbCount atomic.Int32
		seenOption := make(chan string, 2)

		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, false,
			func(_ context.Context, _ client.Client, _, _, _, _ string, _ sveltosv1beta1.ClusterType,
				_ deployer.Options, _ logr.Logger) error {
				close(firstStarted)
				<-releaseFirst
				return nil
			}, nil, deployer.Options{
				OnComplete: func(_ deployer.CompletionEvent) { firstCbCount.Add(1) },
			})).To(Succeed())
		Eventually(firstStarted, time.Second).Should(BeClosed())

		// Second request arrives while first is in progress (marks key dirty).
		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, false,
			func(_ context.Context, _ client.Client, _, _, _, _ string, _ sveltosv1beta1.ClusterType,
				_ deployer.Options, _ logr.Logger) error {
				seenOption <- "second"
				return nil
			}, nil, deployer.Options{
				OnComplete: func(_ deployer.CompletionEvent) { secondCbCount.Add(1) },
			})).To(Succeed())

		// Third request arrives while key is already dirty and supersedes the second.
		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeCapi, false,
			func(_ context.Context, _ client.Client, _, _, _, _ string, _ sveltosv1beta1.ClusterType,
				o deployer.Options, _ logr.Logger) error {
				v, _ := o.HandlerOptions["version"].(string)
				seenOption <- v
				return nil
			}, nil, deployer.Options{
				HandlerOptions: map[string]any{"version": "third"},
				OnComplete:     func(_ deployer.CompletionEvent) { thirdCbCount.Add(1) },
			})).To(Succeed())

		close(releaseFirst)

		Eventually(seenOption, time.Second).Should(Receive(Equal("third")))
		Eventually(thirdCbCount.Load, time.Second, 10*time.Millisecond).Should(Equal(int32(1)))
		Consistently(func() int32 {
			return firstCbCount.Load() + secondCbCount.Load()
		}, 100*time.Millisecond, 20*time.Millisecond).Should(Equal(int32(0)))
	})

	It("recovers from a panicking OnComplete callback without stopping the worker", func() {
		c := fake.NewClientBuilder().WithObjects(nil...).Build()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		logger := textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1)))
		d := deployer.NewTestDeployer(ctx, logger, c, 1)

		ns := namespacePrefix + randomString()
		name := randomString()
		applicant := randomString()
		featureID := randomString()
		Expect(d.RegisterFeatureID(featureID)).To(Succeed())

		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, false,
			doNothingHandler, nil, deployer.Options{
				OnComplete: func(_ deployer.CompletionEvent) {
					panic("callback boom")
				},
			})).To(Succeed())
		Eventually(func() deployer.ResultStatus {
			return d.GetResult(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, false).ResultStatus
		}, time.Second, 10*time.Millisecond).Should(Equal(deployer.Deployed))

		// The single worker must still be alive to run subsequent jobs.
		nextCompleted := make(chan struct{})
		Expect(d.Deploy(ctx, ns, name, applicant, featureID, sveltosv1beta1.ClusterTypeSveltos, true,
			doNothingHandler, nil, deployer.Options{
				OnComplete: func(_ deployer.CompletionEvent) {
					close(nextCompleted)
				},
			})).To(Succeed())
		Eventually(nextCompleted, time.Second).Should(BeClosed())
	})
})

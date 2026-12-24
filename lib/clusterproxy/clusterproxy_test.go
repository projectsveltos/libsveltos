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

package clusterproxy_test

import (
	"context"
	"fmt"
	"reflect"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/klog/v2/textlogger"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/clusterproxy"
)

const (
	upstreamClusterNamePrefix = "upstream-cluster"
	secretDataKey             = "value"
	capiClusterKind           = "Cluster"
	dcLabelKey                = "dc"
	engLabelValue             = "eng"
	envLabelKey               = "env"
	qaLabelValue              = "qa"
	zoneLabelKey              = "zone"
	westLabelValue            = "west"
)

func setupScheme() (*runtime.Scheme, error) {
	s := runtime.NewScheme()
	if err := clusterv1.AddToScheme(s); err != nil {
		return nil, err
	}
	if err := clientgoscheme.AddToScheme(s); err != nil {
		return nil, err
	}
	if err := libsveltosv1beta1.AddToScheme(s); err != nil {
		return nil, err
	}
	if err := apiextensionsv1.AddToScheme(s); err != nil {
		return nil, err
	}
	return s, nil
}

var _ = Describe("clusterproxy ", func() {
	var logger logr.Logger
	var cluster *clusterv1.Cluster
	var sveltosCluster *libsveltosv1beta1.SveltosCluster
	var namespace string
	var scheme *runtime.Scheme

	BeforeEach(func() {
		var err error
		scheme, err = setupScheme()
		Expect(err).ToNot(HaveOccurred())

		namespace = "reconcile" + randomString()

		logger = textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1)))
		cluster = &clusterv1.Cluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      upstreamClusterNamePrefix + randomString(),
				Namespace: namespace,
				Labels: map[string]string{
					dcLabelKey: engLabelValue,
				},
			},
		}

		sveltosCluster = &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      upstreamClusterNamePrefix + randomString(),
				Namespace: namespace,
				Labels: map[string]string{
					dcLabelKey: engLabelValue,
				},
			},
		}
	})

	It("getCAPISecretData returns an error when cluster does not exist", func() {
		initObjects := []client.Object{}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		_, err := clusterproxy.GetCAPISecretData(context.TODO(), logger, c, cluster.Namespace, cluster.Name)
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring(fmt.Sprintf("Cluster %s/%s does not exist", cluster.Namespace, cluster.Name)))
	})

	It("getCAPISecretData returns an error when secret does not exist", func() {
		initObjects := []client.Object{
			cluster,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		_, err := clusterproxy.GetCAPISecretData(context.TODO(), logger, c, cluster.Namespace, cluster.Name)
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring(fmt.Sprintf("secrets \"%s%s\" not found", cluster.Name,
			clusterproxy.CapiKubeconfigSecretNamePostfix)))
	})

	It("getCAPISecretData returns secret data", func() {
		randomData := []byte(randomString())
		secret := corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: cluster.Namespace,
				Name:      cluster.Name + clusterproxy.CapiKubeconfigSecretNamePostfix,
			},
			Data: map[string][]byte{
				secretDataKey: randomData,
			},
		}

		initObjects := []client.Object{
			cluster,
			&secret,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		data, err := clusterproxy.GetCAPISecretData(context.TODO(), logger, c, cluster.Namespace, cluster.Name)
		Expect(err).To(BeNil())
		Expect(data).To(Equal(randomData))
	})

	It("getCAPIKubernetesClient returns client to access CAPI cluster", func() {
		ns := &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name: namespace,
			},
		}
		Expect(testEnv.Create(context.TODO(), ns)).To(Succeed())
		Expect(testEnv.Create(context.TODO(), cluster)).To(Succeed())

		const timeout = 20 * time.Second
		// Eventual loop so testEnv Cache is synced
		Eventually(func() error {
			currentCluster := &clusterv1.Cluster{}
			return testEnv.Get(context.TODO(),
				types.NamespacedName{Namespace: cluster.Namespace, Name: cluster.Name},
				currentCluster)
		}, timeout, time.Second).Should(BeNil())

		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: cluster.Namespace,
				Name:      cluster.Name + clusterproxy.CapiKubeconfigSecretNamePostfix,
			},
			Data: map[string][]byte{
				secretDataKey: testEnv.Kubeconfig,
			},
		}

		Expect(testEnv.Create(context.TODO(), secret)).To(Succeed())

		// Eventual loop so testEnv Cache is synced
		Eventually(func() error {
			currentSecret := &corev1.Secret{}
			return testEnv.Get(context.TODO(),
				types.NamespacedName{Namespace: secret.Namespace, Name: secret.Name}, currentSecret)
		}, timeout, time.Second).Should(BeNil())

		wcClient, err := clusterproxy.GetCAPIKubernetesClient(context.TODO(), logger, testEnv.Client, runtime.NewScheme(),
			cluster.Namespace, cluster.Name)
		Expect(err).To(BeNil())
		Expect(wcClient).ToNot(BeNil())
	})

	It("IsCAPIClusterReadyToBeConfigured returns false for a cluster with Status.Initialization.ControlPlaneInitialized set to false", func() {
		initialized := false
		cluster.Status.Initialization = clusterv1.ClusterInitializationStatus{
			ControlPlaneInitialized: &initialized,
		}

		initObjects := []client.Object{
			cluster,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		ready, err := clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c,
			&corev1.ObjectReference{Namespace: cluster.Namespace, Name: cluster.Name, Kind: capiClusterKind},
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))))
		Expect(err).To(BeNil())
		Expect(ready).To(Equal(false))
	})

	It("IsCAPIClusterReadyToBeConfigured returns true for a cluster with Status.Initialization.ControlPlaneInitialized set to true", func() {
		initialized := true
		cluster.Status.Initialization = clusterv1.ClusterInitializationStatus{
			ControlPlaneInitialized: &initialized,
		}
		initObjects := []client.Object{
			cluster,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		ready, err := clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c,
			&corev1.ObjectReference{Namespace: cluster.Namespace, Name: cluster.Name},
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))))
		Expect(err).To(BeNil())
		Expect(ready).To(Equal(true))
	})

	It("IsCAPIClusterReadyToBeConfigured returns false when there are no ready replicas", func() {
		initialized := false
		cluster.Status = clusterv1.ClusterStatus{
			Initialization: clusterv1.ClusterInitializationStatus{
				ControlPlaneInitialized: &initialized,
			},
		}

		initObjects := []client.Object{
			cluster,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		ready, err := clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c,
			&corev1.ObjectReference{Namespace: cluster.Namespace, Name: cluster.Name},
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))))
		Expect(err).To(BeNil())
		Expect(ready).To(Equal(false))
	})

	It("IsClusterReadyToBeConfigured returns false when CAPI Cluster RemoteConnectionProbe is false", func() {
		initialized := true
		cluster.Status.Initialization = clusterv1.ClusterInitializationStatus{
			ControlPlaneInitialized: &initialized,
		}
		cluster.Status.Conditions = []metav1.Condition{
			{
				Type:   clusterv1.ClusterRemoteConnectionProbeCondition,
				Status: metav1.ConditionFalse,
				Reason: clusterv1.ClusterRemoteConnectionProbeFailedReason,
			},
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build()
		clusterRef := &corev1.ObjectReference{Namespace: cluster.Namespace, Name: cluster.Name, Kind: capiClusterKind}

		ready, err := clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c, clusterRef, logger)
		Expect(err).To(BeNil())
		Expect(ready).To(BeFalse())

		// Connection restored
		currentCluster := &clusterv1.Cluster{}
		Expect(c.Get(context.TODO(), types.NamespacedName{Namespace: cluster.Namespace, Name: cluster.Name},
			currentCluster)).To(Succeed())
		currentCluster.Status.Conditions[0].Status = metav1.ConditionTrue
		currentCluster.Status.Conditions[0].Reason = clusterv1.ClusterRemoteConnectionProbeSucceededReason
		Expect(c.Update(context.TODO(), currentCluster)).To(Succeed())

		ready, err = clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c, clusterRef, logger)
		Expect(err).To(BeNil())
		Expect(ready).To(BeTrue())
	})

	It("IsClusterReadyToBeConfigured does not consider a CAPI Cluster down when RemoteConnectionProbe is unknown or missing", func() {
		initialized := true
		cluster.Status.Initialization = clusterv1.ClusterInitializationStatus{
			ControlPlaneInitialized: &initialized,
		}
		clusterRef := &corev1.ObjectReference{Namespace: cluster.Namespace, Name: cluster.Name, Kind: capiClusterKind}

		// RemoteConnectionProbe missing
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build()
		ready, err := clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c, clusterRef, logger)
		Expect(err).To(BeNil())
		Expect(ready).To(BeTrue())

		// RemoteConnectionProbe unknown
		cluster.Status.Conditions = []metav1.Condition{
			{
				Type:   clusterv1.ClusterRemoteConnectionProbeCondition,
				Status: metav1.ConditionUnknown,
				Reason: clusterv1.ClusterRemoteConnectionProbeFailedReason,
			},
		}
		c = fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build()
		ready, err = clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c, clusterRef, logger)
		Expect(err).To(BeNil())
		Expect(ready).To(BeTrue())
	})

	It("IsClusterReadyToBeConfigured returns false for a CAPI Cluster not initialized even when RemoteConnectionProbe is true", func() {
		cluster.Status.Conditions = []metav1.Condition{
			{
				Type:   clusterv1.ClusterRemoteConnectionProbeCondition,
				Status: metav1.ConditionTrue,
				Reason: clusterv1.ClusterRemoteConnectionProbeSucceededReason,
			},
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build()
		ready, err := clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c,
			&corev1.ObjectReference{Namespace: cluster.Namespace, Name: cluster.Name, Kind: capiClusterKind}, logger)
		Expect(err).To(BeNil())
		Expect(ready).To(BeFalse())
	})

	It("UpdateSveltosSecretData updates secret with SveltosCluster kubeconfig", func() {
		randomData := []byte(randomString())
		kubeconfigKey := randomString()
		secret := corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: sveltosCluster.Namespace,
				Name:      sveltosCluster.Name + clusterproxy.SveltosKubeconfigSecretNamePostfix,
			},
			Data: map[string][]byte{
				kubeconfigKey: randomData,
			},
		}

		initObjects := []client.Object{
			sveltosCluster,
			&secret,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		newKubeconfig := randomString()
		err := clusterproxy.UpdateSveltosSecretData(context.TODO(), logger, c, sveltosCluster.Namespace,
			sveltosCluster.Name, newKubeconfig, kubeconfigKey)
		Expect(err).To(BeNil())

		currentSecret := &corev1.Secret{}
		err = c.Get(context.TODO(), types.NamespacedName{Namespace: secret.Namespace, Name: secret.Name}, currentSecret)
		Expect(err).To(BeNil())
		Expect(currentSecret.Data).ToNot(BeNil())

		Expect(reflect.DeepEqual(currentSecret.Data[kubeconfigKey], []byte(newKubeconfig))).To(BeTrue())
	})

	It("getSveltosSecretData returns an error when cluster does not exist", func() {
		initObjects := []client.Object{}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		_, err := clusterproxy.GetSveltosSecretData(context.TODO(), logger, c, sveltosCluster.Namespace, sveltosCluster.Name)
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring(fmt.Sprintf("SveltosCluster %s/%s does not exist",
			sveltosCluster.Namespace, sveltosCluster.Name)))
	})

	It("getSveltosSecretData returns an error when secret does not exist", func() {
		initObjects := []client.Object{
			sveltosCluster,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		_, err := clusterproxy.GetSveltosSecretData(context.TODO(), logger, c, sveltosCluster.Namespace, sveltosCluster.Name)
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring(
			fmt.Sprintf("Failed to get secret %s/%s%s", sveltosCluster.Namespace, sveltosCluster.Name,
				clusterproxy.SveltosKubeconfigSecretNamePostfix)))
	})

	It("getSveltosSecretData returns an error when key with kubeconfig does not exist", func() {
		randomData := []byte(randomString())
		kubeconfigKey := "kubeconfig"
		secret := corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: sveltosCluster.Namespace,
				Name:      sveltosCluster.Name + clusterproxy.SveltosKubeconfigSecretNamePostfix,
			},
			Data: map[string][]byte{
				kubeconfigKey: randomData,
			},
		}

		sveltosCluster.Spec.KubeconfigKeyName = randomString()
		initObjects := []client.Object{
			sveltosCluster,
			&secret,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		_, err := clusterproxy.GetSveltosSecretData(context.TODO(), logger, c, sveltosCluster.Namespace, sveltosCluster.Name)
		Expect(err).ToNot(BeNil())
		Expect(err.Error()).To(ContainSubstring(
			fmt.Sprintf("data section does not contain key: %s", sveltosCluster.Spec.KubeconfigKeyName)))
	})

	It("getSveltosSecretData returns overridden secret data", func() {
		sveltosClusterWithOverride := sveltosCluster.DeepCopy()
		sveltosClusterWithOverride.Spec.KubeconfigName = randomString()
		sveltosClusterWithOverride.Spec.KubeconfigKeyName = randomString()

		randomData := []byte(randomString())
		secret := corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: sveltosClusterWithOverride.Namespace,
				Name:      sveltosClusterWithOverride.Spec.KubeconfigName,
			},
			Data: map[string][]byte{
				secretDataKey: []byte(randomString()),
				sveltosClusterWithOverride.Spec.KubeconfigKeyName: randomData,
			},
		}

		initObjects := []client.Object{
			sveltosClusterWithOverride,
			&secret,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		data, err := clusterproxy.GetSveltosSecretData(context.TODO(), logger, c, sveltosClusterWithOverride.Namespace,
			sveltosClusterWithOverride.Name)
		Expect(err).To(BeNil())
		Expect(data).To(Equal(randomData))
	})

	It("getSveltosSecretData returns default secret data (multiple keys)", func() {
		randomData := []byte(randomString())
		key := randomString()
		secret := corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: sveltosCluster.Namespace,
				Name:      sveltosCluster.Name + clusterproxy.SveltosKubeconfigSecretNamePostfix,
			},
			Data: map[string][]byte{
				randomString(): []byte(randomString()),
				key:            randomData,
			},
		}

		sveltosCluster.Spec.KubeconfigKeyName = key
		initObjects := []client.Object{
			sveltosCluster,
			&secret,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		data, err := clusterproxy.GetSveltosSecretData(context.TODO(), logger, c, sveltosCluster.Namespace,
			sveltosCluster.Name)
		Expect(err).To(BeNil())
		Expect(data).To(Equal(randomData))
	})

	It("getSveltosSecretData returns default secret data (single key)", func() {
		randomData := []byte(randomString())
		key := secretDataKey
		secret := corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: sveltosCluster.Namespace,
				Name:      sveltosCluster.Name + clusterproxy.SveltosKubeconfigSecretNamePostfix,
			},
			Data: map[string][]byte{
				key: randomData,
			},
		}

		sveltosCluster.Spec.KubeconfigKeyName = key
		initObjects := []client.Object{
			sveltosCluster,
			&secret,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		data, err := clusterproxy.GetSveltosSecretData(context.TODO(), logger, c, sveltosCluster.Namespace,
			sveltosCluster.Name)
		Expect(err).To(BeNil())
		Expect(data).To(Equal(randomData))
	})

	It("IsClusterReadyToBeConfigured returns false when Status.Ready is set to false", func() {
		sveltosCluster.Status.Ready = true
		initObjects := []client.Object{
			sveltosCluster,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		ready, err := clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c,
			&corev1.ObjectReference{
				Namespace: sveltosCluster.Namespace,
				Name:      sveltosCluster.Name,
				Kind:      libsveltosv1beta1.SveltosClusterKind},
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))))
		Expect(err).To(BeNil())
		Expect(ready).To(Equal(true))

		sveltosCluster.Status.Ready = false
		Expect(c.Update(context.TODO(), sveltosCluster)).To(Succeed())

		ready, err = clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c,
			&corev1.ObjectReference{
				Namespace: sveltosCluster.Namespace,
				Name:      sveltosCluster.Name,
				Kind:      libsveltosv1beta1.SveltosClusterKind},
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))))
		Expect(err).To(BeNil())
		Expect(ready).To(Equal(false))
	})

	It("IsClusterReadyToBeConfigured returns false when SveltosCluster connection is down", func() {
		sveltosCluster.Status.Ready = true
		sveltosCluster.Status.ConnectionStatus = libsveltosv1beta1.ConnectionDown

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sveltosCluster).Build()

		clusterRef := &corev1.ObjectReference{
			Namespace: sveltosCluster.Namespace,
			Name:      sveltosCluster.Name,
			Kind:      libsveltosv1beta1.SveltosClusterKind,
		}
		logger := textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1)))

		// Status.Ready stays true while the connection is down
		ready, err := clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c, clusterRef, logger)
		Expect(err).To(BeNil())
		Expect(ready).To(BeFalse())

		sveltosCluster.Status.ConnectionStatus = libsveltosv1beta1.ConnectionHealthy
		Expect(c.Update(context.TODO(), sveltosCluster)).To(Succeed())

		ready, err = clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c, clusterRef, logger)
		Expect(err).To(BeNil())
		Expect(ready).To(BeTrue())

		// ConnectionStatus is not set until the first connection check
		sveltosCluster.Status.ConnectionStatus = ""
		Expect(c.Update(context.TODO(), sveltosCluster)).To(Succeed())

		ready, err = clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c, clusterRef, logger)
		Expect(err).To(BeNil())
		Expect(ready).To(BeTrue())
	})

	It("IsClusterReadyToBeConfigured ignores ConnectionStatus for a SveltosCluster in pull mode", func() {
		// In pull mode ConnectionStatus mirrors the agent heartbeat, which is verified separately
		sveltosCluster.Spec.PullMode = true
		sveltosCluster.Status.Ready = true
		sveltosCluster.Status.ConnectionStatus = libsveltosv1beta1.ConnectionDown

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sveltosCluster).Build()

		ready, err := clusterproxy.IsClusterReadyToBeConfigured(context.TODO(), c,
			&corev1.ObjectReference{
				Namespace: sveltosCluster.Namespace,
				Name:      sveltosCluster.Name,
				Kind:      libsveltosv1beta1.SveltosClusterKind},
			textlogger.NewLogger(textlogger.NewConfig(textlogger.Verbosity(1))))
		Expect(err).To(BeNil())
		Expect(ready).To(BeTrue())
	})

	It("GetSveltosKubernetesRestConfig returns nil for a SveltosCluster in pull mode", func() {
		sveltosCluster.Spec.PullMode = true
		initObjects := []client.Object{
			sveltosCluster,
		}

		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initObjects...).Build()

		remoteConfig, err := clusterproxy.GetSveltosKubernetesRestConfig(context.TODO(), logger, c,
			sveltosCluster.Namespace, sveltosCluster.Name)
		Expect(err).To(BeNil())
		Expect(remoteConfig).To(BeNil())
	})

	It("GetCAPIKubernetesRestConfig applies the limits set with SetRestConfigLimits", func() {
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: cluster.Namespace,
				Name:      cluster.Name + clusterproxy.CapiKubeconfigSecretNamePostfix,
			},
			Data: map[string][]byte{secretDataKey: testEnv.Kubeconfig},
		}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, secret).Build()

		remoteConfig, err := clusterproxy.GetCAPIKubernetesRestConfig(context.TODO(), logger, c,
			cluster.Namespace, cluster.Name)
		Expect(err).To(BeNil())
		Expect(remoteConfig.QPS).To(BeZero())
		Expect(remoteConfig.Burst).To(BeZero())

		clusterproxy.SetRestConfigLimits(20, 60)
		defer clusterproxy.SetRestConfigLimits(0, 0)

		remoteConfig, err = clusterproxy.GetCAPIKubernetesRestConfig(context.TODO(), logger, c,
			cluster.Namespace, cluster.Name)
		Expect(err).To(BeNil())
		Expect(remoteConfig.QPS).To(Equal(float32(20)))
		Expect(remoteConfig.Burst).To(Equal(60))
	})

	It("GetSveltosKubernetesRestConfig applies the limits set with SetRestConfigLimits", func() {
		sveltosCluster.Spec.KubeconfigKeyName = secretDataKey
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: sveltosCluster.Namespace,
				Name:      sveltosCluster.Name + clusterproxy.SveltosKubeconfigSecretNamePostfix,
			},
			Data: map[string][]byte{secretDataKey: testEnv.Kubeconfig},
		}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(sveltosCluster, secret).Build()

		clusterproxy.SetRestConfigLimits(20, 60)
		defer clusterproxy.SetRestConfigLimits(0, 0)

		remoteConfig, err := clusterproxy.GetSveltosKubernetesRestConfig(context.TODO(), logger, c,
			sveltosCluster.Namespace, sveltosCluster.Name)
		Expect(err).To(BeNil())
		Expect(remoteConfig.QPS).To(Equal(float32(20)))
		Expect(remoteConfig.Burst).To(Equal(60))
	})
})

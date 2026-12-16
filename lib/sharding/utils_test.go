package sharding_test

import (
	"context"
	"errors"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
	"github.com/projectsveltos/libsveltos/lib/sharding"
)

const shardingConfigMapName = "clustersharding-addonmanager-helm"

var _ = Describe("Sharding", func() {
	It("RegisterClusterShard returns correct information with respect to cluster sharding", func() {
		c := fake.NewClientBuilder().WithScheme(scheme).Build()

		cluster := &corev1.ObjectReference{
			Name:       randomString(),
			Namespace:  randomString(),
			Kind:       libsveltosv1beta1.SveltosClusterKind,
			APIVersion: libsveltosv1beta1.GroupVersion.String(),
		}

		shard := randomString()
		sveltosNamespace := randomString()
		// First time, add entry and return false since cluster:shard was never changed
		shardChanged, err := sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", shard, cluster.Namespace, cluster.Name, libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeFalse())

		// return false since cluster:shard was never changed
		shardChanged, err = sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", shard, cluster.Namespace, cluster.Name, libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeFalse())

		// return true since cluster:shard has changed
		newShard := randomString()
		shardChanged, err = sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", newShard, cluster.Namespace, cluster.Name, libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeTrue())

		// return false since cluster:shard has not changed (and previous step updated configMap)
		shardChanged, err = sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", newShard, cluster.Namespace, cluster.Name, libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeFalse())

		// register capi cluster with same namespace/name of sveltoscluster used so far
		shardChanged, err = sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", newShard, cluster.Namespace, cluster.Name, libsveltosv1beta1.ClusterTypeCapi)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeFalse())

		shardChanged, err = sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", newShard, cluster.Namespace, cluster.Name, libsveltosv1beta1.ClusterTypeCapi)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeFalse())

		shardChanged, err = sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", randomString(), cluster.Namespace, cluster.Name, libsveltosv1beta1.ClusterTypeCapi)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeTrue())
	})

	It("RegisterClusterShard propagates non-NotFound errors when reading the tracking ConfigMap", func() {
		// A NotFound error means the ConfigMap does not exist yet and must be created.
		// Any other error (for instance a transient API server error or a Forbidden) must
		// be returned to the caller instead of being swallowed, otherwise sharding changes
		// would be silently lost and an empty ConfigMap acted upon.
		forbiddenErr := apierrors.NewForbidden(corev1.Resource("configmaps"), "clustersharding",
			errors.New("denied by test"))

		c := interceptor.NewClient(fake.NewClientBuilder().WithScheme(scheme).Build(),
			interceptor.Funcs{
				Get: func(_ context.Context, _ client.WithWatch, _ client.ObjectKey,
					_ client.Object, _ ...client.GetOption) error {
					return forbiddenErr
				},
			})

		shardChanged, err := sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			randomString(), "helm", randomString(), randomString(), randomString(), libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsForbidden(err)).To(BeTrue())
		Expect(shardChanged).To(BeFalse())

		err = sharding.UnregisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			randomString(), "helm", randomString(), randomString(), libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsForbidden(err)).To(BeTrue())
	})

	It("RegisterClusterShard and UnregisterClusterShard do not use Update, which would fail with a conflict", func() {
		// The ConfigMap is shared by every worker. Only a patch of the single entry avoids resourceVersion conflicts.
		c := interceptor.NewClient(fake.NewClientBuilder().WithScheme(scheme).Build(),
			interceptor.Funcs{
				Update: func(_ context.Context, _ client.WithWatch, _ client.Object,
					_ ...client.UpdateOption) error {
					return apierrors.NewConflict(corev1.Resource("configmaps"), "clustersharding", errors.New("conflict"))
				},
			})

		sveltosNamespace := randomString()
		clusterNamespace := randomString()
		clusterName := randomString()
		shard := randomString()

		shardChanged, err := sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", shard, clusterNamespace, clusterName, libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeFalse())

		shardChanged, err = sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", randomString(), clusterNamespace, clusterName, libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeTrue())

		err = sharding.UnregisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", clusterNamespace, clusterName, libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())

		cm := &corev1.ConfigMap{}
		Expect(c.Get(context.TODO(),
			types.NamespacedName{Namespace: sveltosNamespace, Name: shardingConfigMapName}, cm)).To(Succeed())
		Expect(cm.Data).To(BeEmpty())
	})

	It("RegisterClusterShard keeps the entry another worker added after the ConfigMap was read", func() {
		sveltosNamespace := randomString()
		otherCluster := randomString()
		otherShard := randomString()

		var cl client.Client
		concurrentWrite := func() {
			cm := &corev1.ConfigMap{}
			Expect(cl.Get(context.TODO(),
				types.NamespacedName{Namespace: sveltosNamespace, Name: shardingConfigMapName}, cm)).To(Succeed())
			cm.Data = map[string]string{otherCluster: otherShard}
			Expect(cl.Update(context.TODO(), cm)).To(Succeed())
		}

		base := fake.NewClientBuilder().WithScheme(scheme).Build()
		patchCalls := 0
		cl = base
		c := interceptor.NewClient(base, interceptor.Funcs{
			Patch: func(ctx context.Context, wc client.WithWatch, obj client.Object, patch client.Patch,
				opts ...client.PatchOption) error {

				// Another worker changes the ConfigMap after this one read it and before it writes.
				patchCalls++
				concurrentWrite()
				return wc.Patch(ctx, obj, patch, opts...)
			},
		})

		clusterNamespace := randomString()
		clusterName := randomString()
		shard := randomString()
		_, err := sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", shard, clusterNamespace, clusterName, libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())
		Expect(patchCalls).To(Equal(1))

		cm := &corev1.ConfigMap{}
		Expect(base.Get(context.TODO(),
			types.NamespacedName{Namespace: sveltosNamespace, Name: shardingConfigMapName}, cm)).To(Succeed())
		Expect(cm.Data).To(HaveKeyWithValue(otherCluster, otherShard))
		Expect(cm.Data).To(HaveKeyWithValue(
			fmt.Sprintf("%s-%s-%s", libsveltosv1beta1.ClusterTypeSveltos, clusterNamespace, clusterName), shard))
	})

	It("UnregisterClusterShard keeps the entry another worker added after the ConfigMap was read", func() {
		sveltosNamespace := randomString()
		clusterNamespace := randomString()
		clusterName := randomString()
		clusterId := fmt.Sprintf("%s-%s-%s", libsveltosv1beta1.ClusterTypeSveltos, clusterNamespace, clusterName)
		otherCluster := randomString()
		otherShard := randomString()

		base := fake.NewClientBuilder().WithScheme(scheme).Build()
		_, err := sharding.RegisterClusterShard(context.TODO(), base, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", randomString(), clusterNamespace, clusterName, libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())

		c := interceptor.NewClient(base, interceptor.Funcs{
			Patch: func(ctx context.Context, wc client.WithWatch, obj client.Object, patch client.Patch,
				opts ...client.PatchOption) error {

				// Another worker registers its own cluster after this one read the ConfigMap.
				cm := &corev1.ConfigMap{}
				Expect(base.Get(ctx,
					types.NamespacedName{Namespace: sveltosNamespace, Name: shardingConfigMapName}, cm)).To(Succeed())
				cm.Data[otherCluster] = otherShard
				Expect(base.Update(ctx, cm)).To(Succeed())
				return wc.Patch(ctx, obj, patch, opts...)
			},
		})

		Expect(sharding.UnregisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", clusterNamespace, clusterName, libsveltosv1beta1.ClusterTypeSveltos)).To(Succeed())

		cm := &corev1.ConfigMap{}
		Expect(base.Get(context.TODO(),
			types.NamespacedName{Namespace: sveltosNamespace, Name: shardingConfigMapName}, cm)).To(Succeed())
		Expect(cm.Data).ToNot(HaveKey(clusterId))
		Expect(cm.Data).To(HaveKeyWithValue(otherCluster, otherShard))
	})

	It("RegisterClusterShard succeeds when another worker created the ConfigMap first", func() {
		sveltosNamespace := randomString()
		existing := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Namespace: sveltosNamespace, Name: shardingConfigMapName},
		}
		base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing).Build()

		// The first read does not see the ConfigMap yet (stale cache): Create finds it already there.
		getCalls := 0
		c := interceptor.NewClient(base, interceptor.Funcs{
			Get: func(ctx context.Context, wc client.WithWatch, key client.ObjectKey, obj client.Object,
				opts ...client.GetOption) error {

				getCalls++
				if getCalls == 1 {
					return apierrors.NewNotFound(corev1.Resource("configmaps"), key.Name)
				}
				return wc.Get(ctx, key, obj, opts...)
			},
		})

		shardChanged, err := sharding.RegisterClusterShard(context.TODO(), c, libsveltosv1beta1.ComponentAddonManager,
			sveltosNamespace, "helm", randomString(), randomString(), randomString(), libsveltosv1beta1.ClusterTypeSveltos)
		Expect(err).To(BeNil())
		Expect(shardChanged).To(BeFalse())
	})

	It("IsShardAMatch returns false when shard is not a match", func() {
		cluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   randomString(),
				Name:        randomString(),
				Annotations: map[string]string{},
			},
		}

		shard := randomString()

		Expect(sharding.IsShardAMatch(shard, cluster)).To(BeFalse())

		cluster.Annotations[libsveltosv1beta1.ShardAnnotation] = randomString()
		Expect(sharding.IsShardAMatch(shard, cluster)).To(BeFalse())
	})

	It("IsShardAMatch returns true when shard is a match", func() {
		shard := randomString()

		cluster := &libsveltosv1beta1.SveltosCluster{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: randomString(),
				Name:      randomString(),
				Annotations: map[string]string{
					libsveltosv1beta1.ShardAnnotation: shard,
				},
			},
		}

		Expect(sharding.IsShardAMatch(shard, cluster)).To(BeTrue())
	})
})
